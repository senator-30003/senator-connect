package server_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/ident"
	"senator-connect/agent/internal/metrics"
	"senator-connect/agent/internal/pairing"
	"senator-connect/agent/internal/power"
	"senator-connect/agent/internal/proto"
	"senator-connect/agent/internal/server"
)

type recordingRunner struct {
	mu       sync.Mutex
	calls    []string
	err      error
	calledAt time.Time
}

func (r *recordingRunner) Execute(_ context.Context, action string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, action)
	r.calledAt = time.Now()
	return r.err
}

func (r *recordingRunner) snapshot() ([]string, error, time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...), r.err, r.calledAt
}

func (r *recordingRunner) setErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

type testEnv struct {
	t           *testing.T
	identity    *ident.Identity
	store       *clients.Store
	storePath   string
	pairing     *pairing.Manager
	runner      *recordingRunner
	metrics     *metrics.Collector
	workDir     string
	allowPower  []string
	execEnabled bool
	onPairedMu  sync.Mutex
	onPaired    func(string, string)
	srv         *server.Server
	ts          *httptest.Server
}

func (e *testEnv) setOnPaired(cb func(string, string)) {
	e.onPairedMu.Lock()
	defer e.onPairedMu.Unlock()
	e.onPaired = cb
}

func (e *testEnv) notifyPaired(name, pub string) {
	e.onPairedMu.Lock()
	cb := e.onPaired
	e.onPairedMu.Unlock()
	if cb != nil {
		cb(name, pub)
	}
}

func writeMetricFixtures(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"proc/stat":                 "cpu  100 0 50 850 0 0 0 0 0 0\n",
		"proc/loadavg":              "0.42 0.38 0.31 1/100 200\n",
		"proc/uptime":               "12345.00 90000.00\n",
		"proc/meminfo":              "MemTotal: 1000000 kB\nMemAvailable: 500000 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n",
		"proc/net/dev":              "h\nh\n eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n",
		"proc/sys/kernel/osrelease": "6.12.0-test\n",
		"etc/os-release":            "PRETTY_NAME=\"Test Linux 1\"\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}
	return root
}

func newTestEnv(t *testing.T, allowPower []string, execEnabled bool) *testEnv {
	t.Helper()
	stateDir := filepath.Join(t.TempDir(), "state")
	identity, err := ident.LoadOrCreate(stateDir)
	if err != nil {
		t.Fatalf("ident: %v", err)
	}
	storePath := filepath.Join(stateDir, "clients.json")
	store, err := clients.Open(storePath)
	if err != nil {
		t.Fatalf("clients: %v", err)
	}
	env := &testEnv{
		t:           t,
		identity:    identity,
		store:       store,
		storePath:   storePath,
		pairing:     pairing.NewManager(),
		runner:      &recordingRunner{},
		metrics:     metrics.New(metrics.Options{Root: writeMetricFixtures(t), Mounts: []string{t.TempDir()}, AllowPower: allowPower}),
		workDir:     t.TempDir(),
		allowPower:  allowPower,
		execEnabled: execEnabled,
	}
	env.start()
	t.Cleanup(func() {
		env.srv.Close()
		env.ts.Close()
	})
	return env
}

func (e *testEnv) start() {
	e.t.Helper()
	store, err := clients.Open(e.storePath)
	if err != nil {
		e.t.Fatalf("clients reopen: %v", err)
	}
	e.store = store
	powerManager := power.NewManager(e.allowPower, e.runner)
	powerManager.Delay = 120 * time.Millisecond
	srv, err := server.New(server.Options{
		Identity:       e.identity,
		Clients:        store,
		Pairing:        e.pairing,
		Auth:           auth.NewService(e.identity.Private),
		Metrics:        e.metrics,
		Power:          powerManager,
		ExecEnabled:    e.execEnabled,
		ExecWorkDir:    e.workDir,
		Version:        "0.1.0",
		Hostname:       "test-host",
		MaxConnections: 8,
		OnPaired:       e.notifyPaired,
	})
	if err != nil {
		e.t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = &tls.Config{
		Certificates: []tls.Certificate{e.identity.TLSCertificate()},
		MinVersion:   tls.VersionTLS12,
	}
	ts.StartTLS()
	e.srv = srv
	e.ts = ts
}

func (e *testEnv) restart() {
	e.t.Helper()
	e.srv.Close()
	e.ts.Close()
	e.start()
}

func dialPin(t *testing.T, ts *httptest.Server, certSHA string) (*websocket.Conn, error) {
	t.Helper()
	url := strings.Replace(ts.URL, "https://", "wss://", 1) + "/ws"
	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		TLSClientConfig: &tls.Config{
			// Hostname заменяется пином сертификата, как в Android-клиенте.
			InsecureSkipVerify: true,
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return errors.New("no certificate")
				}
				sum := sha256.Sum256(rawCerts[0])
				if hex.EncodeToString(sum[:]) != certSHA {
					return errors.New("certificate pin mismatch")
				}
				return nil
			},
		},
	}
	conn, _, err := dialer.Dial(url, nil)
	return conn, err
}

