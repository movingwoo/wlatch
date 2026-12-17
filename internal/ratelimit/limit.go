// Package ratelimit keeps sliding windows local to the single gate process.
package ratelimit

import (
	"sync"
	"time"

	"wlatch/internal/config"
)

type client struct {
	begins, failures, invalid []time.Time
	blockedUntil              time.Time
	checkingInvites           int
}

type Limiter struct {
	mu      sync.Mutex
	clients map[string]*client
	config  config.Limits
	now     func() time.Time
}

func New(l config.Limits) *Limiter {
	return &Limiter{clients: make(map[string]*client), config: l, now: time.Now}
}

func trim(events []time.Time, cutoff time.Time) []time.Time {
	for i, t := range events {
		if t.After(cutoff) {
			return events[i:]
		}
	}
	return nil
}

func (l *Limiter) state(ip string, now time.Time) *client {
	c := l.clients[ip]
	if c == nil {
		if len(l.clients) >= l.config.Clients {
			return nil
		}
		c = &client{}
		l.clients[ip] = c
	}
	c.begins = trim(c.begins, now.Add(-l.config.BeginWindow))
	c.failures = trim(c.failures, now.Add(-l.config.FailureWindow))
	c.invalid = trim(c.invalid, now.Add(-l.config.InviteWindow))
	return c
}

// Begin reserves one request in the shared begin window. Registration also
// reserves a pending token lookup until EndInvite knows its outcome.
func (l *Limiter) Begin(ip string, login bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	c := l.state(ip, now)
	if c == nil || len(c.begins) >= l.config.Begins || (login && now.Before(c.blockedUntil)) {
		return false
	}
	if !login {
		if len(c.invalid)+c.checkingInvites >= l.config.InvalidInvites {
			return false
		}
		c.checkingInvites++
	}
	c.begins = append(c.begins, now)
	return true
}

func (l *Limiter) LoginBlocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.clients[ip]
	return c != nil && l.now().Before(c.blockedUntil)
}

func (l *Limiter) FailLogin(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	c := l.state(ip, now)
	if c == nil || now.Before(c.blockedUntil) {
		return true
	}
	c.failures = append(c.failures, now)
	if len(c.failures) < l.config.Failures {
		return false
	}
	c.blockedUntil = now.Add(l.config.BlockDuration)
	c.failures = nil
	return true
}

// EndInvite releases the reservation made by Begin, charging only invalid tokens.
func (l *Limiter) EndInvite(ip string, invalid bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	c := l.clients[ip]
	if c == nil || c.checkingInvites == 0 {
		return
	}
	c.checkingInvites--
	if invalid {
		c.invalid = append(c.invalid, now)
	}
}

func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for ip := range l.clients {
		c := l.state(ip, now)
		if c.checkingInvites == 0 && len(c.begins)+len(c.failures)+len(c.invalid) == 0 && !now.Before(c.blockedUntil) {
			delete(l.clients, ip)
		}
	}
}
