package server

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/pairing"
	"senator-connect/agent/internal/proto"
)

func (c *conn) handleHello(frame proto.Frame) bool {
	var payload proto.HelloPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad hello payload")
		return false
	}
	if !proto.ValidPub(payload.ClientPub) || !proto.ValidNonce(payload.ClientNonce) {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "invalid client_pub or client_nonce")
		return false
	}
	if c.helloSeen {
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "duplicate hello")
		return true
	}
	if _, ok := c.srv.opts.Clients.Has(payload.ClientPub); !ok {
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "unknown client")
		return true
	}
	challenge, err := c.srv.opts.Auth.NewChallenge(payload.ClientPub, payload.ClientNonce)
	if err != nil {
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "challenge rejected")
		return true
	}
	c.helloSeen = true
	c.pendingChallenge = &challenge
	_ = c.send(proto.TypeChallenge, frame.ID, proto.ChallengePayload{
		ServerPub:   c.srv.opts.Auth.ServerPubHex(),
		ServerNonce: challenge.ServerNonce,
		Sig:         challenge.ServerSig,
	})
	return false
}

func (c *conn) handleAuth(frame proto.Frame) bool {
	var payload proto.AuthPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.pendingChallenge = nil
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad auth payload")
		return true
	}
	if c.pendingChallenge == nil {
		c.sendError(frame.ID, "", proto.CodeUnauthorized, "no pending challenge")
		return true
	}
	challenge := *c.pendingChallenge
	c.pendingChallenge = nil
	if err := c.srv.opts.Auth.VerifyAuth(challenge, payload.Sig); err != nil {
		if errors.Is(err, auth.ErrChallengeExpired) {
			c.sendError(frame.ID, "", proto.CodeUnauthorized, "challenge expired")
		} else {
			c.sendError(frame.ID, "", proto.CodeUnauthorized, "authentication failed")
		}
		return true
	}
	c.authed = true
	_ = c.ws.SetReadDeadline(time.Now().Add(c.srv.opts.PongTimeout))
	_ = c.send(proto.TypeAuthOK, frame.ID, proto.AuthOKPayload{
		AgentVersion: c.srv.opts.Version,
		Hostname:     c.srv.opts.Hostname,
		Actions:      c.srv.opts.Power.Actions(),
	})
	return false
}

func (c *conn) handlePairBegin(frame proto.Frame) bool {
	var payload proto.PairBeginPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad pair_begin payload")
		return false
	}
	if !proto.ValidPub(payload.ClientPub) || !proto.ValidNonce(payload.ClientNonce) ||
		!validClientName(payload.ClientName) || payload.Code == "" {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "invalid pair_begin fields")
		return false
	}
	if c.pairPending != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "pairing already in progress")
		return false
	}
	if err := c.srv.opts.Pairing.Check(payload.Code); err != nil {
		c.sendPairError(frame.ID, err)
		return false
	}
	serverPub := c.srv.opts.Auth.ServerPubHex()
	serverNonce, err := auth.RandomNonce()
	if err != nil {
		c.srv.opts.Pairing.Invalidate()
		c.sendError(frame.ID, "", proto.CodeInternal, "failed to generate nonce")
		return false
	}
	canonical := auth.Canonical(auth.DomainPair, payload.ClientPub, serverPub,
		payload.ClientNonce, serverNonce)
	proof := auth.Proof(payload.Code, canonical)
	c.pairPending = &pendingPair{
		clientPub:   payload.ClientPub,
		clientName:  strings.TrimSpace(payload.ClientName),
		clientNonce: payload.ClientNonce,
		serverNonce: serverNonce,
		canonical:   canonical,
		expiresAt:   time.Now().Add(c.srv.opts.Pairing.TTL()),
	}
	_ = c.send(proto.TypePairChallenge, frame.ID, proto.PairChallengePayload{
		ServerPub:   serverPub,
		ServerNonce: serverNonce,
		Proof:       proof,
		CertSHA256:  c.srv.opts.Identity.CertSHA256,
	})
	return false
}

func (c *conn) handlePairFinish(frame proto.Frame) bool {
	var payload proto.PairFinishPayload
	if err := proto.DecodePayload(frame, &payload); err != nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "bad pair_finish payload")
		return false
	}
	if c.pairPending == nil {
		c.sendError(frame.ID, "", proto.CodeBadRequest, "no pending pairing")
		return false
	}
	pending := c.pairPending
	c.pairPending = nil
	if time.Now().After(pending.expiresAt) {
		c.srv.opts.Pairing.Invalidate()
		c.sendError(frame.ID, "", proto.CodePairExpired, "pairing expired")
		return false
	}
	if err := auth.Verify(pending.clientPub, pending.canonical, payload.Sig); err != nil {
		c.srv.opts.Pairing.Invalidate()
		c.sendError(frame.ID, "", proto.CodePairBadSignature, "bad pairing signature")
		return false
	}
	now := time.Now()
	client := clients.Client{
		Pub:     pending.clientPub,
		Name:    pending.clientName,
		AddedAt: now.Unix(),
	}
	if err := c.srv.opts.Clients.Add(client); err != nil {
		c.srv.opts.Pairing.Invalidate()
		if errors.Is(err, clients.ErrExists) {
			c.sendError(frame.ID, "", proto.CodeBadRequest, "client already paired")
		} else {
			c.sendError(frame.ID, "", proto.CodeInternal, "failed to save client")
		}
		return false
	}
	c.srv.opts.Pairing.Complete(pending.clientName)
	if c.srv.opts.OnPaired != nil {
		c.srv.opts.OnPaired(pending.clientName, pending.clientPub)
	}
	_ = c.send(proto.TypePairOK, frame.ID, proto.PairOKPayload{
		ServerPub:  c.srv.opts.Auth.ServerPubHex(),
		ServerName: c.srv.opts.Hostname,
		CertSHA256: c.srv.opts.Identity.CertSHA256,
		PairedAt:   now.Unix(),
	})
	return false
}

func (c *conn) sendPairError(frameID string, err error) {
	switch {
	case errors.Is(err, pairing.ErrExpired):
		c.sendError(frameID, "", proto.CodePairExpired, "pairing code expired")
	case errors.Is(err, pairing.ErrTooManyAttempts):
		c.sendError(frameID, "", proto.CodePairTooMany, "too many pairing attempts")
	default:
		c.sendError(frameID, "", proto.CodePairInvalidCode, "invalid pairing code")
	}
}

func validClientName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed != "" && utf8.RuneCountInString(name) <= 64
}
