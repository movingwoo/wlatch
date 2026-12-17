package httpx

import (
	"bytes"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"wlatch/internal/audit"
)

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func peer(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip, _ := netip.ParseAddr(host)
	return ip.Unmap()
}

func (s *Server) clientIP(r *http.Request) string {
	ip := peer(r)
	if s.cfg.Trusted(ip) {
		chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(chain) - 1; i >= 0; i-- {
			next, err := netip.ParseAddr(strings.TrimSpace(chain[i]))
			if err != nil {
				break
			}
			ip = next.Unmap()
			if !s.cfg.Trusted(ip) {
				break
			}
		}
	}
	return ip.String()
}

func single(r *http.Request, name string) string {
	values := r.Header.Values(name)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func (s *Server) scheme(r *http.Request) string {
	if s.cfg.Trusted(peer(r)) && len(r.Header.Values("X-Forwarded-Proto")) > 0 {
		return single(r, "X-Forwarded-Proto")
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

func authority(scheme, host string) string {
	host = strings.ToLower(host)
	name, port, err := net.SplitHostPort(host)
	if err == nil && ((scheme == "https" && port == "443") || (scheme == "http" && port == "80")) {
		return name
	}
	return host
}

func (s *Server) validOrigin(r *http.Request) bool {
	origin := single(r, "Origin")
	scheme := s.scheme(r)
	return (scheme == "https" || scheme == "http") && origin == scheme+"://"+authority(scheme, r.Host) && slices.Contains(s.cfg.Origins, origin)
}

func secureHeaders(h http.Header) {
	h.Set("Content-Security-Policy", csp)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
}

// Auth responses are small. Commit only after the handler returns, so recovery
// can discard even a partially written success, its identity header and cookies.
type response struct {
	buffer bytes.Buffer
	header http.Header
	status int
}

func (b *response) Header() http.Header { return b.header }
func (b *response) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}
func (b *response) Write(data []byte) (int, error) {
	b.WriteHeader(http.StatusOK)
	return b.buffer.Write(data)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secureHeaders(w.Header())
		ctx := audit.WithClient(r.Context(), s.clientIP(r), r.UserAgent())
		defer func() {
			if recover() != nil {
				audit.Log(ctx).Error("gate.panic")
				http.Error(w, http.StatusText(503), 503)
			}
		}()
		if r.Method == http.MethodPost && !s.validOrigin(r) {
			http.Error(w, http.StatusText(403), 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, int64(s.cfg.Limits.BodyBytes))
		if r.Method != http.MethodPost && r.ContentLength != 0 {
			if _, ok := body(w, r); !ok {
				return
			}
		}
		b := &response{header: make(http.Header)}
		next.ServeHTTP(b, r.WithContext(ctx))
		if b.status == 0 {
			http.Error(w, http.StatusText(503), 503)
			return
		}
		for k, v := range b.header {
			w.Header()[k] = v
		}
		w.WriteHeader(b.status)
		if r.Method != "HEAD" {
			_, _ = w.Write(b.buffer.Bytes())
		}
	})
}
