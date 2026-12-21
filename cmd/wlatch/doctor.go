package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"wlatch/internal/config"
)

func doctor(ctx context.Context, path string, out io.Writer) error {
	cfg, err := config.Load(path)
	source := cmp.Or(cfg.SourcePath, path, "environment only")
	if err != nil {
		return fmt.Errorf("FAIL  Configuration (%s): %w", source, err)
	}
	fmt.Fprintln(out, "OK    Configuration:", source)
	fmt.Fprintln(out, "OK    RP ID:", cfg.RPID)
	fmt.Fprintln(out, "OK    Allowed origins:", strings.Join(cfg.Origins, ", "))
	fmt.Fprintln(out, "OK    Registration origin:", cfg.RegistrationOrigin)

	failed := false
	check := func(name string, err error) {
		if err != nil {
			failed = true
			fmt.Fprintf(out, "FAIL  %s: %v\n", name, err)
		} else {
			fmt.Fprintf(out, "OK    %s\n", name)
		}
	}
	check("Database permissions "+cfg.DBPath, checkDatabase(cfg.DBPath))
	checkNetwork(ctx, cfg, 10*time.Second, check)
	if runtime.GOOS != "linux" || !systemdRunning() {
		fmt.Fprintln(out, "SKIP  Backup timer (no systemd)")
	} else {
		check("Backup timer wlatch-backup.timer", checkTimer(ctx))
	}
	if failed {
		return errors.New("one or more checks failed")
	}
	fmt.Fprintln(out, "All applicable checks passed.")
	return nil
}

func checkNetwork(ctx context.Context, cfg config.Config, originTimeout time.Duration, check func(string, error)) {
	client := diagnosticClient(cfg.Listen)
	health := "http://" + cfg.Listen + cfg.PathPrefix + "/healthz"
	check("Gateway health "+health, probe(ctx, client, health, "application/json", http.StatusOK))
	for _, origin := range cfg.Origins {
		originCtx, cancel := context.WithTimeout(ctx, originTimeout)
		err := checkProxy(originCtx, client, origin, cfg.PathPrefix)
		cancel()
		check("Reverse proxy "+origin, err)
	}
}

// Opening the normal store can create a DB or repair its permissions.
func checkDatabase(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("database not found, check db_path or start the gateway first")
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return fmt.Errorf("expected a regular file with mode 0600, got %s", info.Mode())
	}
	if err := unix.Access(path, unix.R_OK|unix.W_OK); err != nil {
		return err
	}
	if err := unix.Access(filepath.Dir(path), unix.W_OK|unix.X_OK); err != nil {
		return fmt.Errorf("SQLite WAL directory: %w", err)
	}
	return nil
}

func systemdRunning() bool {
	info, err := os.Stat("/run/systemd/system")
	return err == nil && info.IsDir()
}

func checkTimer(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "wlatch-backup.timer").Run(); err != nil {
		return fmt.Errorf("check systemctl status wlatch-backup.timer (%w)", err)
	}
	return nil
}

// Connect only to the configured loopback address. Keep the public Host and TLS
// server name so the proxy selects the real virtual host and certificate.
func diagnosticClient(listen string) *http.Client {
	host, _, _ := net.SplitHostPort(listen)
	return &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(host, port))
			},
		},
	}
}

func probe(ctx context.Context, client *http.Client, target, accept string, want int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", accept)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		return fmt.Errorf("GET %s (%s) returned %d, expected %d", req.URL.Path, accept, res.StatusCode, want)
	}
	return nil
}

func checkProxy(ctx context.Context, client *http.Client, origin, prefix string) error {
	for _, path := range []string{"/verify", "/healthz"} {
		if err := probe(ctx, client, origin+prefix+path, "application/json", http.StatusNotFound); err != nil {
			return err
		}
	}
	if err := probe(ctx, client, origin+prefix+"/login", "text/html", http.StatusOK); err != nil {
		return err
	}
	if err := probe(ctx, client, origin+"/", "application/json", http.StatusUnauthorized); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/html")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	location, err := res.Location()
	if res.StatusCode != http.StatusFound || err != nil || location.User != nil ||
		location.Scheme != req.URL.Scheme || location.Host != req.URL.Host ||
		location.Path != prefix+"/login" || location.Query().Get("rd") != "/" {
		return fmt.Errorf("GET / (text/html) expected a 302 redirect to %s/login on the same origin", prefix)
	}
	return nil
}
