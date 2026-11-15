package sitecheck

import (
	"context"
	"net"
	"net/http"
	"net/netip"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// NewSafeClientWith is NewSafeClient with DNS and the network replaced, so
// tests can point a name at any address without a real lookup or connection.
func NewSafeClientWith(
	lookup func(ctx context.Context, host string) ([]netip.Addr, error),
	dial func(ctx context.Context, network, address string) (net.Conn, error),
) *http.Client {
	return newSafeClient(lookup, dial)
}

// SetClock makes ck take the time from c.
func SetClock(ck *Checker, c clock.Clock) { ck.clock = c }
