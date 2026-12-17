package ratelimit

import (
	"testing"
	"time"

	"wlatch/internal/config"
)

func TestSlidingWindows(t *testing.T) {
	now := time.Now()
	l := New(config.Defaults().Limits)
	l.now = func() time.Time { return now }
	for range l.config.Begins {
		if !l.Begin("browser", true) {
			t.Fatal("early begin limit")
		}
	}
	if l.Begin("browser", true) || !l.Begin("another", true) {
		t.Fatal("begin quota not per IP")
	}
	now = now.Add(time.Minute)
	if !l.Begin("browser", true) {
		t.Fatal("begin did not expire")
	}

	for range 4 {
		if l.FailLogin("browser") {
			t.Fatal("early login block")
		}
	}
	now = now.Add(10 * time.Minute)
	for range 4 {
		if l.FailLogin("browser") {
			t.Fatal("old failures retained")
		}
	}
	if !l.FailLogin("browser") || !l.LoginBlocked("browser") || l.Begin("browser", true) {
		t.Fatal("fifth failure must block")
	}
	if l.LoginBlocked("another") {
		t.Fatal("unrelated IP blocked")
	}
	now = now.Add(15 * time.Minute)
	if !l.Begin("browser", true) {
		t.Fatal("block did not expire")
	}

	// Outstanding lookups also consume capacity until their validity is known.
	for range 5 {
		if !l.Begin("invites", false) {
			t.Fatal("early invite limit")
		}
	}
	if l.Begin("invites", false) {
		t.Fatal("concurrent invite attempts exceeded limit")
	}
	l.EndInvite("invites", false)
	if !l.Begin("invites", false) {
		t.Fatal("valid invite charged")
	}
	for range 5 {
		l.EndInvite("invites", true)
	}
	now = now.Add(59 * time.Minute)
	if l.Begin("invites", false) {
		t.Fatal("hourly invite limit not enforced")
	}
	now = now.Add(time.Minute)
	l.Sweep()
	if len(l.clients) != 0 {
		t.Fatal("expired IPs retained")
	}
}

func TestClientCapacityPreservesBlocksAndReservations(t *testing.T) {
	cfg := config.Defaults().Limits
	cfg.Clients, cfg.Failures = 2, 1
	now := time.Now()
	l := New(cfg)
	l.now = func() time.Time { return now }
	if !l.FailLogin("blocked") || !l.Begin("registering", false) {
		t.Fatal("setup")
	}
	now = now.Add(cfg.BeginWindow)
	l.Sweep()
	if l.Begin("new", true) || !l.FailLogin("new") || len(l.clients) != 2 || !l.LoginBlocked("blocked") {
		t.Fatal("active state displaced")
	}
	l.EndInvite("registering", false)
	l.Sweep()
	if !l.Begin("new", true) || !l.LoginBlocked("blocked") {
		t.Fatal("free slot not reusable")
	}
}
