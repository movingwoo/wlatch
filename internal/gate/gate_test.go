package gate

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wlatch/internal/store"
)

func TestReturnPath(t *testing.T) {
	for _, rd := range []string{"", "https://other.test", "//other.test", `/\other.test`, "/a\r\nb", "/\tb", "/\x7fb"} {
		if got := ReturnPath(rd); got != "/" {
			t.Errorf("accepted invalid path %q", rd)
		}
	}
	for _, rd := range []string{"/", "/one?next=%2Ftwo&x=a+b", "/보호/경로?항목=하나"} {
		if got := ReturnPath(rd); got != rd {
			t.Errorf("path changed: %q", rd)
		}
	}
}

func TestCheckAndExpiry(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "session.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	g := Gate{DB: db, Prefix: "/auth", Idle: time.Hour}
	req := CheckRequest{Method: "GET", URI: "/path?a=one&b=two", Host: "example.com", WantsHTML: true, SessionID: "wl2.test"}
	decision := func() Decision {
		t.Helper()
		d, err := g.Check(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := decision(); d.Allowed || d.LoginURL != "/auth/login?rd="+url.QueryEscape(req.URI) {
		t.Fatal(d)
	}
	req.Method = "POST"
	if d := decision(); d != (Decision{}) {
		t.Fatal(d)
	}
	req.Method = "GET"
	req.WantsHTML = false
	if d := decision(); d != (Decision{}) {
		t.Fatal(d)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	exec("INSERT INTO users(id,handle,name,created_at) VALUES(1,?,'name',0)", store.RandomBytes())
	exec("INSERT INTO sessions(id_hash,user_id,host,created_at,last_seen_at,expires_at) VALUES(?,1,?,0,?,?)", store.Hash(req.SessionID), req.Host, now.Add(-6*time.Minute).UnixMilli(), now.Add(time.Hour).UnixMilli())
	last := func() int64 {
		t.Helper()
		var seen int64
		if err := db.QueryRow("SELECT last_seen_at FROM sessions").Scan(&seen); err != nil {
			t.Fatal(err)
		}
		return seen
	}
	if d := decision(); !d.Allowed || d.User != "1" || last() < now.UnixMilli() {
		t.Fatal(d)
	}
	recent := now.Add(-4 * time.Minute).UnixMilli()
	exec("UPDATE sessions SET last_seen_at=?", recent)
	if !decision().Allowed || last() != recent {
		t.Fatal("touched too frequently")
	}
	exec("UPDATE sessions SET last_seen_at=?", now.Add(-time.Hour).UnixMilli())
	if decision().Allowed {
		t.Fatal("accepted idle-expired session")
	}
	exec("UPDATE sessions SET last_seen_at=?,expires_at=?", now.UnixMilli(), now.UnixMilli())
	if decision().Allowed {
		t.Fatal("accepted absolute-expired session")
	}
	if err := os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	if d, err := g.Check(ctx, req); err == nil || d.Allowed {
		t.Fatal("missing DB must fail closed")
	}
}
