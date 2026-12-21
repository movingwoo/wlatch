package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"go.yaml.in/yaml/v3"
	"golang.org/x/net/http/httpguts"
	"golang.org/x/net/publicsuffix"
)

type Limits struct {
	Clients        int           `yaml:"clients"`
	Begins         int           `yaml:"begins"`
	BeginWindow    time.Duration `yaml:"begin_window"`
	Failures       int           `yaml:"failures"`
	FailureWindow  time.Duration `yaml:"failure_window"`
	BlockDuration  time.Duration `yaml:"block_duration"`
	InvalidInvites int           `yaml:"invalid_invites"`
	InviteWindow   time.Duration `yaml:"invite_window"`
	Ceremonies     int           `yaml:"ceremonies"`
	CeremonyTTL    time.Duration `yaml:"ceremony_ttl"`
	BodyBytes      int           `yaml:"body_bytes"`
}

type Config struct {
	SourcePath         string        `yaml:"-"`
	Listen             string        `yaml:"listen"`
	RPID               string        `yaml:"rp_id"`
	RPName             string        `yaml:"rp_name"`
	Origins            []string      `yaml:"origins"`
	RegistrationOrigin string        `yaml:"registration_origin"`
	PathPrefix         string        `yaml:"path_prefix"`
	TrustedProxies     []string      `yaml:"trusted_proxies"`
	UserHeader         string        `yaml:"user_header"`
	SessionIdle        time.Duration `yaml:"session_idle"`
	SessionAbsolute    time.Duration `yaml:"session_absolute"`
	InviteDefaultTTL   time.Duration `yaml:"invite_default_ttl"`
	DBPath             string        `yaml:"db_path"`
	Limits             Limits        `yaml:"ratelimit"`
	LogLevel           string        `yaml:"log_level"`
	proxies            []netip.Prefix
}

func Defaults() Config {
	return Config{
		Listen: "127.0.0.1:9000", PathPrefix: "/_auth", TrustedProxies: []string{"127.0.0.1/32"},
		UserHeader: "Auth-User", SessionIdle: 12 * time.Hour, SessionAbsolute: 7 * 24 * time.Hour,
		InviteDefaultTTL: 24 * time.Hour, DBPath: "./wlatch.db", LogLevel: "info",
		Limits: Limits{Clients: 10000, Begins: 10, BeginWindow: time.Minute, Failures: 5, FailureWindow: 10 * time.Minute,
			BlockDuration: 15 * time.Minute, InvalidInvites: 5, InviteWindow: time.Hour,
			Ceremonies: 10000, CeremonyTTL: 2 * time.Minute, BodyBytes: 64 * 1024},
	}
}

// Installed configurations take precedence over files in the caller's directory.
func Discover() (string, error) {
	var installed string
	switch runtime.GOOS {
	case "linux":
		installed = "/etc/wlatch/config.yaml"
	case "darwin":
		if home, err := os.UserConfigDir(); err == nil {
			installed = filepath.Join(home, "W-Latch", "config.yaml")
		}
	}
	return firstFile(installed, "wlatch.yaml")
}

