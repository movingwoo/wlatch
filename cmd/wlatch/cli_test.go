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

func TestDefaultConfigAndDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WLATCH_CONFIG", "wlatch.yaml")
	t.Setenv("WLATCH_DB_PATH", "")
	if err := os.Unsetenv("WLATCH_DB_PATH"); err != nil {
		t.Fatal(err)
	}
	cfg := "rp_id: example.test\nrp_name: Example\norigins: [https://example.test]\nregistration_origin: https://example.test\n"
	if err := os.WriteFile("wlatch.yaml", []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"help"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "Usage: wlatch ") || !strings.Contains(out.String(), "./wlatch.yaml") {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{
		{"users"}, {"invites"}, {"passkeys"}, {"passkeys", "--user", "1"},
		{"passkey", "rename", "1", "office"}, {"passkey", "delete", "1"},
		{"user", "disable", "1"}, {"sessions", "revoke", "--user", "1"},
		{"invite", "revoke", "1"}, {"invite", "--user", "1"},
	} {
		if err := run(t.Context(), args, io.Discard, io.Discard); !os.IsNotExist(err) {
			t.Fatalf("%v without a database: %v", args, err)
		}
		if _, err := os.Stat("wlatch.db"); !os.IsNotExist(err) {
			t.Fatalf("%v created a database", args)
		}
	}
	if err := run(t.Context(), []string{"init"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("wlatch.db"); err != nil {
		t.Fatal(err)
	}
}

func TestSameConfigFromDifferentDirectories(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfg := "rp_id: example.test\nrp_name: Example\norigins: [https://example.test]\nregistration_origin: https://example.test\ndb_path: state.db\n"
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WLATCH_CONFIG", path)
	t.Setenv("WLATCH_DB_PATH", "override.db")
	t.Chdir(t.TempDir())
	if err := run(t.Context(), []string{"init", "--name", "first"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "override.db")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("WLATCH_CONFIG", "missing.yaml")
	if err := run(t.Context(), []string{"invites"}, io.Discard, io.Discard); !os.IsNotExist(err) {
		t.Fatalf("missing WLATCH_CONFIG: %v", err)
	}
	var out bytes.Buffer
	err := run(t.Context(), []string{"--config", path, "invites"}, &out, io.Discard)
	if err != nil || !strings.Contains(out.String(), "first") {
		t.Fatalf("expected the original invitation: %s, %v", out.String(), err)
	}
	if _, err := os.Stat("override.db"); !os.IsNotExist(err) {
		t.Fatal("created a second database")
	}
}

func TestConfigSymlinksShareDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WLATCH_DB_PATH", "wlatch.db")
	if err := os.MkdirAll("actual/nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("alias", 0700); err != nil {
		t.Fatal(err)
	}
	cfg := "rp_id: example.test\nrp_name: Example\norigins: [https://example.test]\nregistration_origin: https://example.test\n"
	if err := os.WriteFile("actual/config.yaml", []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../actual/nested", "alias/link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../actual/config.yaml", "alias/file.yaml"); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", "alias/link/../config.yaml", "init", "--name", "first"}
	if err := run(t.Context(), args, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"actual/config.yaml", "alias/file.yaml"} {
		var out bytes.Buffer
		err := run(t.Context(), []string{"--config", path, "invites"}, &out, io.Discard)
		if err != nil || !strings.Contains(out.String(), "first") {
			t.Fatalf("expected the original invitation via %s: %s, %v", path, out.String(), err)
		}
	}
	if _, err := os.Stat("alias/wlatch.db"); !os.IsNotExist(err) {
		t.Fatalf("unexpected database beside the link: %v", err)
	}
}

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
	call(true, "passkey", "rename", "1", "  회사 맥북  ")
	if got := call(true, "passkeys", "--user", "1"); !strings.Contains(got, "LABEL") || strings.Count(got, "회사 맥북") != 1 {
		t.Fatalf("passkey label missing: %s", got)
	}
	if strings.Contains(call(true, "passkeys", "--user", "2"), "회사 맥북") || strings.Contains(logs.String(), "회사 맥북") {
		t.Fatal("label leaked across users or into the audit log")
	}
	call(false, "passkey", "rename", "999", "missing")
	call(false, "passkey", "rename", "0", "invalid")
	call(false, "passkey", "rename", "1")
	for _, label := range []string{"", "   ", "tab\tkey", "two\nlines", "\x1b[31m", "\xff", strings.Repeat("가", 65)} {
		call(false, "passkey", "rename", "1", label)
	}
	var label string
	if err := db.QueryRow("SELECT label FROM credentials WHERE id=1").Scan(&label); err != nil || label != "회사 맥북" {
		t.Fatalf("unexpected stored label: %q, %v", label, err)
	}
	call(true, "passkey", "rename", "1", "YubiKey")
	if got := call(true, "passkeys"); !strings.Contains(got, "YubiKey") || strings.Contains(got, "회사 맥북") {
		t.Fatalf("unexpected passkey listing: %s", got)
	}
	valid(one, 1)
	valid(two, 2)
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
		if err != nil || entry["time"] == nil || entry["ip"] == nil || entry["user_agent"] != "wlatch CLI" {
			t.Fatal("missing audit context", err)
		}
		events[entry["msg"].(string)] = true
	}
	for _, name := range []string{"invite.created", "invite.used", "invite.revoked", "credential.registered", "credential.renamed", "credential.deleted", "user.disabled", "user.enabled", "session.revoked"} {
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
