package linkedin

import (
	"context"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
)

// item is one entry of a list on the page, found again by its id, so each
// part is read from that entry alone, never from a neighbour or from a post
// it quotes.
type item struct {
	p   browser.Page
	id  string
	sel string
}

// itemOf is the entry node of the list css, whose id is in the attribute
// attr.
func itemOf(p browser.Page, css, attr string, node browser.Node) (item, error) {
	id := node.Attrs[attr]
	if id == "" || strings.ContainsAny(id, `"\`) { // a quote or backslash would end the selector early
		return item{}, changed()
	}
	return item{p: p, id: id, sel: css + "[" + attr + `="` + id + `"]`}, nil
}

// part is the entry's first match of css; false when there is none.
func (it item) part(ctx context.Context, css string) (browser.Node, bool, error) {
	nodes, err := it.p.Find(ctx, it.sel+" "+css)
	if err != nil || len(nodes) == 0 {
		return browser.Node{}, false, err
	}
	return nodes[0], true, nil
}

// must is part, where none means the page has changed.
func (it item) must(ctx context.Context, css string) (browser.Node, error) {
	node, ok, err := it.part(ctx, css)
	if err == nil && !ok {
		err = changed()
	}
	return node, err
}

// at is when the entry was written.
func (it item) at(ctx context.Context) (time.Time, error) {
	node, err := it.must(ctx, itemTime)
	if err != nil {
		return time.Time{}, err
	}
	return timeOf(node)
}

func timeOf(node browser.Node) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, node.Attrs["datetime"])
	if err != nil {
		return time.Time{}, changed()
	}
	return t, nil
}
