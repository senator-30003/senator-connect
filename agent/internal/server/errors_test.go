package server_test

import (
	"encoding/json"
	"strings"
	"testing"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/proto"
)

func TestPinMismatchRejected(t *testing.T) {
	env := newTestEnv(t, []string{"sleep"}, true)
	if _, err := dialPin(t, env.ts, strings.Repeat("00", 32)); err == nil {
		t.Fatal("dial with wrong certificate pin succeeded")
	}
}

func TestDeniedPowerAndDisabledExec(t *testing.T) {
	env := newTestEnv(t, []string{"sleep"}, false)
	clientPriv, clientPub := newClientKey(t)
	nonce, _ := auth.RandomNonce()
	code, _ := env.pairing.Generate()
	pairConn := mustDial(t, env.ts, env.identity.CertSHA256)
	pairOverConn(t, pairConn, code, env.identity.PublicKeyHex(), env.identity.CertSHA256,
		clientPriv, clientPub, nonce)
	_ = pairConn.Close()

	conn := mustDial(t, env.ts, env.identity.CertSHA256)
	authNonce, _ := auth.RandomNonce()
	ok := authenticateConn(t, conn, env.identity.PublicKeyHex(), clientPub, authNonce, clientPriv)
	if strings.Join(ok.Actions, ",") != "sleep" {
		t.Fatalf("actions = %v, want [sleep]", ok.Actions)
	}
	sendFrame(t, conn, proto.TypePower, "pw-1", proto.PowerPayload{RequestID: "req-1", Action: "reboot"})
	expectError(t, readFrame(t, conn), proto.CodePowerDenied)
	sendFrame(t, conn, proto.TypeExec, "e-1", proto.ExecPayload{RequestID: "req-2", Command: "echo hi"})
	expectError(t, readFrame(t, conn), proto.CodeExecDenied)
	_ = conn.Close()
}

func TestPairErrors(t *testing.T) {
	env := newTestEnv(t, []string{"sleep"}, true)
	_, clientPub := newClientKey(t)
	nonce, _ := auth.RandomNonce()

	// Неверный код: 5 попыток, затем блокировка.
	code, _ := env.pairing.Generate()
	wrong := "000000000000"
	if code == wrong {
		wrong = "111111111111"
	}
	conn := mustDial(t, env.ts, env.identity.CertSHA256)
	sendFrame(t, conn, proto.TypePairBegin, "pair-1", proto.PairBeginPayload{
		Code: wrong, ClientPub: clientPub, ClientName: "Phone", ClientNonce: nonce,
	})
	expectError(t, readFrame(t, conn), proto.CodePairInvalidCode)
	for i := 0; i < 3; i++ {
		sendFrame(t, conn, proto.TypePairBegin, "pair-x", proto.PairBeginPayload{
			Code: wrong, ClientPub: clientPub, ClientName: "Phone", ClientNonce: nonce,
		})
		expectError(t, readFrame(t, conn), proto.CodePairInvalidCode)
	}
	sendFrame(t, conn, proto.TypePairBegin, "pair-y", proto.PairBeginPayload{
		Code: wrong, ClientPub: clientPub, ClientName: "Phone", ClientNonce: nonce,
	})
	expectError(t, readFrame(t, conn), proto.CodePairTooManyAttempts)
	_ = conn.Close()

	// Неверная подпись pair_finish.
	code2, _ := env.pairing.Generate()
	conn2 := mustDial(t, env.ts, env.identity.CertSHA256)
	sendFrame(t, conn2, proto.TypePairBegin, "pair-2", proto.PairBeginPayload{
		Code: code2, ClientPub: clientPub, ClientName: "Phone", ClientNonce: nonce,
	})
	challengeFrame := readFrame(t, conn2)
	var challenge proto.PairChallengePayload
	decodePayload(t, challengeFrame, &challenge)
	canonical := auth.Canonical(auth.DomainPair, clientPub, env.identity.PublicKeyHex(), nonce, challenge.ServerNonce)
	otherPriv, _ := newClientKey(t)
	sendFrame(t, conn2, proto.TypePairFinish, "pair-2", proto.PairFinishPayload{
		Sig: auth.Sign(otherPriv, canonical),
	})
	expectError(t, readFrame(t, conn2), proto.CodePairBadSignature)
	_ = conn2.Close()
}

func TestExecResultLargerThan64KB(t *testing.T) {
	env := newTestEnv(t, []string{"sleep"}, true)
	clientPriv, clientPub := newClientKey(t)
	nonce, _ := auth.RandomNonce()
	code, _ := env.pairing.Generate()
	pairConn := mustDial(t, env.ts, env.identity.CertSHA256)
	pairOverConn(t, pairConn, code, env.identity.PublicKeyHex(), env.identity.CertSHA256,
		clientPriv, clientPub, nonce)
	_ = pairConn.Close()

	conn := mustDial(t, env.ts, env.identity.CertSHA256)
	authNonce, _ := auth.RandomNonce()
	authenticateConn(t, conn, env.identity.PublicKeyHex(), clientPub, authNonce, clientPriv)
	sendFrame(t, conn, proto.TypeExec, "e-big", proto.ExecPayload{
		RequestID: "req-big", Command: "yes a | head -c 70000",
		TimeoutMS: 5000, MaxOutputBytes: 100000,
	})
	raw := readRawMessage(t, conn)
	if len(raw) <= proto.MaxFrameSize {
		t.Fatalf("outgoing frame = %d bytes, expected > %d", len(raw), proto.MaxFrameSize)
	}
	var frame proto.Frame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatalf("unmarshal large frame: %v", err)
	}
	if frame.Type != proto.TypeExecResult || frame.ID != "e-big" {
		t.Fatalf("unexpected frame %s id=%q", frame.Type, frame.ID)
	}
	var result proto.ExecResult
	if err := json.Unmarshal(frame.Payload, &result); err != nil {
		t.Fatalf("unmarshal exec_result: %v", err)
	}
	if result.RequestID != "req-big" || result.ExitCode != 0 || result.Truncated ||
		len(result.Stdout) != 70000 {
		t.Fatalf("exec_result request=%q exit=%d truncated=%v stdout=%d",
			result.RequestID, result.ExitCode, result.Truncated, len(result.Stdout))
	}
}
