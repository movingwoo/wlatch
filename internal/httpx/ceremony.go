package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"time"

	"wlatch/internal/audit"
	"wlatch/internal/gate"
	"wlatch/internal/invite"
	"wlatch/internal/passkey"
	"wlatch/internal/session"
	"wlatch/internal/store"
)

func seconds(d time.Duration) int { return max(1, int(math.Ceil(d.Seconds()))) }

func body(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	data, err := io.ReadAll(r.Body)
	if err == nil {
		return data, true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, http.StatusText(413), 413)
	} else {
		http.Error(w, http.StatusText(400), 400)
	}
	return nil, false
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		panic("JSON encoding failed")
	}
}

func (s *Server) limited(w http.ResponseWriter, r *http.Request, login bool, reason string) {
	event := "register.blocked"
	if login {
		event = "login.blocked"
	}
	audit.Log(r.Context()).Warn(event, "reason", reason)
	http.Error(w, http.StatusText(429), 429)
}

func (s *Server) begin(w http.ResponseWriter, r *http.Request) {
	login := r.URL.Path == s.cfg.PathPrefix+"/login/begin"
	ip := s.clientIP(r)
	if !s.limits.Begin(ip, login) {
		s.limited(w, r, login, "rate_limit")
		return
	}
	var err error
	if !login {
		defer func() {
			var invalid invite.Invalid
			s.limits.EndInvite(ip, errors.As(err, &invalid))
		}()
	}
	raw, ok := body(w, r)
	if !ok {
		return
	}
	var input struct{ RD, Token string }
	if len(bytes.TrimSpace(raw)) != 0 {
		if err := json.Unmarshal(raw, &input); err != nil {
			http.Error(w, http.StatusText(400), 400)
			return
		}
	}
	origin := single(r, "Origin")
	var options any
	var id string
	if login {
		options, id, err = s.keys.BeginLogin(origin, gate.ReturnPath(input.RD))
	} else {
		options, id, err = s.keys.BeginRegistration(r.Context(), origin, input.Token)
	}
	if err != nil {
		if errors.Is(err, passkey.ErrFull) {
			s.limited(w, r, login, "ceremony_capacity")
			return
		}
		if !login && s.registrationError(w, r, err) {
			return
		}
		unavailable(w, r, err)
		return
	}
	ref := ceremonyRef(id)
	cookie(w, ceremonyPrefix+ref, id, seconds(s.cfg.Limits.CeremonyTTL))
	w.Header().Set(ceremonyHeader, ref)
	writeJSON(w, options)
}

func (s *Server) registrationError(w http.ResponseWriter, r *http.Request, err error) bool {
	var invalid invite.Invalid
	switch {
	case errors.As(err, &invalid):
		audit.Log(r.Context()).Warn("invite.invalid", "reason", invalid.Error())
	case errors.Is(err, store.ErrDisabled):
		audit.Log(r.Context()).Warn("invite.invalid", "reason", "disabled")
	case errors.Is(err, passkey.ErrCeremony), errors.Is(err, passkey.ErrResponse), errors.Is(err, store.ErrDuplicate):
		audit.Log(r.Context()).Warn("register.failure", "reason", err.Error())
	default:
		return false
	}
	http.Error(w, http.StatusText(403), 403)
	return true
}

func (s *Server) loginError(w http.ResponseWriter, r *http.Request, ip string, err error) {
	log := audit.Log(r.Context())
	switch {
	case errors.Is(err, store.ErrDisabled), errors.Is(err, session.ErrChanged):
		log.Warn("login.blocked", "reason", err.Error())
	case errors.Is(err, passkey.ErrCeremony), errors.Is(err, passkey.ErrResponse), errors.Is(err, session.ErrCounter):
		log.Warn("login.failure", "reason", err.Error())
	default:
		unavailable(w, r, err)
		return
	}
	if s.limits.FailLogin(ip) {
		s.limited(w, r, true, "failure_window")
		return
	}
	http.Error(w, http.StatusText(401), 401)
}

func (s *Server) finish(w http.ResponseWriter, r *http.Request) {
	register := r.URL.Path == s.cfg.PathPrefix+"/register/finish"
	ip := s.clientIP(r)
	ref := single(r, ceremonyHeader)
	id := cookieValue(r, ceremonyPrefix+ref)
	if id != "" && ceremonyRef(id) == ref {
		cookie(w, ceremonyPrefix+ref, "", -1)
	} else {
		id = ""
	}
	c, err := s.keys.Take(id, single(r, "Origin"), register)
	if !register && s.limits.LoginBlocked(ip) {
		s.limited(w, r, true, "failure_block")
		return
	}
	data, ok := body(w, r)
	if !ok {
		return
	}
	if err == nil {
		if register {
			err = s.keys.FinishRegistration(r.Context(), c, data)
		} else {
			var token string
			var expires time.Time
			token, expires, err = s.keys.FinishLogin(r.Context(), c, data, authority(s.scheme(r), r.Host), ip, r.UserAgent(), s.cfg.SessionAbsolute)
			if err == nil {
				cookie(w, sessionCookie, token, seconds(time.Until(expires)))
			}
		}
	}
	if err != nil {
		if !register {
			s.loginError(w, r, ip, err)
			return
		}
		if !s.registrationError(w, r, err) {
			unavailable(w, r, err)
		}
		return
	}
	rd := c.ReturnPath
	if register {
		rd = s.cfg.PathPrefix + "/login"
	}
	writeJSON(w, map[string]string{"redirect": rd})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if _, ok := body(w, r); !ok {
		return
	}
	if err := session.Logout(r.Context(), s.db, cookieValue(r, sessionCookie), authority(s.scheme(r), r.Host)); err != nil {
		unavailable(w, r, err)
		return
	}
	cookie(w, sessionCookie, "", -1)
	w.WriteHeader(204)
}
