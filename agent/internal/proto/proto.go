// Package proto описывает конверт и payload'ы кадров протокола v1.
// Пакет не знает о сети и файловой системе: только данные и JSON.
package proto

import (
	"encoding/json"
	"errors"
	"fmt"
)

const (
	Version      = 1
	MaxFrameSize = 64 * 1024
)

// Типы кадров протокола v1.
const (
	TypePairBegin      = "pair_begin"
	TypePairChallenge  = "pair_challenge"
	TypePairFinish     = "pair_finish"
	TypePairOK         = "pair_ok"
	TypeHello          = "hello"
	TypeChallenge      = "challenge"
	TypeAuth           = "auth"
	TypeAuthOK         = "auth_ok"
	TypePing           = "ping"
	TypePong           = "pong"
	TypeMetricsRequest = "metrics_request"
	TypeMetrics        = "metrics"
	TypeExec           = "exec"
	TypeExecResult     = "exec_result"
	TypePower          = "power"
	TypePowerAck       = "power_ack"
	TypeError          = "error"
)

// Коды ошибок кадра error.
const (
	CodeBadRequest        = "bad_request"
	CodeUnauthorized      = "unauthorized"
	CodeUnsupportedAction = "unsupported_action"
	CodeExecDenied        = "exec_denied"
	CodeExecFailed        = "exec_failed"
	CodePowerDenied       = "power_denied"
	CodePowerFailed       = "power_failed"
	CodeInternal          = "internal"
	CodePairInvalidCode   = "pair_invalid_code"
	CodePairExpired       = "pair_expired"
	CodePairTooMany       = "pair_too_many_attempts"
	CodePairBadSignature  = "pair_bad_signature"
)

var ErrFrameTooLarge = errors.New("frame exceeds 64 KiB")

