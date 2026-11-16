package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/web"
)

func TestListenRefusesNonLoopback(t *testing.T) {
	s := web.New(web.Deps{})
	// Already cancelled, so a server that wrongly listened would stop at once
	// and return nil instead of hanging the test.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, addr := range []string{":0", "0.0.0.0:0", "[::]:0", "192.0.2.10:0", "example.com:0", "no-port"} {
		t.Run(addr, func(t *testing.T) {
			err := s.ListenAndServe(ctx, addr)
			if err == nil || !strings.Contains(err.Error(), "loopback") {
				t.Errorf("ListenAndServe(%q) = %v, want a loopback error", addr, err)
			}
		})
	}
}

func TestListenAllowsAnyAddrInContainer(t *testing.T) {
	s := web.New(web.Deps{Container: true})
	for _, addr := range []string{"0.0.0.0:0", "[::]:0", ":0"} {
		t.Run(addr, func(t *testing.T) {
			// Already cancelled: a refused address returns an error at once,
			// an accepted one listens and then stops with nil.
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := s.ListenAndServe(ctx, addr); err != nil {
				t.Errorf("ListenAndServe(%q) in a container = %v, want nil", addr, err)
			}
		})
	}
}

func TestListenStopsWhenContextEnds(t *testing.T) {
	s := web.New(web.Deps{})
	for _, addr := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			done := make(chan error, 1)
			go func() { done <- s.ListenAndServe(ctx, addr) }()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("ListenAndServe(%q) after cancel = %v, want nil", addr, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("ListenAndServe(%q) kept serving after its context ended", addr)
			}
		})
	}
}

func TestPageFrameMarksCurrentScreenInNavigation(t *testing.T) {
	f := newFixture(t)

	body := f.get(t, "/costs")

	if !strings.Contains(body, `<a href="/costs" aria-current="page">`) {
		t.Error("Costs is not marked as the current screen")
	}
	if !strings.Contains(body, `<a href="/system">`) {
		t.Error("navigation lacks System")
	}
}

func TestStaticFilesAreServedFromTheBinary(t *testing.T) {
	f := newFixture(t)
	for path, contentType := range map[string]string{
		"/static/app.css":         "text/css",
		"/static/htmx.min.js":     "text/javascript",
		"/static/Geist.woff2":     "font/woff2",
		"/static/GeistMono.woff2": "font/woff2",
	} {
		resp, err := f.srv.Client().Get(f.srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), contentType) {
			t.Errorf("GET %s = %d %q, want 200 %s", path, resp.StatusCode, resp.Header.Get("Content-Type"), contentType)
		}
	}
}
