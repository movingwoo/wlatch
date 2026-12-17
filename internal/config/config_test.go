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