// Frame — JSON-конверт протокола.
type Frame struct {
	V       int             `json:"v"`
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

type PairBeginPayload struct {
	Code        string `json:"code"`
	ClientPub   string `json:"client_pub"`
	ClientName  string `json:"client_name"`
	ClientNonce string `json:"client_nonce"`
}

type PairChallengePayload struct {
	ServerPub   string `json:"server_pub"`
	ServerNonce string `json:"server_nonce"`
	Proof       string `json:"proof"`
	CertSHA256  string `json:"cert_sha256"`
}

type PairFinishPayload struct {
	Sig string `json:"sig"`
}

type PairOKPayload struct {
	ServerPub  string `json:"server_pub"`
	ServerName string `json:"server_name"`
	CertSHA256 string `json:"cert_sha256"`
	PairedAt   int64  `json:"paired_at"`
}

type HelloPayload struct {
	ClientPub   string `json:"client_pub"`
	ClientNonce string `json:"client_nonce"`
}

type ChallengePayload struct {
	ServerPub   string `json:"server_pub"`
	ServerNonce string `json:"server_nonce"`
	Sig         string `json:"sig"`
}

type AuthPayload struct {
	Sig string `json:"sig"`
}

type AuthOKPayload struct {
	AgentVersion string   `json:"agent_version"`
	Hostname     string   `json:"hostname"`
	Actions      []string `json:"actions"`
}

type PongPayload struct {
	T int64 `json:"t"`
}

type ExecPayload struct {
	RequestID      string `json:"request_id"`
	Command        string `json:"command"`
	TimeoutMS      int    `json:"timeout_ms"`
	MaxOutputBytes int    `json:"max_output_bytes"`
}

type ExecResult struct {
	RequestID  string `json:"request_id"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated"`
	TimedOut   bool   `json:"timed_out"`
	DurationMS int64  `json:"duration_ms"`
}

type PowerPayload struct {
	RequestID string `json:"request_id"`
	Action    string `json:"action"`
}

type PowerAckPayload struct {
	RequestID string `json:"request_id"`
	Action    string `json:"action"`
}

type ErrorPayload struct {
	RequestID string `json:"request_id,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
}

// Metrics — payload кадра metrics (см. protocol.md §5.2).
type Metrics struct {
	TS        int64    `json:"ts"`
	Hostname  string   `json:"hostname"`
	OS        string   `json:"os"`
	Kernel    string   `json:"kernel"`
	Arch      string   `json:"arch"`
	UptimeSec uint64   `json:"uptime_sec"`
	CPU       CPU      `json:"cpu"`
	Memory    Memory   `json:"memory"`
	Disk      Disk     `json:"disk"`
	Network   Network  `json:"network"`
	TempCPUC  *float64 `json:"temp_cpu_c,omitempty"`
	GPU       *GPU     `json:"gpu,omitempty"`
	Power     Power    `json:"power"`
}

type CPU struct {
	Percent float64 `json:"percent"`
	Load1   float64 `json:"load1"`
	Load5   float64 `json:"load5"`
	Load15  float64 `json:"load15"`
	Cores   int     `json:"cores"`
}

type Memory struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	Available uint64 `json:"available"`
	SwapTotal uint64 `json:"swap_total"`
	SwapUsed  uint64 `json:"swap_used"`
}

type Disk struct {
	Path    string  `json:"path"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Percent float64 `json:"percent"`
}

type Network struct {
	RxBps      float64     `json:"rx_bps"`
	TxBps      float64     `json:"tx_bps"`
	Interfaces []Interface `json:"interfaces"`
}

type Interface struct {
	Name    string `json:"name"`
	RxBytes uint64 `json:"rx_bytes"`
	TxBytes uint64 `json:"tx_bytes"`
}

type GPU struct {
	Name        string   `json:"name"`
	TempC       *float64 `json:"temp_c,omitempty"`
	UtilPercent *float64 `json:"util_percent,omitempty"`
}

type Power struct {
	Reboot   bool `json:"reboot"`
	Shutdown bool `json:"shutdown"`
	Sleep    bool `json:"sleep"`
}

// DecodeFrame разбирает и валидирует конверт входящего кадра.
func DecodeFrame(data []byte) (Frame, error) {
	if len(data) > MaxFrameSize {
		return Frame{}, ErrFrameTooLarge
	}
	var f Frame
	if err := json.Unmarshal(data, &f); err != nil {
		return Frame{}, fmt.Errorf("invalid json: %w", err)
	}
	if f.V != Version {
		return Frame{}, fmt.Errorf("unsupported version %d", f.V)
	}
	if f.Type == "" {
		return Frame{}, errors.New("missing frame type")
	}
	if len(f.Payload) == 0 {
		return Frame{}, errors.New("missing payload")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(f.Payload, &object); err != nil || object == nil {
		return Frame{}, errors.New("payload must be a JSON object")
	}
	return f, nil
}

// DecodePayload разбирает payload кадра в типизированную структуру.
func DecodePayload(f Frame, dst any) error {
	if err := json.Unmarshal(f.Payload, dst); err != nil {
		return fmt.Errorf("invalid payload for %s: %w", f.Type, err)
	}
	return nil
}

// EncodeFrame собирает кадр и проверяет лимит входящего кадра (64 КБ).
func EncodeFrame(frameType, id string, payload any) ([]byte, error) {
	return EncodeFrameWithLimit(frameType, id, payload, MaxFrameSize)
}

// EncodeFrameWithLimit собирает кадр с явным лимитом размера. Сервер
// использует больший лимит для исходящих кадров (exec_result до 256 КБ вывода).
func EncodeFrameWithLimit(frameType, id string, payload any, maxSize int) ([]byte, error) {
	raw, err := encodePayload(payload)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(Frame{V: Version, Type: frameType, ID: id, Payload: raw})
	if err != nil {
		return nil, fmt.Errorf("marshal frame: %w", err)
	}
	if maxSize > 0 && len(data) > maxSize {
		return nil, ErrFrameTooLarge
	}
	return data, nil
}

func encodePayload(payload any) (json.RawMessage, error) {
	switch v := payload.(type) {
	case nil:
		return json.RawMessage("{}"), nil
	case json.RawMessage:
		if len(v) == 0 {
			return json.RawMessage("{}"), nil
		}
		return v, nil
	default:
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal payload: %w", err)
		}
		return raw, nil
	}
}

// IsLowerHex проверяет, что строка состоит только из [0-9a-f].
func IsLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return len(s) > 0
}

// ValidPub — 32 байта Ed25519 в hex (64 символа).
func ValidPub(s string) bool { return len(s) == 64 && IsLowerHex(s) }

// ValidSig — 64 байта Ed25519-подписи в hex (128 символов).
func ValidSig(s string) bool { return len(s) == 128 && IsLowerHex(s) }

// ValidNonce — 16..128 hex-символов.
func ValidNonce(s string) bool {
	return len(s) >= 16 && len(s) <= 128 && IsLowerHex(s)
}
