package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadFileAndEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("rp_id: example.com\nrp_name: Gate\norigins: [https://example.com]\nregistration_origin: https://example.com\nratelimit:\n  begins: 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WLATCH_USER_HEADER", "")
	t.Setenv("WLATCH_RP_NAME", "금고")
	t.Setenv("WLATCH_SESSION_IDLE", "8h")
	t.Setenv("WLATCH_RATELIMIT_CEREMONIES", "12")
	t.Setenv("WLATCH_ORIGINS", "https://example.com, https://sub.example.com")
	c, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if c.RPName != "금고" || len(c.Origins) != 2 || c.SessionIdle != 8*time.Hour || c.UserHeader != "" || !c.Trusted(netip.MustParseAddr("127.0.0.1")) ||
		c.Limits.Ceremonies != 12 || c.Limits.Begins != 3 || c.Limits.BodyBytes != 65536 || c.InviteDefaultTTL != 24*time.Hour {
		t.Fatal("mixed configuration not applied")
	}
	if c.Trusted(netip.MustParseAddr("192.0.2.9")) {
		t.Fatal("unexpected trusted address")
	}
	if err := os.WriteFile(file, []byte("rp_nam: typo"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file); err == nil {
		t.Fatal("unknown setting accepted")
	}
}

func TestRateLimitClientsEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	data := []byte("rp_id: example.test\nrp_name: Gate\norigins: [https://example.test]\nregistration_origin: https://example.test\nratelimit:\n  clients: 20\n")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WLATCH_RATELIMIT_CLIENTS", "42")
	cfg, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Limits.Clients; got != 42 {
		t.Errorf("ratelimit.clients = %d, want 42", got)
	}
	for _, value := range []string{"0", "-1", "invalid"} {
		t.Setenv("WLATCH_RATELIMIT_CLIENTS", value)
		if _, err := Load(file); err == nil {
			t.Errorf("accepted WLATCH_RATELIMIT_CLIENTS=%q", value)
		}
	}
}

func TestOriginValidation(t *testing.T) {
	for _, origin := range []string{"https://other.test", "http://example.com", "https://example.com/", "https://example.com/a", "https://example.com?x", "https://example.com#x", "https://user@example.com", "https://*.example.com"} {
		c := Defaults()
		c.RPID = "example.com"
		c.RPName = "site"
		c.Origins = []string{origin}
		c.RegistrationOrigin = origin
		if err := c.Validate(); err == nil {
			t.Errorf("accepted %s", origin)
		}
	}
	c := Defaults()
	c.RPID = "localhost"
	c.RPName = "local"
	c.Origins = []string{"http://localhost:9000"}
	c.RegistrationOrigin = c.Origins[0]
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Listen = "0.0.0.0:9000"
	if err := c.Validate(); err == nil {
		t.Fatal("public bind accepted")
	}
}

func TestDiscoveryAndDatabaseBase(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	installed := filepath.Join(dir, "config.yaml")
	local, err := filepath.Abs("wlatch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := firstFile(installed, "wlatch.yaml")
		if err != nil || got != want {
			t.Fatalf("config path = %q, %v; want %q", got, err, want)
		}
	}
	check("")
	data := []byte("rp_id: example.test\nrp_name: W-Latch\norigins: [https://example.test]\nregistration_origin: https://example.test\ndb_path: state.db\n")
	if err := os.WriteFile(local, data, 0600); err != nil {
		t.Fatal(err)
	}
	check(local)
	if err := os.WriteFile(installed, data, 0600); err != nil {
		t.Fatal(err)
	}
	check(installed)
	t.Setenv("WLATCH_DB_PATH", "")
	if err := os.Unsetenv("WLATCH_DB_PATH"); err != nil {
		t.Fatal(err)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(installed)
	if err != nil || c.DBPath != filepath.Join(realDir, "state.db") {
		t.Fatalf("config-relative DB = %q, %v", c.DBPath, err)
	}
	if err := os.Remove(installed); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("removed.yaml", installed); err != nil {
		t.Fatal(err)
	}
	check(installed)
	if _, err := Load(installed); !os.IsNotExist(err) {
		t.Fatalf("broken configuration link: %v", err)
	}
}

func TestEnvironmentOnlyDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WLATCH_RP_ID", "example.test")
	t.Setenv("WLATCH_RP_NAME", "Example")
	t.Setenv("WLATCH_ORIGINS", "https://example.test")
	t.Setenv("WLATCH_REGISTRATION_ORIGIN", "https://example.test")
	t.Setenv("WLATCH_DB_PATH", "env.db")
	want, err := filepath.Abs("env.db")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load("")
	if err != nil || cfg.DBPath != want {
		t.Fatalf("environment DB = %q, %v", cfg.DBPath, err)
	}
}
