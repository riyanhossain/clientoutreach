package publish

import (
	"context"
	"net/netip"
	"time"
)

// SetLookup replaces the DNS resolver used by the public-address dialer in tests.
func SetLookup(s *Service, fn func(ctx context.Context, host string) ([]netip.Addr, error)) {
	s.lookup = fn
}

// SetRegisterTimeout shortens the Mastodon registration timeout in tests.
func SetRegisterTimeout(s *Service, d time.Duration) {
	s.registerTimeout = d
}
