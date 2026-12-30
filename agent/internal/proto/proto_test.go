package proto_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"senator-connect/agent/internal/proto"
)

func TestDecodeFrameValid(t *testing.T) {
	raw := []byte(`{"v":1,"type":"ping","id":"p-1","payload":{}}`)
	frame, err := proto.DecodeFrame(raw)
	if err != nil {
		t.Fatalf("DecodeFrame: %v", err)
	}
	if frame.V != 1 || frame.Type != "ping" || frame.ID != "p-1" {
		t.Fatalf("unexpected frame: %+v", frame)
	}
}

func TestDecodeFrameRejectsBadInput(t *testing.T) {
	cases := map[string][]byte{
		"bad json":          []byte(`{`),
		"wrong version":     []byte(`{"v":2,"type":"ping","payload":{}}`),
		"missing type":      []byte(`{"v":1,"payload":{}}`),
		"missing payload":   []byte(`{"v":1,"type":"ping"}`),
		"null payload":      []byte(`{"v":1,"type":"ping","payload":null}`),
		"array payload":     []byte(`{"v":1,"type":"ping","payload":[]}`),
		"string payload":    []byte(`{"v":1,"type":"ping","payload":"x"}`),
		"oversized frame":   []byte(`{"v":1,"type":"ping","payload":{"x":"` + strings.Repeat("a", proto.MaxFrameSize) + `"}}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := proto.DecodeFrame(raw); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}

func TestEncodeFrame(t *testing.T) {
	raw, err := proto.EncodeFrame(proto.TypePong, "id-1", proto.PongPayload{T: 1767000001})
	if err != nil {
		t.Fatalf("EncodeFrame: %v", err)
	}
	frame, err := proto.DecodeFrame(raw)
	if err != nil {
		t.Fatalf("DecodeFrame: %v", err)
	}
	var pong proto.PongPayload
	if err := proto.DecodePayload(frame, &pong); err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}
	if pong.T != 1767000001 || frame.ID != "id-1" || frame.Type != proto.TypePong {
		t.Fatalf("unexpected roundtrip: %+v %+v", frame, pong)
	}

	empty, err := proto.EncodeFrame(proto.TypePing, "", nil)
	if err != nil {
		t.Fatalf("EncodeFrame nil payload: %v", err)
	}
	if !strings.Contains(string(empty), `"payload":{}`) {
		t.Fatalf("expected empty object payload, got %s", empty)
	}

	big := strings.Repeat("a", proto.MaxFrameSize)
	if _, err := proto.EncodeFrame(proto.TypeError, "", proto.ErrorPayload{Code: "x", Message: big}); !errors.Is(err, proto.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}

func TestEncodeFrameWithLimit(t *testing.T) {
	payload := proto.ExecResult{RequestID: "big", Stdout: strings.Repeat("x", proto.MaxFrameSize)}
	if _, err := proto.EncodeFrame(proto.TypeExecResult, "e-1", payload); !errors.Is(err, proto.ErrFrameTooLarge) {
		t.Fatalf("EncodeFrame must keep 64 KiB limit, got %v", err)
	}
	raw, err := proto.EncodeFrameWithLimit(proto.TypeExecResult, "e-1", payload, 256*1024)
	if err != nil {
		t.Fatalf("EncodeFrameWithLimit: %v", err)
	}
	if len(raw) <= proto.MaxFrameSize {
		t.Fatalf("expected frame larger than 64 KiB, got %d", len(raw))
	}
	if _, err := proto.EncodeFrameWithLimit(proto.TypeExecResult, "e-1", payload, 1024); !errors.Is(err, proto.ErrFrameTooLarge) {
		t.Fatalf("explicit limit not enforced: %v", err)
	}
	var frame proto.Frame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatalf("unmarshal large frame: %v", err)
	}
	var result proto.ExecResult
	if err := json.Unmarshal(frame.Payload, &result); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if result.RequestID != "big" || result.Stdout != payload.Stdout {
		t.Fatal("large frame payload mismatch")
	}
}

func TestValidationHelpers(t *testing.T) {
	pub := strings.Repeat("ab", 32)
	if !proto.ValidPub(pub) {
		t.Fatal("valid pub rejected")
	}
	if proto.ValidPub(strings.ToUpper(pub)) || proto.ValidPub(pub[:63]) || proto.ValidPub("") {
		t.Fatal("invalid pub accepted")
	}
	if !proto.ValidSig(strings.Repeat("0f", 64)) || proto.ValidSig(strings.Repeat("0f", 63)) {
		t.Fatal("sig validation broken")
	}
	if !proto.ValidNonce(strings.Repeat("a", 16)) || !proto.ValidNonce(strings.Repeat("a", 128)) {
		t.Fatal("nonce boundaries rejected")
	}
	if proto.ValidNonce(strings.Repeat("a", 15)) || proto.ValidNonce(strings.Repeat("a", 129)) || proto.ValidNonce("zzzzzzzzzzzzzzzz") {
		t.Fatal("invalid nonce accepted")
	}
}

func TestVectorFramesRoundTrip(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "testdata", "vectors.json"))
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var doc struct {
		Frames map[string]json.RawMessage `json:"frames"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(doc.Frames) < 17 {
		t.Fatalf("expected at least 17 frames, got %d", len(doc.Frames))
	}

	for name, raw := range doc.Frames {
		t.Run(name, func(t *testing.T) {
			frame, err := proto.DecodeFrame(raw)
			if err != nil {
				t.Fatalf("DecodeFrame: %v", err)
			}
			dst := newPayload(frame.Type)
			if dst == nil {
				t.Fatalf("no payload type registered for %q", frame.Type)
			}
			if err := proto.DecodePayload(frame, dst); err != nil {
				t.Fatalf("DecodePayload: %v", err)
			}
			encoded, err := proto.EncodeFrame(frame.Type, frame.ID, dst)
			if err != nil {
				t.Fatalf("EncodeFrame: %v", err)
			}
			if !jsonEqual(t, raw, encoded) {
				t.Fatalf("vector drift:\nwant %s\ngot  %s", raw, encoded)
			}
		})
	}
}

func newPayload(frameType string) any {
	switch frameType {
	case proto.TypePairBegin:
		return &proto.PairBeginPayload{}
	case proto.TypePairChallenge:
		return &proto.PairChallengePayload{}
	case proto.TypePairFinish:
		return &proto.PairFinishPayload{}
	case proto.TypePairOK:
		return &proto.PairOKPayload{}
	case proto.TypeHello:
		return &proto.HelloPayload{}
	case proto.TypeChallenge:
		return &proto.ChallengePayload{}
	case proto.TypeAuth:
		return &proto.AuthPayload{}
	case proto.TypeAuthOK:
		return &proto.AuthOKPayload{}
	case proto.TypePing, proto.TypeMetricsRequest:
		return &struct{}{}
	case proto.TypePong:
		return &proto.PongPayload{}
	case proto.TypeMetrics:
		return &proto.Metrics{}
	case proto.TypeExec:
		return &proto.ExecPayload{}
	case proto.TypeExecResult:
		return &proto.ExecResult{}
	case proto.TypePower:
		return &proto.PowerPayload{}
	case proto.TypePowerAck:
		return &proto.PowerAckPayload{}
	case proto.TypeError:
		return &proto.ErrorPayload{}
	default:
		return nil
	}
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		t.Fatalf("unmarshal a: %v", err)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		t.Fatalf("unmarshal b: %v", err)
	}
	return reflect.DeepEqual(av, bv)
}
