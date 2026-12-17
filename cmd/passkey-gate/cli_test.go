package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"wlatch/internal/invite"
	"wlatch/internal/session"
	"wlatch/internal/store"
)

func TestAdministrativeCommandsShareLiveDatabase(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "gate.db")
	cfg := filepath.Join(dir, "gate.yaml")
	t.Setenv("WLATCH_DB_PATH", path)
	if err := os.WriteFile(cfg, []byte("rp_id: example.test\nrp_name: Example\norigins: [https://example.test]\nregistration_origin: https://example.test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	var secrets []string
	call := func(ok bool, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := run(ctx, append([]string{"--config", cfg}, args...), &out, &logs)
		if (err == nil) != ok {
			t.Fatalf("%v: %v", args, err)
		}
		return strings.TrimSpace(out.String())
	}
	token := func(args ...string) string {
		t.Helper()
		link, err := url.Parse(call(true, args...))
		if err != nil || link.Scheme != "https" || link.Host != "example.test" || link.Path != "/_auth/register" || len(link.Fragment) != 43 || link.RawQuery != "" {
			t.Fatal("unexpected invite URL")
		}
		secrets = append(secrets, link.Fragment)
		return link.Fragment
	}
	first := token("init")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	add := func(raw string, id byte) {
		t.Helper()
		g, err := invite.Lookup(ctx, db, raw)
		if err != nil {
			t.Fatal(err)
		}
		err = invite.Complete(ctx, db, g, &webauthn.Credential{ID: []byte{id}, PublicKey: []byte("public"), Flags: webauthn.CredentialFlags{BackupEligible: true}})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(first, 1)
	call(false, "init")
	add(token("invite", "--name", "두번째", "--ttl", "2h"), 2)
	add(token("invite", "--user", "1"), 3)
	if got := call(true, "users"); !strings.Contains(got, "Owner") || !strings.Contains(got, "두번째") {
		t.Fatal(got)
	}
	if got := call(true, "passkeys", "--user", "1"); len(strings.Split(got, "\n")) != 3 || !strings.Contains(got, "BS") {
		t.Fatal(got)
	}
	if got := call(true, "passkeys"); len(strings.Split(got, "\n")) != 4 {
		t.Fatal(got)
	}
	pending := token("invite", "--user", "1")
	grant, err := invite.Lookup(ctx, db, pending)
	if err != nil {
		t.Fatal(err)
	}
	token("invite", "--name", "pending")
	if got := call(true, "invites"); len(strings.Split(got, "\n")) != 3 || strings.Contains(got, pending) {
		t.Fatal("invite listing")
	}
	call(true, "invite", "revoke", fmt.Sprint(grant.ID))
	call(true, "invite", "revoke", "--all")
	if got := call(true, "invites"); len(strings.Split(got, "\n")) != 1 {
		t.Fatal(got)
	}
	call(false, "invite", "--name", "bad", "--user", "1")
	call(false, "invite", "--user", "0")
	call(false, "invite", "--name", "bad", "--ttl", "0s")

	newSession := func(user int64) string {
		t.Helper()
		raw, _, err := session.Issue(ctx, db, session.Assertion{UserID: user, KeyID: user, Host: "example.test", BackupEligible: true}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, raw)
		return raw
	}
	valid := func(raw string, expected int64) {
		t.Helper()
		uid, err := session.Verify(ctx, db, raw, "example.test", time.Hour)
		if err != nil || uid != expected {
			t.Fatal(uid, err)
		}
	}
	one, two := newSession(1), newSession(2)
	call(false, "sessions", "revoke")
	call(false, "sessions", "revoke", "--user", "0")
	call(false, "sessions", "revoke", "--all", "--user", "1")
	valid(one, 1)
	call(true, "sessions", "revoke", "--user", "1")
	valid(one, 0)
	valid(two, 2)
	call(true, "sessions", "revoke", "--all")
	valid(two, 0)
	one = newSession(1)
	call(true, "user", "disable", "1")
	valid(one, 0)
	call(false, "invite", "--user", "1")
	call(true, "user", "enable", "1")
	valid(one, 0)
	one = newSession(1)
	call(true, "passkey", "delete", "3")
	valid(one, 0)
	if got := call(true, "passkeys", "--user", "1"); len(strings.Split(got, "\n")) != 2 {
		t.Fatal(got)
	}
	for _, secret := range secrets {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("raw secret in audit log")
		}
	}
	events := map[string]bool{}
	dec := json.NewDecoder(&logs)
	for {
		var entry map[string]any
		err := dec.Decode(&entry)
		if err == io.EOF {
			break
		}
		if err != nil || entry["time"] == nil || entry["ip"] == nil || entry["user_agent"] == nil {
			t.Fatal("missing audit context", err)
		}
		events[entry["msg"].(string)] = true
	}
	for _, name := range []string{"invite.created", "invite.used", "invite.revoked", "credential.registered", "credential.deleted", "user.disabled", "user.enabled", "session.revoked"} {
		if !events[name] {
			t.Error("missing event", name)
		}
	}
}

func TestRestoreEventsSurviveLogLevel(t *testing.T) {
	for _, level := range []string{"warn", "error"} {
		t.Run(level, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "gate.db")
			t.Setenv("WLATCH_DB_PATH", path)
			t.Setenv("WLATCH_LOG_LEVEL", level)
			db, err := store.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			token, err := invite.Create(ctx, db, "owner", 0, time.Hour, true)
			if err != nil {
				t.Fatal(err)
			}
			grant, err := invite.Lookup(ctx, db, token)
			if err != nil {
				t.Fatal(err)
			}
			if err = invite.Complete(ctx, db, grant, &webauthn.Credential{ID: []byte{1}, PublicKey: []byte("key")}); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			for _, args := range [][]string{{"passkey", "delete", "1"}, {"user", "disable", "1"}} {
				if err := run(ctx, append([]string{"--config", "../../config.example.yaml"}, args...), io.Discard, &logs); err != nil {
					t.Fatal(err)
				}
			}
			decoder := json.NewDecoder(&logs)
			for _, event := range []string{"credential.deleted", "user.disabled"} {
				var entry map[string]any
				if err := decoder.Decode(&entry); err != nil || entry["msg"] != event || entry["user_id"] != float64(1) || entry["level"] != "INFO" {
					t.Fatal(event, entry, err)
				}
				if event == "credential.deleted" && entry["credential_id"] != float64(1) {
					t.Fatal("missing credential ID")
				}
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				t.Error("unexpected extra audit record")
			}
		})
	}
}

func TestRestoreCommandsRequireExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restore.db")
	t.Setenv("WLATCH_DB_PATH", path)
	var logs bytes.Buffer
	for _, command := range []string{"sessions", "invite"} {
		err := run(t.Context(), []string{"--config", "../../config.example.yaml", command, "revoke", "--all"}, io.Discard, &logs)
		if !os.IsNotExist(err) || logs.Len() != 0 {
			t.Fatalf("%s: %v, log %q", command, err, logs.String())
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s created a database", command)
		}
	}
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for range 2 {
		for _, command := range []string{"sessions", "invite"} {
			if err := run(t.Context(), []string{"--config", "../../config.example.yaml", command, "revoke", "--all"}, io.Discard, &logs); err != nil {
				t.Fatal(err)
			}
		}
	}
}
