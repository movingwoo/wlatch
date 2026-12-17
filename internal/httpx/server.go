// Package httpx adapts the gate, ceremonies and local administration state to HTTP.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"wlatch/internal/audit"
	"wlatch/internal/config"
	"wlatch/internal/gate"
	"wlatch/internal/passkey"
	"wlatch/internal/ratelimit"
	"wlatch/internal/store"
	"wlatch/web"
)

type Server struct {
	cfg     config.Config
	db      *store.DB
	gate    gate.Gate
	keys    *passkey.Service
	limits  *ratelimit.Limiter
	Handler http.Handler
}

func New(c config.Config, db *store.DB) (*Server, error) {
	keys, err := passkey.New(db, c)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: c, db: db, gate: gate.Gate{DB: db, Prefix: c.PathPrefix, Idle: c.SessionIdle}, keys: keys, limits: ratelimit.New(c.Limits)}
	mux := http.NewServeMux()
	p := c.PathPrefix
	mux.HandleFunc("GET "+p+"/login", s.page)
	mux.HandleFunc("GET "+p+"/register", s.page)
	mux.HandleFunc("GET "+p+"/static/{asset}", s.static)
	mux.HandleFunc("GET "+p+"/verify", s.internal(s.verify))
	mux.HandleFunc("GET "+p+"/healthz", s.internal(s.health))
	mux.HandleFunc("POST "+p+"/login/begin", s.begin)
	mux.HandleFunc("POST "+p+"/register/begin", s.begin)
	mux.HandleFunc("POST "+p+"/login/finish", s.finish)
	mux.HandleFunc("POST "+p+"/register/finish", s.finish)
	mux.HandleFunc("POST "+p+"/logout", s.logout)
	s.Handler = s.middleware(mux)
	return s, nil
}

func (s *Server) HTTPServer() *http.Server {
	return &http.Server{Addr: s.cfg.Listen, Handler: s.Handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
}

func (s *Server) Maintain(ctx context.Context) {
	memory := time.NewTicker(time.Minute)
	disk := time.NewTicker(time.Hour)
	defer memory.Stop()
	defer disk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-memory.C:
			s.keys.Sweep()
			s.limits.Sweep()
		case now := <-disk.C:
			if err := store.Cleanup(ctx, s.db, now, s.cfg.SessionIdle); err != nil && !errors.Is(err, context.Canceled) {
				audit.Log(ctx).Error("cleanup.failure")
			}
		}
	}
}

func unavailable(w http.ResponseWriter, r *http.Request, err error) {
	audit.Log(r.Context()).Error("gate.error", "operation", r.Pattern, "error_type", fmt.Sprintf("%T", err))
	http.Error(w, http.StatusText(503), 503)
}

func (s *Server) internal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Trusted(peer(r)) {
			http.NotFound(w, r)
			return
		}
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			http.Error(w, http.StatusText(405), 405)
			return
		}
		next(w, r)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.CheckFile(); err != nil {
		unavailable(w, r, err)
		return
	}
	var ok bool
	if err := s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM users)").Scan(&ok); err != nil {
		unavailable(w, r, err)
		return
	}
	w.WriteHeader(200)
}

func (s *Server) verify(w http.ResponseWriter, r *http.Request) {
	scheme := single(r, "X-Forwarded-Proto")
	host := authority(scheme, single(r, "X-Forwarded-Host"))
	// A host removed from the configured origins must lose access immediately.
	if !slices.Contains(s.cfg.Origins, scheme+"://"+host) {
		host = ""
	}
	decision, err := s.gate.Check(r.Context(), gate.CheckRequest{Method: single(r, "X-Forwarded-Method"), URI: single(r, "X-Forwarded-Uri"), Host: host,
		SessionID: cookieValue(r, sessionCookie), WantsHTML: strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Accept"), ",")), "text/html")})
	if err != nil {
		unavailable(w, r, err)
		return
	}
	proxy := r.URL.Query().Get("proxy")
	switch {
	case decision.Allowed:
		if proxy == "nginx" || proxy == "caddy" {
			appCookies, err := s.backendCookie(r)
			if err != nil {
				unavailable(w, r, err)
				return
			}
			w.Header().Set("X-WLatch-Backend-Cookie", appCookies)
		}
		if s.cfg.UserHeader != "" {
			w.Header().Set(s.cfg.UserHeader, decision.User)
		}
		w.WriteHeader(200)
	case decision.LoginURL != "":
		w.Header().Set("Location", decision.LoginURL)
		// Nginx auth_request accepts 401/403 for a denial and discards the response body.
		if proxy == "nginx" {
			w.WriteHeader(401)
		} else {
			w.WriteHeader(302)
		}
	default:
		http.Error(w, http.StatusText(401), 401)
	}
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	page := web.Page{
		Prefix: s.cfg.PathPrefix, RPName: s.cfg.RPName,
		Host: authority(s.scheme(r), r.Host), Register: r.URL.Path == s.cfg.PathPrefix+"/register",
	}
	if err := web.Render(w, page); err != nil {
		panic("page rendering failed")
	}
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("asset")
	mime := map[string]string{"gate.js": "text/javascript; charset=utf-8", "gate.css": "text/css; charset=utf-8"}[name]
	if mime == "" {
		http.NotFound(w, r)
		return
	}
	data, err := web.Static(name)
	if err != nil {
		unavailable(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(data)
}
