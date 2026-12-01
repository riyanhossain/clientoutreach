package browsertest_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/browsertest"
)

const feed = "https://www.example.com/feed"

const feedHTML = `<html><body>
<main id="main">
  <article class="post first" data-id="1"><a class="author" href="/in/ana">Ana   Example</a><p>Hello <b>there</b></p></article>
  <article class="post" data-id="2"><a class="author" href="/in/ben">Ben Example</a><p>Second</p></article>
</main>
<aside><a class="author" href="/in/cy">Cy</a></aside>
<form><textarea aria-label="Add a comment"></textarea><button type="submit">Post</button></form>
<script>var hidden = "not text";</script>
</body></html>`

func TestBrowsertestFindsClicksAndTypesBySelector(t *testing.T) {
	ctx := context.Background()
	d := browsertest.NewDialer(map[string]string{feed: feedHTML})
	p, closeTab, err := d.Open(ctx, 3, []string{"www.example.com"})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := p.Go(ctx, feed); err != nil {
		t.Fatalf("Go: %v", err)
	}
	if p.URL() != feed {
		t.Errorf("URL() = %q", p.URL())
	}

	for _, tc := range []struct {
		css  string
		want []string // each match's text
	}{
		{"article", []string{"Ana Example Hello there", "Ben Example Second"}},
		{"#main", []string{"Ana Example Hello there Ben Example Second"}},
		{".author", []string{"Ana Example", "Ben Example", "Cy"}},
		{"article.post.first", []string{"Ana Example Hello there"}},
		{"[data-id]", []string{"Ana Example Hello there", "Ben Example Second"}},
		{"[data-id=2] p", []string{"Second"}},
		{`textarea[aria-label="Add a comment"]`, []string{""}},
		{"main .author", []string{"Ana Example", "Ben Example"}},
		{"#main article a[href='/in/ben']", []string{"Ben Example"}},
		{"aside article", nil},
		{"body", []string{"Ana Example Hello there Ben Example Second Cy Post"}},
	} {
		nodes, err := p.Find(ctx, tc.css)
		if err != nil {
			t.Errorf("Find(%q): %v", tc.css, err)
			continue
		}
		var got []string
		for _, n := range nodes {
			got = append(got, n.Text)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("Find(%q) = %q, want %q", tc.css, got, tc.want)
		}
	}
	nodes, _ := p.Find(ctx, "aside a")
	if len(nodes) != 1 || nodes[0].Attrs["href"] != "/in/cy" || nodes[0].Attrs["class"] != "author" {
		t.Errorf("Find(aside a) attrs = %v", nodes)
	}
	for _, css := range []string{"a > b", "a:hover", "a,b", "[data-id", "#", ""} {
		if _, err := p.Find(ctx, css); err == nil {
			t.Errorf("Find(%q) is outside the subset but was accepted", css)
		}
	}

	if err := p.Click(ctx, "form button[type=submit]"); err != nil {
		t.Errorf("Click: %v", err)
	}
	if err := p.Type(ctx, "form textarea", "Nice post"); err != nil {
		t.Errorf("Type: %v", err)
	}
	if err := p.Click(ctx, "#missing"); !errors.Is(err, browser.ErrNotFound) {
		t.Errorf("Click on nothing = %v, want ErrNotFound", err)
	}
	if err := p.Type(ctx, "input", "x"); !errors.Is(err, browser.ErrNotFound) {
		t.Errorf("Type into nothing = %v, want ErrNotFound", err)
	}
	if err := p.Go(ctx, "https://evil.example.org/"); !errors.Is(err, browser.ErrHostRefused) {
		t.Errorf("Go off the list = %v, want ErrHostRefused", err)
	}
	broken := errors.New("broken")
	d.Fail("Click", broken)
	if err := p.Click(ctx, "button"); !errors.Is(err, broken) {
		t.Errorf("Click told to fail = %v", err)
	}
	if err := p.Click(ctx, "button"); err != nil {
		t.Errorf("Click after the failure = %v, want only one call to fail", err)
	}
	closeTab()

	want := []browsertest.Call{
		{Op: "Open", Env: 3},
		{Op: "Go", Arg: feed},
		{Op: "Click", Arg: "form button[type=submit]"},
		{Op: "Type", Arg: "form textarea", Text: "Nice post"},
		{Op: "Click", Arg: "#missing"},
		{Op: "Type", Arg: "input", Text: "x"},
		{Op: "Go", Arg: "https://evil.example.org/"},
		{Op: "Click", Arg: "button"},
		{Op: "Click", Arg: "button"},
		{Op: "Close", Env: 3},
	}
	if got := d.Calls(); !slices.Equal(got, want) {
		t.Errorf("Calls() =\n%v\nwant\n%v", got, want)
	}
}
