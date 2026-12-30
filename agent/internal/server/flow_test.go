package server_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/proto"
)

func TestFullFlowPairReconnectExecPowerAndErrors(t *testing.T) {
	env := newTestEnv(t, []string{"reboot", "shutdown", "sleep"}, true)
	pairedCh := make(chan string, 1)
	env.setOnPaired(func(name, _ string) { pairedCh <- name })

	clientPriv, clientPub := newClientKey(t)
	clientNonce, _ := auth.RandomNonce()
	code, err := env.pairing.Generate()
	if err != nil {
		t.Fatalf("Generate code: %v", err)
	}

	// Привязка.
	pairConn := mustDial(t, env.ts, env.identity.CertSHA256)
	pairOverConn(t, pairConn, code, env.identity.PublicKeyHex(), env.identity.CertSHA256,
		clientPriv, clientPub, clientNonce)
	select {
	case name := <-pairedCh:
		if name != "Test Phone" {
			t.Fatalf("paired name = %q", name)
		}
	case <-time.After(time.Second):
		t.Fatal("OnPaired not called")
	}
	if _, ok := env.store.Has(clientPub); !ok {
		t.Fatal("client not saved")
	}
	// Код одноразовый.
	sendFrame(t, pairConn, proto.TypePairBegin, "pair-2", proto.PairBeginPayload{
		Code: code, ClientPub: clientPub, ClientName: "Second", ClientNonce: clientNonce,
	})
	expectError(t, readFrame(t, pairConn), proto.CodePairInvalidCode)
	_ = pairConn.Close()

	// Неавторизованный кадр до auth.
	unauth := mustDial(t, env.ts, env.identity.CertSHA256)
	sendFrame(t, unauth, proto.TypeExec, "e-0", proto.ExecPayload{RequestID: "r-0", Command: "true"})
	expectError(t, readFrame(t, unauth), proto.CodeUnauthorized)
	_ = unauth.Close()

	// Незнакомый клиент.
	_, strangerPub := newClientKey(t)
	nonce2, _ := auth.RandomNonce()
	stranger := mustDial(t, env.ts, env.identity.CertSHA256)
	sendFrame(t, stranger, proto.TypeHello, "h-0", proto.HelloPayload{
		ClientPub: strangerPub, ClientNonce: nonce2,
	})
	expectError(t, readFrame(t, stranger), proto.CodeUnauthorized)
	_ = stranger.Close()

	// Обычное подключение.
	authNonce, _ := auth.RandomNonce()
	conn := mustDial(t, env.ts, env.identity.CertSHA256)
	ok := authenticateConn(t, conn, env.identity.PublicKeyHex(), clientPub, authNonce, clientPriv)
	if ok.AgentVersion != "0.1.0" || ok.Hostname != "test-host" ||
		strings.Join(ok.Actions, ",") != "reboot,shutdown,sleep" {
		t.Fatalf("auth_ok = %+v", ok)
	}

	// ping/pong.
	sendFrame(t, conn, proto.TypePing, "p-1", struct{}{})
	pongFrame := readFrame(t, conn)
	var pong proto.PongPayload
	decodePayload(t, pongFrame, &pong)
	if pongFrame.Type != proto.TypePong || pongFrame.ID != "p-1" || pong.T <= 0 {
		t.Fatalf("pong = %+v %+v", pongFrame, pong)
	}

	// metrics.
	sendFrame(t, conn, proto.TypeMetricsRequest, "m-1", struct{}{})
	metricsFrame := readFrame(t, conn)
	var snapshot proto.Metrics
	decodePayload(t, metricsFrame, &snapshot)
	if metricsFrame.Type != proto.TypeMetrics || metricsFrame.ID != "m-1" ||
		snapshot.OS != "Test Linux 1" || snapshot.Kernel != "6.12.0-test" ||
		snapshot.UptimeSec != 12345 || snapshot.Memory.Total != 1000000*1024 ||
		!snapshot.Power.Reboot || !snapshot.Power.Shutdown || !snapshot.Power.Sleep {
		t.Fatalf("metrics = %+v", snapshot)
	}

	// exec.
	sendFrame(t, conn, proto.TypeExec, "e-1", proto.ExecPayload{
		RequestID: "req-1", Command: "echo hi; echo err >&2",
		TimeoutMS: 5000, MaxOutputBytes: 1024,
	})
	execFrame := readFrame(t, conn)
	var execResult proto.ExecResult
	decodePayload(t, execFrame, &execResult)
	if execFrame.Type != proto.TypeExecResult || execFrame.ID != "e-1" ||
		execResult.RequestID != "req-1" || execResult.ExitCode != 0 ||
		execResult.Stdout != "hi\n" || execResult.Stderr != "err\n" ||
		execResult.Truncated || execResult.TimedOut {
		t.Fatalf("exec_result = %+v", execResult)
	}

	// exec: пустая команда → bad_request.
	sendFrame(t, conn, proto.TypeExec, "e-2", proto.ExecPayload{
		RequestID: "req-bad", Command: "  ", TimeoutMS: 1000, MaxOutputBytes: 1024,
	})
	badExec := expectError(t, readFrame(t, conn), proto.CodeBadRequest)
	if badExec.RequestID != "req-bad" {
		t.Fatalf("bad_request request_id = %q", badExec.RequestID)
	}

	// exec: таймаут.
	sendFrame(t, conn, proto.TypeExec, "e-3", proto.ExecPayload{
		RequestID: "req-timeout", Command: "sleep 5", TimeoutMS: 150, MaxOutputBytes: 1024,
	})
	timeoutFrame := readFrame(t, conn)
	var timeoutResult proto.ExecResult
	decodePayload(t, timeoutFrame, &timeoutResult)
	if !timeoutResult.TimedOut || timeoutResult.ExitCode != -1 || timeoutResult.RequestID != "req-timeout" {
		t.Fatalf("timeout result = %+v", timeoutResult)
	}

	// power: ACK раньше выполнения и с задержкой.
	sendFrame(t, conn, proto.TypePower, "pw-1", proto.PowerPayload{RequestID: "req-2", Action: "sleep"})
	ackAt := time.Now()
	ackFrame := readFrame(t, conn)
	var ack proto.PowerAckPayload
	decodePayload(t, ackFrame, &ack)
	if ackFrame.Type != proto.TypePowerAck || ack.RequestID != "req-2" || ack.Action != "sleep" {
		t.Fatalf("power_ack = %+v", ack)
	}
	if calls, _, _ := env.runner.snapshot(); len(calls) != 0 {
		t.Fatalf("runner executed before ack: %v", calls)
	}
	calls, _, calledAt := waitForCalls(t, env.runner, 1)
	if calls[0] != "sleep" || calledAt.Sub(ackAt) < 80*time.Millisecond {
		t.Fatalf("runner call = %v after %v", calls, calledAt.Sub(ackAt))
	}

	// power: ошибка helper → power_failed после ack.
	env.runner.setErr(errors.New("helper failed"))
	sendFrame(t, conn, proto.TypePower, "pw-2", proto.PowerPayload{RequestID: "req-3", Action: "reboot"})
	ack2 := readFrame(t, conn)
	if ack2.Type != proto.TypePowerAck {
		t.Fatalf("expected second ack, got %+v", ack2)
	}
	failFrame := readFrame(t, conn)
	failPayload := expectError(t, failFrame, proto.CodePowerFailed)
	if failPayload.RequestID != "req-3" {
		t.Fatalf("power_failed request_id = %q", failPayload.RequestID)
	}
	env.runner.setErr(nil)

	// power: неизвестное действие → unsupported_action, без ack.
	sendFrame(t, conn, proto.TypePower, "pw-3", proto.PowerPayload{RequestID: "req-4", Action: "explode"})
	unsupported := expectError(t, readFrame(t, conn), proto.CodeUnsupportedAction)
	if unsupported.RequestID != "req-4" {
		t.Fatalf("unsupported request_id = %q", unsupported.RequestID)
	}

	// неизвестный тип кадра после auth → bad_request.
	raw, _ := proto.EncodeFrameWithLimit("bogus_type", "x-1", struct{}{}, 1024)
	if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
		t.Fatalf("write bogus: %v", err)
	}
	expectError(t, readFrame(t, conn), proto.CodeBadRequest)

	// гигантский входящий кадр → bad_request и закрытие.
	huge := `{"v":1,"type":"ping","id":"big","payload":{"x":"` + strings.Repeat("a", proto.MaxFrameSize) + `"}}`
	if err := conn.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("write huge: %v", err)
	}
	expectError(t, readFrame(t, conn), proto.CodeBadRequest)
	_ = conn.Close()

	// Повтор auth на новом соединении.
	replayConn := mustDial(t, env.ts, env.identity.CertSHA256)
	n3, _ := auth.RandomNonce()
	authenticateConn(t, replayConn, env.identity.PublicKeyHex(), clientPub, n3, clientPriv)
	sendFrame(t, replayConn, proto.TypeAuth, "a-2", proto.AuthPayload{Sig: strings.Repeat("00", 64)})
	expectError(t, readFrame(t, replayConn), proto.CodeUnauthorized)
	_ = replayConn.Close()

	// Рестарт сервера с тем же состоянием: клиент проходит auth.
	env.restart()
	afterRestart := mustDial(t, env.ts, env.identity.CertSHA256)
	n4, _ := auth.RandomNonce()
	okAfter := authenticateConn(t, afterRestart, env.identity.PublicKeyHex(), clientPub, n4, clientPriv)
	if okAfter.Hostname != "test-host" {
		t.Fatalf("auth_ok after restart = %+v", okAfter)
	}
	_ = afterRestart.Close()
}
