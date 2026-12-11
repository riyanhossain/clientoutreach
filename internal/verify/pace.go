package verify

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// errLinkedIn refuses every LinkedIn address, redirects included (R9-7).
var errLinkedIn = errors.New("verification never requests a LinkedIn address")

// pacer is the transport every request of a verification goes through. It
// refuses LinkedIn and sends a host at most one request a second, counting
// robots.txt and redirects.
type pacer struct {
	base  http.RoundTripper
	clock clock.Clock
	// wait pauses for d, returning ctx's error once ctx has ended.
	wait func(ctx context.Context, d time.Duration) error
	mu   sync.Mutex
	next map[string]time.Time // a host's earliest next request
}

func newPacer(base http.RoundTripper, c clock.Clock) *pacer {
	if base == nil {
		base = http.DefaultTransport
	}
	return &pacer{base: base, clock: c, wait: sleep, next: map[string]time.Time{}}
}

func (p *pacer) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.ToLower(req.URL.Hostname())
	if name, _ := networkOf(host); name == "linkedin" {
		return nil, errLinkedIn
	}
	if err := p.wait(req.Context(), p.turn(host)); err != nil {
		return nil, err
	}
	return p.base.RoundTrip(req)
}

// turn books host's next request and returns how long to wait for it.
func (p *pacer) turn(host string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock.Now()
	for h, at := range p.next {
		if !at.After(now) {
			delete(p.next, h)
		}
	}
	at := now
	if next, ok := p.next[host]; ok {
		at = next
	}
	p.next[host] = at.Add(time.Second)
	return at.Sub(now)
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
