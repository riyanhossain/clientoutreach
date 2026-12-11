package verify

import (
	"context"
	"time"
)

// SetWait replaces the pause before a request to a host that was asked less
// than a second ago, so tests move the fake clock instead of sleeping.
func SetWait(s *Service, wait func(ctx context.Context, d time.Duration) error) { s.pacer.wait = wait }
