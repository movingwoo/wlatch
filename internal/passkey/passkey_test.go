package passkey

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"wlatch/internal/config"
)

func TestCapacityExpiryAndRestart(t *testing.T) {
	c := config.Defaults()
	c.RPID = "example.com"
	c.RPName = "W-Latch"
	c.Origins = []string{"https://example.com"}
	c.Limits.Ceremonies = 1
	s, err := New(nil, c)
	if err != nil {
		t.Fatal(err)
	}
	begin := func() (string, error) { _, id, err := s.BeginLogin(c.Origins[0], "/resource"); return id, err }
	id, err := begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = begin(); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	// At capacity, reclaim an expired slot immediately, even between sweeps.
	s.pending[id].data.Expires = time.Now().Add(-time.Nanosecond)
	next, err := begin()
	if err != nil || next == id {
		t.Fatal(err)
	}
	if _, err = s.Take(id, c.Origins[0], false); !errors.Is(err, ErrCeremony) {
		t.Fatal(err)
	}
	restarted, err := New(nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restarted.Take(next, c.Origins[0], false); !errors.Is(err, ErrCeremony) {
		t.Fatal(err)
	}
	if _, err = s.Take(next, c.Origins[0], true); !errors.Is(err, ErrCeremony) {
		t.Fatal("login accepted as registration")
	}
	id, err = begin()
	if err != nil {
		t.Fatal(err)
	}
	s.pending[id].data.Expires = time.Now().Add(-time.Second)
	if _, err = s.Take(id, c.Origins[0], false); !errors.Is(err, ErrCeremony) {
		t.Fatal("expired ceremony accepted")
	}
}

func TestExpiryQueueKeepsActiveCeremonies(t *testing.T) {
	s := &Service{capacity: 4, pending: make(map[string]*pendingCeremony)}
	now := time.Now()
	var ids []string
	for _, ttl := range []time.Duration{time.Hour, 10 * time.Minute, 30 * time.Minute, time.Minute} {
		id, err := s.keep(Ceremony{data: &webauthn.SessionData{Expires: now.Add(ttl)}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	// Finishing a ceremony can remove an entry from the middle of the heap.
	if _, err := s.Take(ids[1], "", false); err != nil {
		t.Fatal(err)
	}
	s.sweep(now.Add(30 * time.Minute))
	if len(s.pending) != 1 || len(s.expiry) != 1 || s.expiry[0].id != ids[0] {
		t.Fatal("sweep lost an active ceremony or retained an expired one")
	}
	if _, err := s.Take(ids[0], "", false); err != nil || len(s.expiry) != 0 || len(s.pending) != 0 {
		t.Fatal("active ceremony missing or finished entry retained")
	}
}

func BenchmarkFullCeremonyQueue(b *testing.B) {
	for _, capacity := range []int{1, 1000, 10000} {
		b.Run(strconv.Itoa(capacity), func(b *testing.B) {
			s := &Service{capacity: capacity, pending: make(map[string]*pendingCeremony, capacity)}
			c := Ceremony{data: &webauthn.SessionData{Expires: time.Now().Add(time.Hour)}}
			for range capacity {
				if _, err := s.keep(c); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if _, err := s.keep(c); err != ErrFull {
					b.Fatal(err)
				}
			}
		})
	}
}
