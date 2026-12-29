package auth_test

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/proto"
)

type vectorKey struct {
	SeedHex string `json:"seed_hex"`
	PubHex  string `json:"pub_hex"`
}

type vectorDoc struct {
	Keys struct {
		Client vectorKey `json:"client"`
		Server vectorKey `json:"server"`
	} `json:"keys"`
	Pair struct {
		Code            string `json:"code"`
		ClientPub       string `json:"client_pub"`
		ServerPub       string `json:"server_pub"`
		ClientNonce     string `json:"client_nonce"`
		ServerNonce     string `json:"server_nonce"`
		Canonical       string `json:"canonical"`
		ProofHex        string `json:"proof_hex"`
		ClientSignature string `json:"client_signature_hex"`
	} `json:"pair"`
	Auth struct {
		ClientPub       string `json:"client_pub"`
		ServerPub       string `json:"server_pub"`
		ClientNonce     string `json:"client_nonce"`
		ServerNonce     string `json:"server_nonce"`
		Canonical       string `json:"canonical"`
		ServerSignature string `json:"server_signature_hex"`
		ClientSignature string `json:"client_signature_hex"`
	} `json:"auth"`
}

func loadVectors(t *testing.T) vectorDoc {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "testdata", "vectors.json"))
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var doc vectorDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	return doc
}

