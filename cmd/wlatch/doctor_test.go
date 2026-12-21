package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wlatch/internal/config"
)

func TestDoctor(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "diagnostic.db")
	cfg := filepath.Join(dir, "config.yaml")
	t.Setenv("WLATCH_DB_PATH", db)
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/gate/healthz" {
			t.Errorf("unexpected gateway request %s %s", r.Method, r.URL)
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	}))
	defer gate.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "localhost:") || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected proxy request %s, %v", r.Host, r.Header)
		}
		switch r.URL.Path {
		case "/gate/verify", "/gate/healthz":
			w.WriteHeader(404)
		case "/gate/login":
			w.WriteHeader(200)
		case "/":
			if r.Header.Get("Accept") == "text/html" {
				http.Redirect(w, r, "/gate/login?rd=%2F", 302)
			} else {
				w.WriteHeader(401)
			}
		default:
			t.Error("unexpected proxy path", r.URL.Path)
		}
	}))
	defer proxy.Close()
	origin := strings.Replace(proxy.URL, "127.0.0.1", "localhost", 1)
	data := fmt.Sprintf("rp_id: localhost\nrp_name: Test\norigins: [%s]\nregistration_origin: %s\nlisten: %s\npath_prefix: /gate\n",
		origin, origin, gate.Listener.Addr())
	if err := os.WriteFile(cfg, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "active.yaml")
	if err := os.Symlink(cfg, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(cfg)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", link, "doctor"}
	var out bytes.Buffer
	if err := run(t.Context(), args, &out, io.Discard); err == nil || !strings.Contains(out.String(), "FAIL  Database") {
		t.Fatalf("missing DB should fail: %s, %v", out.String(), err)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatal("doctor created a database")
	}
	if err := run(t.Context(), []string{"--config", cfg, "init"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), args, &out, io.Discard); err != nil {
		t.Fatal(err, out.String())
	}
	for _, want := range []string{"Configuration: " + resolved, "RP ID", "Allowed origins", db, "Gateway health", "Reverse proxy " + origin, "Backup timer", "checks passed"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in report: %s", want, out.String())
		}
	}
	t.Run("healthy origin after timeout", func(t *testing.T) {
		slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer slow.Close()
		c, err := config.Load(cfg)
		if err != nil {
			t.Fatal(err)
		}
		c.Origins = []string{slow.URL, origin}
		results := make(map[string]error)
		checkNetwork(t.Context(), c, 500*time.Millisecond, func(name string, err error) {
			results[name] = err
		})
		if err := results["Reverse proxy "+slow.URL]; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected slow origin to time out: %v", results)
		}
		if err, ok := results["Reverse proxy "+origin]; !ok || err != nil {
			t.Fatalf("expected healthy origin to pass: %v", results)
		}
	})
	if err := os.Chmod(db, 0644); err != nil {
		t.Fatal(err)
	}
	gate.Close()
	out.Reset()
	if err := run(t.Context(), args, &out, io.Discard); err == nil || !strings.Contains(out.String(), "FAIL  Database") ||
		!strings.Contains(out.String(), "FAIL  Gateway health") || !strings.Contains(out.String(), "OK    Reverse proxy") {
		t.Fatal("expected independent failures", err, out.String())
	}
	if info, err := os.Stat(db); err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("doctor modified the DB permissions")
	}
}

func TestDoctorRejectsBrokenProxy(t *testing.T) {
	for _, path := range []string{"/gate/verify", "/gate/healthz", "/gate/login", "/", "redirect"} {
		t.Run(path, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == path:
					w.WriteHeader(503)
				case r.URL.Path == "/gate/login":
					w.WriteHeader(200)
				case r.URL.Path != "/":
					w.WriteHeader(404)
				case r.Header.Get("Accept") == "application/json":
					w.WriteHeader(401)
				default:
					http.Redirect(w, r, "https://other.test/gate/login?rd=%2F", 302)
				}
			}))
			defer proxy.Close()
			client := diagnosticClient("127.0.0.1:9000")
			if err := checkProxy(t.Context(), client, proxy.URL, "/gate"); err == nil {
				t.Fatal("bad proxy passed")
			}
		})
	}
}