func firstFile(paths ...string) (string, error) {
	for _, path := range paths {
		if path == "" {
			continue
		}
		// A broken link or unreadable config must not select a different DB.
		if _, err := os.Lstat(path); err == nil {
			return filepath.Abs(path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", nil
}

func resolveConfigPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		dir, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Abs and Join would collapse link/.. before following the link.
		path = dir + string(filepath.Separator) + path
	}
	return filepath.EvalSymlinks(path)
}

// An explicit path must exist. An empty path selects environment-only configuration.
func Load(path string) (Config, error) {
	c := Defaults()
	if path != "" {
		resolved, err := resolveConfigPath(path)
		if err != nil {
			return c, err
		}
		c.SourcePath = resolved
		f, err := os.Open(c.SourcePath)
		if err != nil {
			return c, err
		}
		defer f.Close()
		dec := yaml.NewDecoder(f)
		dec.KnownFields(true)
		if err = dec.Decode(&c); err != nil {
			return c, err
		}
		if err = dec.Decode(new(any)); err != io.EOF {
			return c, errors.New("expected a single YAML document")
		}
	}
	if err := c.environment(); err != nil {
		return c, err
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	if !filepath.IsAbs(c.DBPath) {
		// Without a file, filepath.Dir("") is the current directory.
		abs, err := filepath.Abs(filepath.Join(filepath.Dir(c.SourcePath), c.DBPath))
		if err != nil {
			return c, err
		}
		c.DBPath = abs
	}
	return c, nil
}

func (c *Config) environment() error {
	for key, dst := range map[string]*string{
		"LISTEN": &c.Listen, "RP_ID": &c.RPID, "RP_NAME": &c.RPName, "REGISTRATION_ORIGIN": &c.RegistrationOrigin,
		"PATH_PREFIX": &c.PathPrefix, "USER_HEADER": &c.UserHeader, "DB_PATH": &c.DBPath, "LOG_LEVEL": &c.LogLevel,
	} {
		if value, ok := os.LookupEnv("WLATCH_" + key); ok {
			*dst = value
		}
	}
	for key, dst := range map[string]*[]string{"ORIGINS": &c.Origins, "TRUSTED_PROXIES": &c.TrustedProxies} {
		if value, ok := os.LookupEnv("WLATCH_" + key); ok {
			*dst = strings.Split(value, ",")
			for i, s := range *dst {
				(*dst)[i] = strings.TrimSpace(s)
			}
		}
	}
	l := &c.Limits
	for key, dst := range map[string]*time.Duration{
		"SESSION_IDLE": &c.SessionIdle, "SESSION_ABSOLUTE": &c.SessionAbsolute, "INVITE_DEFAULT_TTL": &c.InviteDefaultTTL,
		"RATELIMIT_BEGIN_WINDOW": &l.BeginWindow, "RATELIMIT_FAILURE_WINDOW": &l.FailureWindow,
		"RATELIMIT_BLOCK_DURATION": &l.BlockDuration, "RATELIMIT_INVITE_WINDOW": &l.InviteWindow,
		"RATELIMIT_CEREMONY_TTL": &l.CeremonyTTL,
	} {
		if value, ok := os.LookupEnv("WLATCH_" + key); ok {
			d, err := time.ParseDuration(value)
			if err != nil {
				return fmt.Errorf("WLATCH_%s: %w", key, err)
			}
			*dst = d
		}
	}
	for key, dst := range map[string]*int{
		"RATELIMIT_CLIENTS": &l.Clients,
		"BEGINS":            &l.Begins, "FAILURES": &l.Failures, "INVALID_INVITES": &l.InvalidInvites,
		"CEREMONIES": &l.Ceremonies, "BODY_BYTES": &l.BodyBytes,
	} {
		if value, ok := os.LookupEnv("WLATCH_RATELIMIT_" + key); ok {
			n, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("WLATCH_RATELIMIT_%s: %w", key, err)
			}
			*dst = n
		}
	}
	return nil
}

var prefix = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)+$`)

func (c *Config) Validate() error {
	addr, err := netip.ParseAddrPort(c.Listen)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		return errors.New("listen must be a numeric loopback address and port")
	}
	if strings.Contains(c.RPID, "*") {
		return errors.New("rp_id must name a domain")
	}
	if err = protocol.ValidateRPID(c.RPID); err != nil {
		return fmt.Errorf("rp_id: %w", err)
	}
	if c.RPID != "localhost" {
		if _, err = publicsuffix.EffectiveTLDPlusOne(c.RPID); err != nil {
			return fmt.Errorf("rp_id: %w", err)
		}
	}
	if c.RPID != strings.ToLower(c.RPID) || strings.TrimSpace(c.RPName) == "" {
		return errors.New("lowercase rp_id and nonempty rp_name required")
	}
	for _, origin := range c.Origins {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || origin != u.Scheme+"://"+strings.ToLower(u.Host) {
			return fmt.Errorf("expected a canonical origin: %q", origin)
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "localhost") {
			return fmt.Errorf("HTTPS required for %q", origin)
		}
		if u.Hostname() != c.RPID && !strings.HasSuffix(u.Hostname(), "."+c.RPID) {
			return fmt.Errorf("origin outside rp_id: %q", origin)
		}
		if strings.Contains(u.Hostname(), "*") {
			return fmt.Errorf("origin must name a host: %q", origin)
		}
		if err = protocol.ValidateRPID(u.Hostname()); err != nil {
			return fmt.Errorf("origin: %w", err)
		}
		if strings.HasSuffix(u.Host, ":") || (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
			return fmt.Errorf("omit the default or empty port in %q", origin)
		}
		if port := u.Port(); port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
				return fmt.Errorf("invalid origin port in %q", origin)
			}
		}
	}
	if !slices.Contains(c.Origins, c.RegistrationOrigin) || c.RegistrationOrigin == "" {
		return errors.New("registration_origin must be in origins")
	}
	if !prefix.MatchString(c.PathPrefix) || c.DBPath == "" {
		return errors.New("invalid path_prefix or db_path")
	}
	if c.UserHeader != "" {
		if !httpguts.ValidHeaderFieldName(c.UserHeader) {
			return errors.New("invalid user_header")
		}
		switch strings.ToLower(c.UserHeader) {
		case "cache-control", "content-security-policy", "referrer-policy", "x-content-type-options",
			"connection", "transfer-encoding", "content-length", "trailer", "set-cookie", "cookie", "host",
			"x-wlatch-backend-cookie", "x-wlatch-ceremony":
			return errors.New("user_header conflicts with an HTTP control or gate security header")
		}
	}
	c.proxies = nil
	for _, raw := range c.TrustedProxies {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return fmt.Errorf("trusted_proxies: %w", err)
		}
		c.proxies = append(c.proxies, p)
	}
	if len(c.proxies) == 0 {
		return errors.New("trusted_proxies must contain the Caddy peer")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.LogLevel)); err != nil {
		return fmt.Errorf("log_level: %w", err)
	}
	l := c.Limits
	if min(c.SessionIdle, c.SessionAbsolute, c.InviteDefaultTTL, l.BeginWindow, l.FailureWindow, l.BlockDuration, l.InviteWindow, l.CeremonyTTL) < time.Second ||
		min(l.Clients, l.Begins, l.Failures, l.InvalidInvites, l.Ceremonies, l.BodyBytes) < 1 {
		return errors.New("durations must be at least 1s and limits must be positive")
	}
	return nil
}

func (c *Config) Trusted(ip netip.Addr) bool {
	for _, p := range c.proxies {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
