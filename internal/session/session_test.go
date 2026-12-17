package session

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"wlatch/internal/store"
)

func seeded(t *testing.T, be bool) (*store.DB, Assertion) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec("INSERT INTO users(id,handle,name,created_at) VALUES(1,?,'first',0),(2,?,'second',0)", store.RandomBytes(), store.RandomBytes()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO credentials(user_id,credential_id,public_key,backup_eligible,backup_state,created_at)
		VALUES(1,x'01',x'02',?,0,0)`, be); err != nil {
		t.Fatal(err)
	}
	return db, Assertion{UserID: 1, KeyID: 1, BackupEligible: be, Host: "example.com"}
}

func TestCounterPolicy(t *testing.T) {
	for _, be := range []bool{false, true} {
		db, a := seeded(t, be)
		var highest uint32
		for _, received := range []uint32{0, 0, 8, 8, 4, 0, 12} {
			highest = max(highest, received)
			a.Counter = received
			a.BackupState = be && received > 0
			token, _, err := Issue(t.Context(), db, a, time.Hour)
			var stored uint32
			var bs bool
			if readErr := db.QueryRow("SELECT sign_count,backup_state FROM credentials WHERE id=1").Scan(&stored, &bs); readErr != nil {
				t.Fatal(readErr)
			}
			if stored != highest {
				t.Fatalf("high-water mark %d, want %d", stored, highest)
			}
			if !be && errors.Is(err, ErrCounter) {
				if token != "" || received > stored || stored == 0 {
					t.Fatal("unexpected counter rejection")
				}
				continue
			}
			if err != nil || token == "" || bs != a.BackupState {
				t.Fatalf("BE=%v received=%d stored=%d state=%v err=%v", be, received, stored, bs, err)
			}
		}
		var n int
		if err := db.QueryRow("SELECT count(*) FROM sessions").Scan(&n); err != nil {
			t.Fatal(err)
		}
		want := 4
		if be {
			want = 7
		}
		if n != want {
			t.Fatalf("BE=%v sessions=%d, want %d", be, n, want)
		}
		a.BackupEligible = !be
		if _, _, err := Issue(t.Context(), db, a, time.Hour); !errors.Is(err, ErrChanged) {
			t.Fatal(err)
		}
	}
}

func TestSessionsAndAdministrativeRaces(t *testing.T) {
	db, a := seeded(t, true)
	ctx := t.Context()
	issue := func() string {
		t.Helper()
		raw, _, err := Issue(ctx, db, a, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	verify := func(token, host string, want int64) {
		t.Helper()
		uid, err := Verify(ctx, db, token, host, time.Hour)
		if err != nil || uid != want {
			t.Fatalf("host %s got %d want %d err=%v", host, uid, want, err)
		}
	}
	first, other := issue(), issue()
	if first == other {
		t.Fatal("session IDs repeated")
	}
	verify(first, a.Host, 1)
	verify(first, "app.example.com", 0)
	if err := Logout(ctx, db, first, "app.example.com"); err != nil {
		t.Fatal(err)
	}
	verify(first, a.Host, 1)
	if err := Logout(ctx, db, first, a.Host); err != nil {
		t.Fatal(err)
	}
	verify(first, a.Host, 0)
	verify(other, a.Host, 1)
	if err := SetDisabled(ctx, db, 1, true); err != nil {
		t.Fatal(err)
	}
	verify(other, a.Host, 0)
	if _, _, err := Issue(ctx, db, a, time.Hour); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if _, _, err := store.LookupOwner(ctx, db, []byte{1}, make([]byte, 32)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unrelated handle matched", err)
	}
	if err := SetDisabled(ctx, db, 1, false); err != nil {
		t.Fatal(err)
	}
	verify(other, a.Host, 0)
	one, two := issue(), issue()
	if err := DeleteKey(ctx, db, 1); err != nil {
		t.Fatal(err)
	}
	verify(one, a.Host, 0)
	verify(two, a.Host, 0)
	if _, _, err := Issue(ctx, db, a, time.Hour); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
}

func TestShortIdleWindow(t *testing.T) {
	db, assertion := seeded(t, true)
	token, expires, err := Issue(t.Context(), db, assertion, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	start := expires.Add(-time.Hour)
	for elapsed := 30 * time.Second; elapsed <= 4*time.Minute; elapsed += 30 * time.Second {
		user, err := verifyAt(t.Context(), db, token, assertion.Host, 2*time.Minute, start.Add(elapsed))
		if err != nil || user != assertion.UserID {
			t.Fatalf("active at %s: %d, %v", elapsed, user, err)
		}
	}
	if user, err := verifyAt(t.Context(), db, token, assertion.Host, 2*time.Minute, start.Add(6*time.Minute)); err != nil || user != 0 {
		t.Fatalf("idle expiry: %d, %v", user, err)
	}
}
