// Package linkedin is LinkedIn's pages, a browser.Network: the sign-in
// check, finding posts, reading the inbox, and commenting, connecting and
// messaging through the owner's signed-in browser (PRD-v2 §11.2).
//
// The flows are written against synthetic pages modelled on LinkedIn's
// public markup, with every address and selector in selectors.go. A page
// they don't recognise stops the account as page_changed rather than
// guessing, and nothing retries, solves or works around a stop (R6-4). They
// load pages only by address and click only buttons, never a link, so no
// step opens a tab the driver doesn't watch. Nothing here logs, and no
// error carries page text, typed text or an address.
package linkedin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
)

// LinkedIn draws much of a page, and every dialog, by script after the page
// loads, so a part a step expects gets tries*pause, about ten seconds, to
// show before the page counts as changed.
const (
	tries = 40
	pause = 250 * time.Millisecond
)

// Network is LinkedIn, driven through a browser tab.
type Network struct {
	// wait pauses between tries, returning ctx's error once ctx has ended.
	wait func(ctx context.Context, d time.Duration) error
}

// New returns LinkedIn's network.
func New() *Network { return &Network{wait: sleep} }

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Name is the network's name.
func (*Network) Name() string { return "linkedin" }

// Hosts is the only host a LinkedIn tab loads pages from (R6-11).
func (*Network) Hosts() []string { return []string{host} }

// SignedIn loads the feed and reports whether it shows a signed-in account.
// A sign-in page or wall is false; any other stop is its error.
func (n *Network) SignedIn(ctx context.Context, p browser.Page) (bool, error) {
	if err := p.Go(ctx, feedURL); err != nil {
		return false, err
	}
	_, err := n.need(ctx, p, signedIn)
	var stop *browser.StopError
	if errors.As(err, &stop) && stop.Reason == "login" {
		return false, nil
	}
	return err == nil, err
}

// poll runs try until it reports done, waiting between tries. After the last
// try the page has changed. An ended ctx is its own error, never a stop.
func (n *Network) poll(ctx context.Context, try func() (bool, error)) error {
	for i := 1; ; i++ {
		if done, err := try(); err != nil || done {
			return err
		}
		if i == tries {
			return changed()
		}
		if err := n.wait(ctx, pause); err != nil {
			return err
		}
	}
}

// need waits for css to match and returns its matches. A stop the page shows
// ends the wait at once.
func (n *Network) need(ctx context.Context, p browser.Page, css string) ([]browser.Node, error) {
	var nodes []browser.Node
	err := n.poll(ctx, func() (bool, error) {
		if err := stopped(ctx, p); err != nil {
			return false, err
		}
		found, err := p.Find(ctx, css)
		nodes = found
		return len(found) > 0, err
	})
	return nodes, err
}

// stopped returns the stop the page shows (R6-4), found by its address and
// then by its content. A page off LinkedIn's host, or none, has changed.
func stopped(ctx context.Context, p browser.Page) error {
	u, err := url.Parse(p.URL())
	if err != nil || !strings.EqualFold(u.Host, host) {
		return changed()
	}
	for _, s := range stops {
		for _, path := range s.paths {
			if strings.HasPrefix(u.Path, path) {
				return &browser.StopError{Reason: s.reason}
			}
		}
	}
	for _, s := range stops {
		for _, css := range s.marks {
			found, err := p.Find(ctx, css)
			if err != nil {
				return err
			}
			if len(found) > 0 {
				return &browser.StopError{Reason: s.reason}
			}
		}
	}
	return nil
}

func changed() error { return &browser.StopError{Reason: "page_changed"} }

func isChanged(err error) bool {
	var stop *browser.StopError
	return errors.As(err, &stop) && stop.Reason == "page_changed"
}

// handleOf is the handle of the profile at href, in/<id> in lower case. It
// is false for anything else, such as a company's page.
func handleOf(href string) (string, bool) {
	u, err := url.Parse(href)
	if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, host)) {
		return "", false
	}
	id, ok := strings.CutPrefix(u.Path, "/in/")
	h := "in/" + strings.ToLower(strings.TrimSuffix(id, "/"))
	return h, ok && handlePattern.MatchString(h)
}

// profileURL is the address of the profile whose handle is h.
func profileURL(h string) string {
	return (&url.URL{Scheme: "https", Host: host, Path: "/" + h + "/"}).String()
}

// postURL is the address of the post urn.
func postURL(urn string) string { return "https://" + host + "/feed/update/" + urn + "/" }

// postOf is the urn of the post at addr, an https address on LinkedIn's
// host.
func postOf(addr string) (string, bool) {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, host) {
		return "", false
	}
	m := postPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// abs resolves href, from a LinkedIn page, to an address; "" when it can't.
func abs(href string) string {
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return (&url.URL{Scheme: "https", Host: host, Path: "/"}).ResolveReference(ref).String()
}
