package searxng

import (
	"context"
	"time"
)

// SetWait replaces the pause before a search that follows another by less
// than two seconds, so tests move the fake clock instead of sleeping.
func SetWait(c *Client, wait func(ctx context.Context, d time.Duration) error) { c.wait = wait }

// SetTimeout replaces the 10-second limit on one search, so a test of a
// timeout does not wait 10 seconds.
func SetTimeout(c *Client, d time.Duration) { c.timeout = d }
