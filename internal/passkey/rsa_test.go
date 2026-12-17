package passkey

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"

	"wlatch/internal/config"
	"wlatch/internal/invite"
	"wlatch/internal/store"
)

// Covers the second advertised algorithm, including reconstructing its public
// key from SQLite. Chromium's virtual authenticator uses ES256.
func TestRS256RegistrationAndLogin(t *testing.T) {
	ctx := t.Context()
	c := config.Defaults()
	c.RPID = "example.test"
	c.RPName = "Example"
	origin := "https://example.test"
	c.Origins = []string{origin}
	c.RegistrationOrigin = origin
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(db, c)
	if err != nil {
		t.Fatal(err)
	}
	token, err := invite.Create(ctx, db, "RSA user", 0, time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	options, id, err := s.BeginRegistration(ctx, origin, token)
	if err != nil {
		t.Fatal(err)
	}
	ceremony, err := s.Take(id, origin, true)
	if err != nil {
		t.Fatal(err)
	}

	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := cbor.Marshal(map[int]any{1: 3, 3: -257, -1: private.N.Bytes(), -2: []byte{1, 0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	keyID := store.RandomBytes()
	flags := protocol.FlagUserPresent | protocol.FlagUserVerified
	authData := func(flags protocol.AuthenticatorFlags, count uint32) []byte {
		hash := sha256.Sum256([]byte(c.RPID))
		b := append([]byte(nil), hash[:]...)
		b = append(b, byte(flags))
		return binary.BigEndian.AppendUint32(b, count)
	}
	registration := authData(flags|protocol.FlagAttestedCredentialData, 0)
	registration = append(registration, make([]byte, 16)...)
	registration = binary.BigEndian.AppendUint16(registration, uint16(len(keyID)))
	registration = append(registration, keyID...)
	registration = append(registration, publicKey...)
	att, err := cbor.Marshal(map[string]any{"fmt": "none", "authData": registration, "attStmt": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	clientData := func(kind, challenge string) []byte {
		data, err := json.Marshal(map[string]string{"type": kind, "challenge": challenge, "origin": origin})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	encode := base64.RawURLEncoding.EncodeToString
	response := func(fields map[string]string) []byte {
		raw, err := json.Marshal(map[string]any{"id": encode(keyID), "rawId": encode(keyID), "type": "public-key", "response": fields})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	err = s.FinishRegistration(ctx, ceremony, response(map[string]string{
		"clientDataJSON":    encode(clientData("webauthn.create", options.Response.Challenge.String())),
		"attestationObject": encode(att),
	}))
	if err != nil {
		t.Fatal(err)
	}

	// A fresh gate has only the persistent account and credential.
	s, err = New(db, c)
	if err != nil {
		t.Fatal(err)
	}
	login, id, err := s.BeginLogin(origin, "/private")
	if err != nil {
		t.Fatal(err)
	}
	ceremony, err = s.Take(id, origin, false)
	if err != nil {
		t.Fatal(err)
	}
	data := clientData("webauthn.get", login.Response.Challenge.String())
	signed := authData(flags, 1)
	clientHash := sha256.Sum256(data)
	message := sha256.Sum256(append(bytes.Clone(signed), clientHash[:]...))
	signature, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, message[:])
	if err != nil {
		t.Fatal(err)
	}
	assertion := response(map[string]string{"clientDataJSON": encode(data), "authenticatorData": encode(signed),
		"signature": encode(signature), "userHandle": encode(options.Response.User.ID.(protocol.URLEncodedBase64))})
	session, _, err := s.FinishLogin(ctx, ceremony, assertion, "example.test", "127.0.0.1", "test", c.SessionAbsolute)
	if err != nil || session == "" {
		t.Fatal("RSA login failed", err)
	}
}