func keyFromSeed(t *testing.T, seedHex string) (ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	seed, err := hex.DecodeString(seedHex)
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatalf("bad seed hex %q: %v", seedHex, err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return priv, pub
}

func TestVectors(t *testing.T) {
	doc := loadVectors(t)
	clientPriv, clientPub := keyFromSeed(t, doc.Keys.Client.SeedHex)
	serverPriv, serverPub := keyFromSeed(t, doc.Keys.Server.SeedHex)
	if hex.EncodeToString(clientPub) != doc.Keys.Client.PubHex {
		t.Fatal("client pub mismatch")
	}
	if hex.EncodeToString(serverPub) != doc.Keys.Server.PubHex {
		t.Fatal("server pub mismatch")
	}

	pairCanonical := auth.Canonical(auth.DomainPair, doc.Pair.ClientPub, doc.Pair.ServerPub,
		doc.Pair.ClientNonce, doc.Pair.ServerNonce)
	if pairCanonical != doc.Pair.Canonical {
		t.Fatalf("pair canonical mismatch:\nwant %q\ngot  %q", doc.Pair.Canonical, pairCanonical)
	}
	if got := auth.Proof(doc.Pair.Code, pairCanonical); got != doc.Pair.ProofHex {
		t.Fatalf("proof mismatch: want %s got %s", doc.Pair.ProofHex, got)
	}
	if err := auth.VerifyProof(strings.ToLower(doc.Pair.Code), pairCanonical, doc.Pair.ProofHex); err != nil {
		t.Fatalf("VerifyProof: %v", err)
	}
	if err := auth.VerifyProof(doc.Pair.Code, pairCanonical, strings.Repeat("00", 32)); err == nil {
		t.Fatal("wrong proof accepted")
	}
	if got := auth.Sign(clientPriv, pairCanonical); got != doc.Pair.ClientSignature {
		t.Fatalf("pair signature mismatch: want %s got %s", doc.Pair.ClientSignature, got)
	}
	if err := auth.Verify(doc.Pair.ClientPub, pairCanonical, doc.Pair.ClientSignature); err != nil {
		t.Fatalf("pair signature verify: %v", err)
	}

	authCanonical := auth.Canonical(auth.DomainAuth, doc.Auth.ClientPub, doc.Auth.ServerPub,
		doc.Auth.ClientNonce, doc.Auth.ServerNonce)
	if authCanonical != doc.Auth.Canonical {
		t.Fatalf("auth canonical mismatch")
	}
	if got := auth.Sign(serverPriv, authCanonical); got != doc.Auth.ServerSignature {
		t.Fatalf("server signature mismatch: want %s got %s", doc.Auth.ServerSignature, got)
	}
	if got := auth.Sign(clientPriv, authCanonical); got != doc.Auth.ClientSignature {
		t.Fatalf("client signature mismatch: want %s got %s", doc.Auth.ClientSignature, got)
	}
	if err := auth.Verify(doc.Auth.ServerPub, authCanonical, doc.Auth.ServerSignature); err != nil {
		t.Fatalf("server signature verify: %v", err)
	}
	if err := auth.Verify(doc.Auth.ClientPub, authCanonical, doc.Auth.ClientSignature); err != nil {
		t.Fatalf("client signature verify: %v", err)
	}
}

func TestVerifyRejectsBadSignatureAndKeys(t *testing.T) {
	doc := loadVectors(t)
	_, clientPub := keyFromSeed(t, doc.Keys.Client.SeedHex)
	_, serverPub := keyFromSeed(t, doc.Keys.Server.SeedHex)

	if err := auth.Verify(doc.Auth.ClientPub, doc.Auth.Canonical, doc.Auth.ClientSignature); err != nil {
		t.Fatalf("valid client signature should verify: %v", err)
	}
	// Серверная подпись не подходит для ключа клиента.
	if err := auth.Verify(doc.Auth.ClientPub, doc.Auth.Canonical, doc.Auth.ServerSignature); err == nil {
		t.Fatal("foreign signature accepted")
	}
	if err := auth.Verify(hex.EncodeToString(clientPub), doc.Auth.Canonical+"x", doc.Auth.ClientSignature); err == nil {
		t.Fatal("signature over modified message accepted")
	}
	if err := auth.Verify(hex.EncodeToString(serverPub), doc.Auth.Canonical, doc.Auth.ClientSignature); err == nil {
		t.Fatal("signature with wrong key accepted")
	}
	badInputs := []struct{ pub, sig string }{
		{"", doc.Auth.ClientSignature},
		{"zz", doc.Auth.ClientSignature},
		{strings.ToUpper(doc.Auth.ClientPub), doc.Auth.ClientSignature},
		{doc.Auth.ClientPub, strings.ToUpper(doc.Auth.ClientSignature)},
		{doc.Auth.ClientPub, "00"},
	}
	for _, in := range badInputs {
		if err := auth.Verify(in.pub, doc.Auth.Canonical, in.sig); err == nil {
			t.Fatalf("invalid input accepted: %+v", in)
		}
	}
}

func TestProofBindsClientPubAndCode(t *testing.T) {
	doc := loadVectors(t)
	otherPub := strings.Repeat("ab", 32)
	substituted := auth.Canonical(auth.DomainPair, otherPub, doc.Pair.ServerPub,
		doc.Pair.ClientNonce, doc.Pair.ServerNonce)
	if err := auth.VerifyProof(doc.Pair.Code, substituted, doc.Pair.ProofHex); err == nil {
		t.Fatal("proof accepted for substituted client_pub")
	}
	if err := auth.VerifyProof("WRONGCODE234", doc.Pair.Canonical, doc.Pair.ProofHex); err == nil {
		t.Fatal("proof accepted for wrong code")
	}
}

func TestChallengeFlow(t *testing.T) {
	doc := loadVectors(t)
	clientPriv, _ := keyFromSeed(t, doc.Keys.Client.SeedHex)
	serverPriv, _ := keyFromSeed(t, doc.Keys.Server.SeedHex)
	now := time.Unix(1767000000, 0)
	svc := auth.NewServiceWithClock(serverPriv, 30*time.Second, func() time.Time { return now })

	clientNonce, err := auth.RandomNonce()
	if err != nil {
		t.Fatalf("RandomNonce: %v", err)
	}
	pending, err := svc.NewChallenge(doc.Keys.Client.PubHex, clientNonce)
	if err != nil {
		t.Fatalf("NewChallenge: %v", err)
	}
	if pending.ServerNonce == "" || pending.ServerNonce == clientNonce {
		t.Fatal("server nonce not generated")
	}
	if err := auth.Verify(svc.ServerPubHex(), pending.Canonical, pending.ServerSig); err != nil {
		t.Fatalf("server sig invalid: %v", err)
	}
	// Клиент проверяет серверную подпись по сохранённому server_pub.
	if svc.ServerPubHex() != doc.Keys.Server.PubHex {
		t.Fatal("server pub mismatch")
	}

	// Чужая подпись клиента.
	wrongSig := auth.Sign(serverPriv, pending.Canonical)
	if err := svc.VerifyAuth(pending, wrongSig); err == nil {
		t.Fatal("wrong client signature accepted")
	}
	// Подмена server_nonce ломает каноническую строку.
	tampered := pending
	tampered.ServerNonce = doc.Auth.ServerNonce
	if err := svc.VerifyAuth(tampered, auth.Sign(clientPriv, pending.Canonical)); err == nil {
		t.Fatal("tampered server nonce accepted")
	}
	// Верная подпись проходит один раз.
	goodSig := auth.Sign(clientPriv, pending.Canonical)
	if err := svc.VerifyAuth(pending, goodSig); err != nil {
		t.Fatalf("valid auth rejected: %v", err)
	}
	if err := svc.VerifyAuth(pending, goodSig); err == nil {
		t.Fatal("replayed auth accepted")
	}
	if _, err := svc.NewChallenge(doc.Keys.Client.PubHex, clientNonce); err == nil {
		t.Fatal("reused client nonce accepted")
	}
}

func TestChallengeExpires(t *testing.T) {
	doc := loadVectors(t)
	clientPriv, _ := keyFromSeed(t, doc.Keys.Client.SeedHex)
	serverPriv, _ := keyFromSeed(t, doc.Keys.Server.SeedHex)
	now := time.Unix(1767000000, 0)
	svc := auth.NewServiceWithClock(serverPriv, 30*time.Second, func() time.Time { return now })
	clientNonce, _ := auth.RandomNonce()
	pending, err := svc.NewChallenge(doc.Keys.Client.PubHex, clientNonce)
	if err != nil {
		t.Fatalf("NewChallenge: %v", err)
	}
	now = now.Add(31 * time.Second)
	sig := auth.Sign(clientPriv, pending.Canonical)
	if err := svc.VerifyAuth(pending, sig); err == nil {
		t.Fatal("expired challenge accepted")
	}
}

func TestChallengeRejectsBadInput(t *testing.T) {
	_, serverPriv := keyFromSeed(t, "fa47c97c32dea18dcd4d72190d8eef8cee9d0d4c57f0e8bd81f3a0a606eaff3a")
	svc := auth.NewService(serverPriv)
	if _, err := svc.NewChallenge("short", strings.Repeat("a", 64)); err == nil {
		t.Fatal("bad client pub accepted")
	}
	if _, err := svc.NewChallenge(strings.Repeat("ab", 32), "xyz"); err == nil {
		t.Fatal("bad nonce accepted")
	}
	if proto.ValidNonce("") {
		t.Fatal("empty nonce valid?")
	}
}
