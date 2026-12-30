// Package server реализует WSS-сервер агента: TLS, WebSocket /ws, лимиты
// соединений, хендшейк и диспетчер кадров протокола v1.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/ident"
	"senator-connect/agent/internal/metrics"
	"senator-connect/agent/internal/pairing"
	"senator-connect/agent/internal/power"
)

const (
	DefaultListen         = "0.0.0.0:8787"
	DefaultHandshake      = 10 * time.Second
	DefaultPingInterval   = 20 * time.Second
	DefaultPongTimeout    = 45 * time.Second
	DefaultWriteTimeout   = 10 * time.Second
	maxIncomingReadLimit  = 256 * 1024
	maxOutgoingFrameBytes = 4 * 1024 * 1024
)

type Options struct {
	Listen           string
	Identity         *ident.Identity
	Clients          *clients.Store
	Pairing          *pairing.Manager
	Auth             *auth.Service
	Metrics          *metrics.Collector
	Power            *power.Manager
	ExecEnabled      bool
	ExecWorkDir      string
	Version          string
	Hostname         string
	MaxConnections   int
	HandshakeTimeout time.Duration
	PingInterval     time.Duration
	PongTimeout      time.Duration
	WriteTimeout     time.Duration
	OnPaired         func(name, pub string)
	Logger           *log.Logger
}

type Server struct {
	opts     Options
	upgrader websocket.Upgrader
	logger   *log.Logger

	mu     sync.Mutex
	conns  map[*conn]struct{}
	active int
}

func New(opts Options) (*Server, error) {
	if opts.Identity == nil || opts.Clients == nil || opts.Pairing == nil {
		return nil, errors.New("server: identity, clients and pairing are required")
	}
	if opts.Auth == nil {
		opts.Auth = auth.NewService(opts.Identity.Private)
	}
	if opts.Metrics == nil {
		opts.Metrics = metrics.New(metrics.Options{})
	}
	if opts.Power == nil {
		opts.Power = power.NewManager(nil, nil)
	}
	if opts.Listen == "" {
		opts.Listen = DefaultListen
	}
	if opts.MaxConnections <= 0 {
		opts.MaxConnections = 8
	}
	if opts.HandshakeTimeout <= 0 {
		opts.HandshakeTimeout = DefaultHandshake
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = DefaultPingInterval
	}
	if opts.PongTimeout <= 0 {
		opts.PongTimeout = DefaultPongTimeout
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = DefaultWriteTimeout
	}
	if opts.Version == "" {
		opts.Version = "0.1.0"
	}
	if opts.Hostname == "" {
		hostname, err := os.Hostname()
		if err != nil || hostname == "" {
			hostname = "linux-host"
		}
		opts.Hostname = hostname
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	server := &Server{
		opts:   opts,
		logger: logger,
		conns:  make(map[*conn]struct{}),
	}
	server.upgrader = websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     func(*http.Request) bool { return true },
	}
	return server, nil
}

// Handler возвращает HTTP-обработчик с единственным эндпоинтом /ws.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.handleWS)
	return mux
}

// ListenAndServe поднимает TLS-сервер на Options.Listen и работает до отмены ctx.
func (s *Server) ListenAndServe(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.opts.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.opts.Listen, err)
	}
	return s.Serve(ctx, listener)
}

func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{s.opts.Identity.TLSCertificate()},
		MinVersion:   tls.VersionTLS12,
	}
	httpServer := &http.Server{
		Handler:           s.Handler(),
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		tlsListener := tls.NewListener(listener, tlsConfig)
		errCh <- httpServer.Serve(tlsListener)
	}()
	select {
	case err := <-errCh:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		s.closeAll()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// Close закрывает все активные соединения и освобождает слушатель.
func (s *Server) Close() {
	s.closeAll()
}

func (s *Server) closeAll() {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if !s.acquire() {
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.release(nil)
		return
	}
	c := newConn(s, ws)
	s.register(c)
	defer s.release(c)
	c.run()
}

func (s *Server) acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active >= s.opts.MaxConnections {
		return false
	}
	s.active++
	return true
}

func (s *Server) register(c *conn) {
	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
}

func (s *Server) release(c *conn) {
	if c != nil {
		c.close()
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}
	s.mu.Lock()
	if s.active > 0 {
		s.active--
	}
	s.mu.Unlock()
}

// ActiveConnections нужно тестам лимитов.
func (s *Server) ActiveConnections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}
