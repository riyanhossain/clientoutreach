//go:build chromium

package browser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestCDPPageAgainstChromium drives CO-110's image. It skips unless the
// image's automation port is reachable on cdpTestAddr, for example with
//
//	docker build -t outreach-browser deploy/browser
//	docker run --rm -d --name co116-browser -p 127.0.0.1:9222:9222 -e OUTREACH_VIEW_KEY=test \
//	  --read-only --tmpfs /tmp --tmpfs /data:uid=65532,gid=65532,mode=0700 \
//	  --cap-drop ALL --security-opt no-new-privileges:true \
//	  --add-host host.docker.internal:host-gateway outreach-browser
//	go test -tags chromium -run TestCDPPageAgainstChromium -v ./internal/fleet/browser/
//
// The browser loads only this test's own server, which it reaches as
// pageHost.
func TestCDPPageAgainstChromium(t *testing.T) {
	const (
		cdpTestAddr = "127.0.0.1:9222"
		viewKey     = "test" // the container's OUTREACH_VIEW_KEY above
		pageHost    = "host.docker.internal"
	)
	if c, err := net.DialTimeout("tcp", cdpTestAddr, time.Second); err != nil {
		t.Skipf("no browser at %s: %v", cdpTestAddr, err)
	} else {
		c.Close()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<!doctype html><title>t</title>
<h1 class="title">Hello   <b>there</b></h1>
<input id="q" aria-label="Query">
<button id="go" onclick="document.getElementById('out').textContent = 'got ' + document.getElementById('q').value">Go</button>
<p id="out"></p>`))
	})
	mux.HandleFunc("GET /hop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://refused.example.org/", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	base := "http://" + pageHost + ":" + port

	ctx := context.Background()
	d := newCDPDialer(http.DefaultClient, func(int) string { return cdpTestAddr }, func(int) string { return viewKey })
	p, closeTab, err := d.Open(ctx, 1, []string{pageHost})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeTab()

	if err := p.Go(ctx, base+"/"); err != nil {
		t.Fatalf("Go: %v", err)
	}
	t.Logf("loaded %s", p.URL())
	nodes, err := p.Find(ctx, "h1.title")
	if err != nil || len(nodes) != 1 || nodes[0].Text != "Hello there" || nodes[0].Attrs["class"] != "title" {
		t.Fatalf("Find(h1.title) = %+v, %v", nodes, err)
	}
	t.Logf("found h1.title: %+v", nodes[0])
	if err := p.Type(ctx, "#q", "héllo wörld"); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if err := p.Click(ctx, "button#go"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	nodes, err = p.Find(ctx, "#out")
	if err != nil || len(nodes) != 1 || nodes[0].Text != "got héllo wörld" {
		t.Fatalf("after typing and clicking, Find(#out) = %+v, %v", nodes, err)
	}
	t.Logf("typed into #q, clicked button#go, #out reads %q", nodes[0].Text)
	if err := p.Click(ctx, "#missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Click(#missing) = %v, want ErrNotFound", err)
	}

	if err := p.Go(ctx, base+"/hop"); !errors.Is(err, ErrHostRefused) {
		t.Fatalf("Go through a redirect off the list = %v, want ErrHostRefused", err)
	}
	t.Logf("a redirect to another host was refused; URL() is now %q", p.URL())
}
