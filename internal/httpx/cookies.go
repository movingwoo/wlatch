package httpx

import (
	"encoding/base64"
	"net/http"
	"strings"

	"wlatch/internal/session"
	"wlatch/internal/store"
)

const (
	sessionCookie  = "__Host-wlatch-session"
	ceremonyPrefix = "__Host-wlatch-ceremony-"
	ceremonyHeader = "X-WLatch-Ceremony"
)

// Each tab gets a public selector and a separate HttpOnly proof, including
// when two first-time visits begin before either response sets its cookie.
func ceremonyRef(id string) string {
	return base64.RawURLEncoding.EncodeToString(store.Hash(id))
}

func cookieValue(r *http.Request, name string) string {
	values := r.CookiesNamed(name)
	if len(values) != 1 {
		return ""
	}
	return values[0].Value
}

func cookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}

func isCeremonyCookie(name string) bool {
	ref, ok := strings.CutPrefix(name, ceremonyPrefix)
	if !ok || len(ref) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(ref)
	return err == nil
}

func (s *Server) backendCookie(r *http.Request) (string, error) {
	var lines []string
	for _, line := range r.Header.Values("Cookie") {
		var parts []string
		for part := range strings.SplitSeq(line, ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			name = strings.TrimSpace(name)
			if name == sessionCookie || isCeremonyCookie(name) {
				continue
			}
			if name == "__Host-session" {
				known, err := session.KnownLegacyToken(r.Context(), s.db, strings.Trim(value, `"`))
				if err != nil {
					return "", err
				}
				if known {
					continue
				}
			}
			parts = append(parts, part)
		}
		if kept := strings.TrimSpace(strings.Join(parts, ";")); kept != "" {
			lines = append(lines, kept)
		}
	}
	return strings.Join(lines, "; "), nil
}
