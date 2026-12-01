package browser_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const testToken = "tok-bot-2-secret"

// fakeFleet is an in-process httptest fake of the fleet's /api/v1/browser/ API.
type fakeFleet struct {
	srv *httptest.Server

	mu         sync.Mutex
	calls      []string
	released   []string
	lastAct    fleetclient.Act
	lastRead   fleetclient.Read
	onLease    func(http.ResponseWriter, *http.Request, fleetclient.Lease)
	onRelease  func(http.ResponseWriter, *http.Request, fleetclient.Lease)
	onAct      func(http.ResponseWriter, *http.Request, fleetclient.Act)
	onRead     func(http.ResponseWriter, *http.Request, fleetclient.Read)
	onAccounts func(http.ResponseWriter, *http.Request)
}

func newFakeFleet(t *testing.T) *fakeFleet {
	t.Helper()
	f := &fakeFleet{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeFleet) channel(network string, hc *http.Client) *browser.Channel {
	if hc == nil {
		hc = f.srv.Client()
	}
	return browser.New(network, fleetclient.New(f.srv.URL, testToken, 2, hc))
}

func (f *fakeFleet) serve(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v1/browser/lease":
		var req fleetclient.Lease
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.calls = append(f.calls, "lease")
		fn := f.onLease
		f.mu.Unlock()
		if fn != nil {
			fn(w, r, req)
			return
		}
		writeJSON(w, http.StatusOK, fleetclient.Lease{
			Slot: req.Slot, ID: "lease-1", ExpiresAt: time.Date(2026, 12, 1, 9, 32, 0, 0, time.UTC),
		})

	case "POST /api/v1/browser/release":
		var req fleetclient.Lease
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.calls = append(f.calls, "release")
		f.released = append(f.released, req.ID)
		fn := f.onRelease
		f.mu.Unlock()
		if fn != nil {
			fn(w, r, req)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case "POST /api/v1/browser/act":
		var req fleetclient.Act
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.calls = append(f.calls, "act")
		f.lastAct = req
		fn := f.onAct
		f.mu.Unlock()
		if fn != nil {
			fn(w, r, req)
			return
		}
		writeJSON(w, http.StatusOK, fleetclient.ActResult{ExternalID: "urn:li:comment:1"})

	case "POST /api/v1/browser/read":
		var req fleetclient.Read
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.calls = append(f.calls, "read")
		f.lastRead = req
		fn := f.onRead
		f.mu.Unlock()
		if fn != nil {
			fn(w, r, req)
			return
		}
		writeJSON(w, http.StatusOK, []fleetclient.ReadItem{})

	case "GET /api/v1/browser/accounts":
		f.mu.Lock()
		f.calls = append(f.calls, "accounts")
		fn := f.onAccounts
		f.mu.Unlock()
		if fn != nil {
			fn(w, r)
			return
		}
		writeJSON(w, http.StatusOK, []fleetclient.Account{{Network: "linkedin", State: "live"}})

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeFleet) snapshot() (calls, released []string, act fleetclient.Act, read fleetclient.Read) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls), slices.Clone(f.released), f.lastAct, f.lastRead
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRefusal(w http.ResponseWriter, r fleetclient.Refusal) {
	writeJSON(w, http.StatusConflict, r)
}
