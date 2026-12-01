// Package browser is the fleet's driver for a browser container, and the
// Network interface each network a browser can drive implements. The fleet is
// a browser's only client (R6-1): it opens a fresh tab for every operation,
// and a tab never loads a top-level page off its network's hosts (R6-11).
//
// Nothing here logs, and no error carries page text, typed text or an
// address.
package browser

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// Node is one element a Find matched: its visible text, with runs of white
// space collapsed to one space, and its attributes.
type Node struct {
	Text  string
	Attrs map[string]string
}

// Page is one tab in a browser container. Every call has its own time limit.
type Page interface {
	// Go loads url and waits for it; ErrHostRefused when url, or where its
	// redirects end, is off the tab's hosts.
	Go(ctx context.Context, url string) error
	// URL is the address of the page the tab shows.
	URL() string
	// Find returns every match, in document order; none is not an error.
	Find(ctx context.Context, css string) ([]Node, error)
	// Click clicks the first match; ErrNotFound when none.
	Click(ctx context.Context, css string) error
	// Type sends keystrokes into the first match; ErrNotFound when none.
	Type(ctx context.Context, css, text string) error
}

// Dialer opens tabs in browser containers.
type Dialer interface {
	// Open creates a fresh tab in browser-<env> that only goes to hosts.
	// closeTab closes it.
	Open(ctx context.Context, env int, hosts []string) (p Page, closeTab func(), err error)
}

// Network is one network a browser can drive, written against pages its code
// recognises.
type Network interface {
	Name() string
	Hosts() []string
	SignedIn(ctx context.Context, p Page) (bool, error)
	// Act wraps ErrNotSent when it stopped before the final step.
	Act(ctx context.Context, p Page, a fleetclient.Act) (externalID string, err error)
	Read(ctx context.Context, p Page, r fleetclient.Read) ([]fleetclient.ReadItem, error)
}

// StopError is a page that stops the account at once: Reason is "login",
// "verification", "warning" or "page_changed".
type StopError struct{ Reason string }

func (e *StopError) Error() string { return "browser: stopped: " + e.Reason }

var (
	// ErrNotSent means an action stopped before its final step.
	ErrNotSent = errors.New("browser: not sent")
	// ErrNotFound means no element matched a selector.
	ErrNotFound = errors.New("browser: no element matches")
	// ErrHostRefused means an address, or where it redirected, is off the
	// tab's hosts.
	ErrHostRefused = errors.New("browser: host refused")
)

// onHosts reports whether addr is an http or https address on one of hosts.
func onHosts(hosts []string, addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		slices.Contains(hosts, strings.ToLower(u.Hostname()))
}
