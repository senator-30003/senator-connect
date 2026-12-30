package server

import (
	"context"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/proto"
)

type pendingPair struct {
	clientPub   string
	clientName  string
	clientNonce string
	serverNonce string
	canonical   string
	expiresAt   time.Time
}

type conn struct {
	srv    *Server
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	writeMu   sync.Mutex
	closeOnce sync.Once

	// Поля состояния меняются только в горутине чтения (readLoop).
	authed           bool
	helloSeen        bool
	pendingChallenge *auth.PendingChallenge
	pairPending      *pendingPair
}

func newConn(srv *Server, ws *websocket.Conn) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{srv: srv, ws: ws, ctx: ctx, cancel: cancel}
}

func (c *conn) run() {
	c.ws.SetReadLimit(maxIncomingReadLimit)
	_ = c.ws.SetReadDeadline(time.Now().Add(c.srv.opts.HandshakeTimeout))
	c.ws.SetPongHandler(func(string) error {
		if c.authed {
			_ = c.ws.SetReadDeadline(time.Now().Add(c.srv.opts.PongTimeout))
		}
		return nil
	})

	var pings sync.WaitGroup
	pings.Add(1)
	go func() {
		defer pings.Done()
		c.pingLoop()
	}()
	c.readLoop()
	if c.pairPending != nil {
		c.srv.opts.Pairing.ReleaseClaim()
	}
	c.close()
	pings.Wait()
}

func (c *conn) pingLoop() {
	ticker := time.NewTicker(c.srv.opts.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.writeMu.Lock()
			err := c.ws.WriteControl(websocket.PingMessage, nil,
				time.Now().Add(c.srv.opts.WriteTimeout))
			c.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

func (c *conn) readLoop() {
	for {
		messageType, data, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		if messageType != websocket.TextMessage {
			c.sendError("", "", proto.CodeBadRequest, "text frames only")
			return
		}
		if len(data) > proto.MaxFrameSize {
			c.sendError("", "", proto.CodeBadRequest, "frame too large")
			return
		}
		frame, err := proto.DecodeFrame(data)
		if err != nil {
			c.sendError("", "", proto.CodeBadRequest, "bad frame")
			return
		}
		if c.authed {
			_ = c.ws.SetReadDeadline(time.Now().Add(c.srv.opts.PongTimeout))
		}
		if closeConn := c.handleFrame(frame); closeConn {
			return
		}
	}
}

func (c *conn) send(frameType, id string, payload any) error {
	data, err := proto.EncodeFrameWithLimit(frameType, id, payload, maxOutgoingFrameBytes)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(c.srv.opts.WriteTimeout))
	return c.ws.WriteMessage(websocket.TextMessage, data)
}

func (c *conn) sendError(frameID, requestID, code, message string) {
	_ = c.send(proto.TypeError, frameID, proto.ErrorPayload{
		RequestID: requestID,
		Code:      code,
		Message:   message,
	})
}

func (c *conn) close() {
	c.closeOnce.Do(func() {
		c.cancel()
		c.writeMu.Lock()
		_ = c.ws.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(200*time.Millisecond))
		c.writeMu.Unlock()
		_ = c.ws.Close()
	})
}
