package invite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"wlatch/internal/store"
)

func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func issue(t *testing.T, db *store.DB, name string, userID int64, first bool) (string, Grant) {
	t.Helper()
	raw, err := Create(t.Context(), db, name, userID, time.Hour, first)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Lookup(t.Context(), db, raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw, g
}

func key(id string) *webauthn.Credential {
	return &webauthn.Credential{ID: []byte(id), PublicKey: []byte("stored public key"), Flags: webauthn.CredentialFlags{BackupEligible: true}}
}

func count(t *testing.T, db *store.DB, query string, want int, args ...any) {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil || n != want {
		t.Fatalf("query %s: got %d, want %d, error %v", query, n, want, err)
	}
}

func TestInitAndConcurrentRedemption(t *testing.T) {
	db := openDB(t)
	ctx := t.Context()
	old, oldGrant := issue(t, db, "first", 0, true)
	newer, _ := issue(t, db, "other", 0, false)
	raw, g := issue(t, db, "owner", 0, true)
	for _, token := range []string{old, newer} {
		if _, err := Lookup(ctx, db, token); !errors.Is(err, Invalid("revoked")) {
			t.Fatal(err)
		}
	}
	if err := Complete(ctx, db, oldGrant, key("old")); !errors.Is(err, Invalid("revoked")) {
		t.Fatal(err)
	}
	g2, err := Lookup(ctx, db, raw)
	if err != nil {
		t.Fatal(err)
	}
	count(t, db, "SELECT count(*) FROM users", 0)
	count(t, db, "SELECT count(*) FROM invites WHERE token_hash=? AND length(token_hash)=32", 1, store.Hash(raw))
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, grant := range []Grant{g, g2} {
		go func() { <-start; results <- Complete(ctx, db, grant, key([]string{"one", "two"}[i])) }()
	}
	close(start)
	var won, lost int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			won++
		case errors.Is(err, Invalid("concurrent_use")):
			lost++
		default:
			t.Fatal(err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("won %d, lost %d", won, lost)
	}
	count(t, db, "SELECT count(*) FROM users", 1)
	count(t, db, "SELECT count(*) FROM credentials", 1)
	count(t, db, "SELECT count(*) FROM sessions", 0)
	if _, err = Lookup(ctx, db, raw); !errors.Is(err, Invalid("used")) {
		t.Fatal(err)
	}
	if _, err = Create(ctx, db, "again", 0, time.Hour, true); err == nil {
		t.Fatal("second init after registration")
	}
}

func TestTargetAndRollback(t *testing.T) {
	db := openDB(t)
	ctx := t.Context()
	_, g := issue(t, db, "소유자", 0, true)
	if err := Complete(ctx, db, g, key("original")); err != nil {
		t.Fatal(err)
	}
	raw, add := issue(t, db, "", 1, false)
	if len(add.User.Keys) != 1 || string(add.User.Keys[0].ID) != "original" || string(add.User.Handle) != string(g.User.Handle) {
		t.Fatal("existing credential exclusion or handle missing")
	}
	if _, err := db.Exec("UPDATE users SET disabled=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := Lookup(ctx, db, raw); !errors.Is(err, store.ErrDisabled) {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, add, key("second")); !errors.Is(err, store.ErrDisabled) {
		t.Fatal(err)
	}
	count(t, db, "SELECT count(*) FROM invites WHERE id=? AND used_at IS NULL", 1, add.ID)
	if _, err := db.Exec("UPDATE users SET disabled=0"); err != nil {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, add, key("second")); err != nil {
		t.Fatal(err)
	}
	_, dup := issue(t, db, "new", 0, false)
	if err := Complete(ctx, db, dup, key("original")); !errors.Is(err, store.ErrDuplicate) {
		t.Fatal(err)
	}
	count(t, db, "SELECT count(*) FROM users", 1)
	count(t, db, "SELECT count(*) FROM invites WHERE id=? AND used_at IS NULL", 1, dup.ID)

	expired, c := issue(t, db, "expires", 0, false)
	if _, err := db.Exec("UPDATE invites SET expires_at=0 WHERE id=?", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Lookup(ctx, db, expired); !errors.Is(err, Invalid("expired")) {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, c, key("expired")); !errors.Is(err, Invalid("expired")) {
		t.Fatal(err)
	}
	if err := store.Cleanup(context.Background(), db, time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	count(t, db, "SELECT count(*) FROM invites WHERE id=?", 0, c.ID)
}
