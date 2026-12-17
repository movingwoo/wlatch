// Package gate makes Caddy authorization decisions independently of HTTP.
package gate

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"wlatch/internal/session"
	"wlatch/internal/store"
)

type Gate struct {
	DB     *store.DB
	Prefix string
	Idle   time.Duration
}

type CheckRequest struct {
	Method, URI, Host string
	SessionID         string
	WantsHTML         bool
}

type Decision struct {
	Allowed  bool
	User     string
	LoginURL string
}

func ReturnPath(rd string) string {
	if !strings.HasPrefix(rd, "/") || strings.HasPrefix(rd, "//") || strings.HasPrefix(rd, `/\`) || strings.IndexFunc(rd, unicode.IsControl) >= 0 {
		return "/"
	}
	return rd
}

func (g *Gate) Check(ctx context.Context, req CheckRequest) (Decision, error) {
	user, err := session.Verify(ctx, g.DB, req.SessionID, req.Host, g.Idle)
	if err != nil {
		return Decision{}, err
	}
	if user != 0 {
		return Decision{Allowed: true, User: strconv.FormatInt(user, 10)}, nil
	}
	if req.Method == "GET" && req.WantsHTML {
		return Decision{LoginURL: g.Prefix + "/login?rd=" + url.QueryEscape(ReturnPath(req.URI))}, nil
	}
	return Decision{}, nil
}
