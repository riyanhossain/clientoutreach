// Package browsertest fakes the fleet's browser driver, so a network can be
// tested without a browser: a browser.Dialer and browser.Page over saved
// HTML, keyed by address. They keep the driver's host rule, record every
// Open, Go, Click, Type and tab close, and can be told to fail a call.
//
// Find, Click and Type accept this subset of CSS selectors and refuse any
// other:
//
//   - a tag: div
//   - an id: #main
//   - a class: .title
//   - an attribute: [href]
//   - an attribute's value: [data-id=7] or [aria-label="Send now"]
//   - these together, for one element: a.title[href]
//   - the descendant combinator, a space: main .post a
//
// A page shows no change after Click or Type, and Click follows no link.
package browsertest

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/html"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
)

// Call is one recorded call. Op is "Open", "Go", "Click", "Type" or "Close";
// Env is the environment, for Open and Close; Arg is the address for Go and
// the selector for Click and Type; Text is what Type typed.
type Call struct {
	Op   string
	Env  int
	Arg  string
	Text string
}

// Dialer is a browser.Dialer over saved pages.
type Dialer struct {
	pages map[string]string

	mu    sync.Mutex
	calls []Call
	fails map[string]error
}

// NewDialer returns a Dialer whose tabs load pages, saved HTML by address.
func NewDialer(pages map[string]string) *Dialer {
	return &Dialer{pages: pages, fails: map[string]error{}}
}

// Fail makes the next call of op ("Open", "Go", "Find", "Click" or "Type")
// return err.
func (d *Dialer) Fail(op string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fails[op] = err
}

// Calls returns every call recorded so far, in order.
func (d *Dialer) Calls() []Call {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

// failure returns, and forgets, the error Fail set for op.
func (d *Dialer) failure(op string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.fails[op]
	delete(d.fails, op)
	return err
}

func (d *Dialer) record(c Call) error {
	d.mu.Lock()
	d.calls = append(d.calls, c)
	d.mu.Unlock()
	return d.failure(c.Op)
}

// Open opens a fresh tab, as browser.Dialer does.
func (d *Dialer) Open(_ context.Context, env int, hosts []string) (browser.Page, func(), error) {
	if err := d.record(Call{Op: "Open", Env: env}); err != nil {
		return nil, nil, err
	}
	p := &page{d: d, hosts: hosts}
	return p, func() { _ = d.record(Call{Op: "Close", Env: env}) }, nil
}

type page struct {
	d     *Dialer
	hosts []string
	url   string
	doc   *html.Node
}

func (p *page) Go(_ context.Context, addr string) error {
	if err := p.d.record(Call{Op: "Go", Arg: addr}); err != nil {
		return err
	}
	u, err := url.Parse(addr)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !slices.Contains(p.hosts, strings.ToLower(u.Hostname())) {
		return browser.ErrHostRefused
	}
	src, ok := p.d.pages[addr]
	if !ok {
		return fmt.Errorf("browsertest: no page saved for %s", addr)
	}
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return fmt.Errorf("browsertest: parsing %s: %w", addr, err)
	}
	p.url, p.doc = addr, doc
	return nil
}

func (p *page) URL() string { return p.url }

func (p *page) Find(_ context.Context, css string) ([]browser.Node, error) {
	if err := p.d.failure("Find"); err != nil {
		return nil, err
	}
	found, err := p.find(css)
	if err != nil {
		return nil, err
	}
	var nodes []browser.Node
	for _, n := range found {
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		nodes = append(nodes, browser.Node{Text: text(n), Attrs: attrs})
	}
	return nodes, nil
}

func (p *page) Click(_ context.Context, css string) error {
	if err := p.d.record(Call{Op: "Click", Arg: css}); err != nil {
		return err
	}
	return p.first(css)
}

func (p *page) Type(_ context.Context, css, s string) error {
	if err := p.d.record(Call{Op: "Type", Arg: css, Text: s}); err != nil {
		return err
	}
	return p.first(css)
}

// first returns ErrNotFound when nothing matches css.
func (p *page) first(css string) error {
	found, err := p.find(css)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return browser.ErrNotFound
	}
	return nil
}

// find returns the elements that match css, in document order.
func (p *page) find(css string) ([]*html.Node, error) {
	sel, err := parseSelector(css)
	if err != nil || p.doc == nil {
		return nil, err
	}
	var found []*html.Node
	for n := range p.doc.Descendants() {
		if matches(sel, n) {
			found = append(found, n)
		}
	}
	return found, nil
}

// text is n's text as a browser renders it, without scripts and styles,
// with runs of white space collapsed to one space, as browser.Node's is.
func text(n *html.Node) string {
	var b strings.Builder
	writeText(&b, n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// inline elements run on with the text around them; every other element
// starts on its own line, as innerText shows it.
var inline = map[string]bool{
	"a": true, "abbr": true, "b": true, "bdi": true, "bdo": true, "cite": true, "code": true,
	"data": true, "dfn": true, "em": true, "i": true, "kbd": true, "label": true, "mark": true,
	"q": true, "s": true, "samp": true, "small": true, "span": true, "strong": true, "sub": true,
	"sup": true, "time": true, "u": true, "var": true,
}

func writeText(b *strings.Builder, n *html.Node) {
	if n.Type == html.TextNode {
		b.WriteString(n.Data)
		return
	}
	if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
		return
	}
	block := n.Type == html.ElementNode && !inline[n.Data]
	if block {
		b.WriteByte(' ')
	}
	for c := range n.ChildNodes() {
		writeText(b, c)
	}
	if block {
		b.WriteByte(' ')
	}
}