func mustDial(t *testing.T, ts *httptest.Server, certSHA string) *websocket.Conn {
	t.Helper()
	conn, err := dialPin(t, ts, certSHA)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func sendFrame(t *testing.T, ws *websocket.Conn, frameType, id string, payload any) {
	t.Helper()
	data, err := proto.EncodeFrame(frameType, id, payload)
	if err != nil {
		t.Fatalf("encode %s: %v", frameType, err)
	}
	if err := ws.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("write %s: %v", frameType, err)
	}
}

func readRawMessage(t *testing.T, ws *websocket.Conn) []byte {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	messageType, data, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	if messageType != websocket.TextMessage {
		t.Fatalf("message type = %d, want text", messageType)
	}
	return data
}

func readFrame(t *testing.T, ws *websocket.Conn) proto.Frame {
	t.Helper()
	data := readRawMessage(t, ws)
	frame, err := proto.DecodeFrame(data)
	if err != nil {
		t.Fatalf("decode frame: %v", err)
	}
	return frame
}

func decodePayload(t *testing.T, frame proto.Frame, dst any) {
	t.Helper()
	if err := proto.DecodePayload(frame, dst); err != nil {
		t.Fatalf("decode %s payload: %v", frame.Type, err)
	}
}

func expectError(t *testing.T, frame proto.Frame, wantCode string) proto.ErrorPayload {
	t.Helper()
	if frame.Type != proto.TypeError {
		t.Fatalf("frame type = %s, want error", frame.Type)
	}
	var payload proto.ErrorPayload
	decodePayload(t, frame, &payload)
	if payload.Code != wantCode {
		t.Fatalf("error code = %q (%s), want %q", payload.Code, payload.Message, wantCode)
	}
	return payload
}

func pairOverConn(t *testing.T, ws *websocket.Conn, code, serverPub, certSHA string,
	clientPriv ed25519.PrivateKey, clientPub, clientNonce string) proto.PairOKPayload {
	t.Helper()
	sendFrame(t, ws, proto.TypePairBegin, "pair-1", proto.PairBeginPayload{
		Code: code, ClientPub: clientPub, ClientName: "Test Phone", ClientNonce: clientNonce,
	})
	challengeFrame := readFrame(t, ws)
	if challengeFrame.Type != proto.TypePairChallenge || challengeFrame.ID != "pair-1" {
		t.Fatalf("unexpected frame %+v", challengeFrame)
	}
	var challenge proto.PairChallengePayload
	decodePayload(t, challengeFrame, &challenge)
	if challenge.ServerPub != serverPub || challenge.CertSHA256 != certSHA {
		t.Fatalf("challenge pub/cert mismatch: %+v", challenge)
	}
	canonical := auth.Canonical(auth.DomainPair, clientPub, serverPub, clientNonce, challenge.ServerNonce)
	if err := auth.VerifyProof(code, canonical, challenge.Proof); err != nil {
		t.Fatalf("bad server proof: %v", err)
	}
	sendFrame(t, ws, proto.TypePairFinish, "pair-1", proto.PairFinishPayload{
		Sig: auth.Sign(clientPriv, canonical),
	})
	okFrame := readFrame(t, ws)
	if okFrame.Type != proto.TypePairOK {
		t.Fatalf("expected pair_ok, got %+v", okFrame)
	}
	var ok proto.PairOKPayload
	decodePayload(t, okFrame, &ok)
	if ok.ServerPub != serverPub || ok.CertSHA256 != certSHA || ok.ServerName != "test-host" || ok.PairedAt <= 0 {
		t.Fatalf("bad pair_ok: %+v", ok)
	}
	return ok
}

func authenticateConn(t *testing.T, ws *websocket.Conn, serverPub, clientPub, clientNonce string,
	clientPriv ed25519.PrivateKey) proto.AuthOKPayload {
	t.Helper()
	sendFrame(t, ws, proto.TypeHello, "h-1", proto.HelloPayload{
		ClientPub: clientPub, ClientNonce: clientNonce,
	})
	challengeFrame := readFrame(t, ws)
	if challengeFrame.Type != proto.TypeChallenge {
		t.Fatalf("expected challenge, got %+v", challengeFrame)
	}
	var challenge proto.ChallengePayload
	decodePayload(t, challengeFrame, &challenge)
	if challenge.ServerPub != serverPub {
		t.Fatalf("challenge server_pub mismatch")
	}
	canonical := auth.Canonical(auth.DomainAuth, clientPub, serverPub, clientNonce, challenge.ServerNonce)
	if err := auth.Verify(challenge.ServerPub, canonical, challenge.Sig); err != nil {
		t.Fatalf("bad server auth signature: %v", err)
	}
	sendFrame(t, ws, proto.TypeAuth, "a-1", proto.AuthPayload{
		Sig: auth.Sign(clientPriv, canonical),
	})
	okFrame := readFrame(t, ws)
	if okFrame.Type != proto.TypeAuthOK {
		t.Fatalf("expected auth_ok, got %+v", okFrame)
	}
	var ok proto.AuthOKPayload
	decodePayload(t, okFrame, &ok)
	return ok
}

func newClientKey(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return priv, auth.PublicKeyHex(priv)
}

func waitForCalls(t *testing.T, runner *recordingRunner, want int) ([]string, error, time.Time) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		calls, err, at := runner.snapshot()
		if len(calls) >= want {
			return calls, err, at
		}
		if time.Now().After(deadline) {
			t.Fatalf("runner calls = %d, want %d", len(calls), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
