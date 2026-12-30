package server

import (
	"errors"
	"time"

	"senator-connect/agent/internal/exec"
	"senator-connect/agent/internal/power"
	"senator-connect/agent/internal/proto"
)

func (c *conn) handleFrame(frame proto.Frame) (closeConn bool) {
	if c.authed {
		return c.handleAuthed(frame)
	}
	switch frame.Type {
	case proto.TypeHello:
		return c.handleHello(frame)
	case proto.TypeAuth:
		return c.handleAuth(frame)
	case proto.TypePairBegin:
		return c.handlePairBegin(frame)
	case proto.TypePairFinish:
		return c.handlePairFinish(frame)
	default:
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "authentication required")
		return false
	}
}

func (c *conn) handleAuthed(frame proto.Frame) bool {
	switch frame.Type {
	case proto.TypePing:
		_ = c.send(proto.TypePong, frame.ID, proto.PongPayload{T: time.Now().Unix()})
		return false
	case proto.TypeMetricsRequest:
		metrics := c.srv.opts.Metrics.Collect()
		_ = c.send(proto.TypeMetrics, frame.ID, metrics)
		return false
	case proto.TypeExec:
		// Команда может выполняться до 60 с; читаем кадры дальше, чтобы
		// замечать обрыв и обрабатывать другие запросы.
		go c.handleExec(frame)
		return false
	case proto.TypePower:
		c.handlePower(frame)
		return false
	case proto.TypeHello, proto.TypeAuth:
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "already authenticated")
		return true
	default:
		c.sendError(frame.ID, "", proto.CodeBadRequest, "unknown frame type")
		return false
	}
}

func (c *conn) handleExec(frame proto.Frame) {
	var payload proto.ExecPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad exec payload")
		return
	}
	if !c.srv.opts.ExecEnabled {
		c.sendError(frame.ID, payload.RequestID, proto.CodeExecDenied, "exec disabled")
		return
	}
	result, err := exec.Run(c.ctx, exec.Request{
		Command:        payload.Command,
		Dir:            c.srv.opts.ExecWorkDir,
		TimeoutMS:      payload.TimeoutMS,
		MaxOutputBytes: payload.MaxOutputBytes,
	})
	if err != nil {
		if errors.Is(err, exec.ErrBadRequest) {
			c.sendError(frame.ID, payload.RequestID, proto.CodeBadRequest, "invalid exec request")
		} else {
			c.sendError(frame.ID, payload.RequestID, proto.CodeExecFailed, "exec failed")
		}
		return
	}
	_ = c.send(proto.TypeExecResult, frame.ID, proto.ExecResult{
		RequestID:  payload.RequestID,
		ExitCode:   result.ExitCode,
		Stdout:     result.Stdout,
		Stderr:     result.Stderr,
		Truncated:  result.Truncated,
		TimedOut:   result.TimedOut,
		DurationMS: result.Duration.Milliseconds(),
	})
}

func (c *conn) handlePower(frame proto.Frame) {
	var payload proto.PowerPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad power payload")
		return
	}
	if err := c.srv.opts.Power.Validate(payload.Action); err != nil {
		if errors.Is(err, power.ErrUnsupportedAction) {
			c.sendError(frame.ID, payload.RequestID, proto.CodeUnsupportedAction, "unsupported action")
		} else {
			c.sendError(frame.ID, payload.RequestID, proto.CodePowerDenied, "action denied")
		}
		return
	}
	ack := proto.PowerAckPayload{RequestID: payload.RequestID, Action: payload.Action}
	if err := c.send(proto.TypePowerAck, frame.ID, ack); err != nil {
		return
	}
	c.srv.opts.Power.Start(payload.Action, func(error) {
		c.sendError(frame.ID, payload.RequestID, proto.CodePowerFailed, "power helper failed")
	})
}
