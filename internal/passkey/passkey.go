// Package passkey owns WebAuthn ceremonies and their one-use server-side state.
package passkey

import (
	"container/heap"
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"wlatch/internal/config"
	"wlatch/internal/invite"
	"wlatch/internal/session"
	"wlatch/internal/store"
)

var (
	ErrFull     = errors.New("ceremony capacity reached")
	ErrCeremony = errors.New("invalid or expired ceremony")
	ErrResponse = errors.New("invalid WebAuthn response")
)

type Ceremony struct {
	data       *webauthn.SessionData
	grant      invite.Grant
	ReturnPath string
}

type Service struct {
	wa       *webauthn.WebAuthn
	db       *store.DB
	capacity int
	mu       sync.Mutex
	pending  map[string]*pendingCeremony
	expiry   expiryQueue
}

func New(db *store.DB, c config.Config) (*Service, error) {
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: c.Limits.CeremonyTTL, TimeoutUVD: c.Limits.CeremonyTTL}
	wa, err := webauthn.New(&webauthn.Config{
		RPID: c.RPID, RPDisplayName: c.RPName, RPOrigins: c.Origins, AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired,
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired()},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
	if err != nil {
		return nil, err
	}
	return &Service{wa: wa, db: db, capacity: c.Limits.Ceremonies, pending: make(map[string]*pendingCeremony)}, nil
}

func (s *Service) sweep(now time.Time) {
	for len(s.expiry) > 0 && !now.Before(s.expiry[0].data.Expires) {
		entry := heap.Pop(&s.expiry).(*pendingCeremony)
		delete(s.pending, entry.id)
	}
}

func (s *Service) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(time.Now())
}

func (s *Service) keep(c Ceremony) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) >= s.capacity {
		s.sweep(time.Now())
		if len(s.pending) >= s.capacity {
			return "", ErrFull
		}
	}
	id := store.Token()
	entry := &pendingCeremony{Ceremony: c, id: id}
	s.pending[id] = entry
	heap.Push(&s.expiry, entry)
	return id, nil
}

// Take burns the ID before any parsing, DB lookup or signature verification.
func (s *Service) Take(id, origin string, registration bool) (Ceremony, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.pending[id]
	if !ok {
		return Ceremony{}, ErrCeremony
	}
	delete(s.pending, id)
	heap.Remove(&s.expiry, c.index)
	if !time.Now().Before(c.data.Expires) || c.data.Origin != origin || (c.grant.ID != 0) != registration {
		return Ceremony{}, ErrCeremony
	}
	return c.Ceremony, nil
}

func (s *Service) BeginLogin(origin, rd string) (*protocol.CredentialAssertion, string, error) {
	opts, data, err := s.wa.BeginDiscoverableLogin(webauthn.WithLoginOrigin(origin))
	if err != nil {
		return nil, "", err
	}
	id, err := s.keep(Ceremony{data: data, ReturnPath: rd})
	return opts, id, err
}

func (s *Service) BeginRegistration(ctx context.Context, origin, token string) (*protocol.CredentialCreation, string, error) {
	g, err := invite.Lookup(ctx, s.db, token)
	if err != nil {
		return nil, "", err
	}
	params := []protocol.CredentialParameter{
		{Type: protocol.PublicKeyCredentialType, Algorithm: webauthncose.AlgES256},
		{Type: protocol.PublicKeyCredentialType, Algorithm: webauthncose.AlgRS256},
	}
	opts, data, err := s.wa.BeginRegistration(g.User, webauthn.WithRegistrationOrigin(origin),
		webauthn.WithCredentialParameters(params), webauthn.WithExclusions(g.User.Keys.CredentialDescriptors()))
	if err != nil {
		return nil, "", err
	}
	id, err := s.keep(Ceremony{data: data, grant: g})
	return opts, id, err
}

func (s *Service) FinishRegistration(ctx context.Context, c Ceremony, body []byte) error {
	p, err := protocol.ParseCredentialCreationResponseBytes(body)
	if err != nil || p.Response.CollectedClientData.Origin != c.data.Origin {
		return ErrResponse
	}
	cred, err := s.wa.CreateCredential(c.grant.User, *c.data, p)
	if err != nil {
		return ErrResponse
	}
	return invite.Complete(ctx, s.db, c.grant, cred)
}

func (s *Service) FinishLogin(ctx context.Context, c Ceremony, body []byte, host, ip, ua string, lifetime time.Duration) (string, time.Time, error) {
	p, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil || p.Response.CollectedClientData.Origin != c.data.Origin {
		return "", time.Time{}, ErrResponse
	}
	var owner store.User
	var keyID int64
	var lookupErr error
	lookup := func(rawID, handle []byte) (webauthn.User, error) {
		owner, keyID, lookupErr = store.LookupOwner(ctx, s.db, rawID, handle)
		return owner, lookupErr
	}
	_, verified, err := s.wa.ValidatePasskeyLogin(lookup, *c.data, p)
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return "", time.Time{}, lookupErr
	}
	if err != nil {
		return "", time.Time{}, ErrResponse
	}
	return session.Issue(ctx, s.db, session.Assertion{UserID: owner.ID, KeyID: keyID,
		Counter: p.Response.AuthenticatorData.Counter, BackupEligible: verified.Flags.BackupEligible, BackupState: verified.Flags.BackupState,
		Host: host, IP: ip, UserAgent: ua}, lifetime)
}
