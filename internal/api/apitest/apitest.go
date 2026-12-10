// Package apitest helps test the JSON API's handlers.
package apitest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/app"
)

// Agents is a fake api.Agents over the given instances, by ID.
type Agents map[string]*app.App

// Agent returns the instance with this ID.
func (a Agents) Agent(id string) (*app.App, bool) {
	inst, ok := a[id]
	return inst, ok
}

// CrossAgent asserts that GET path, with {id} replaced by B's ID, never
// returns A's marker. It first checks that A's own ID does return it, so a
// handler that returns nothing cannot pass by accident.
func CrossAgent(t testing.TB, h http.Handler, path, idA, idB, markerOfA string) {
	t.Helper()
	get := func(id string) (string, string) {
		p := strings.ReplaceAll(path, "{id}", id)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return p, rec.Body.String()
	}
	if p, body := get(idA); !strings.Contains(body, markerOfA) {
		t.Errorf("GET %s does not return A's marker %q, so the cross-agent check proves nothing", p, markerOfA)
		return
	}
	if p, body := get(idB); strings.Contains(body, markerOfA) {
		t.Errorf("GET %s returns agent A's marker %q: B's ID reaches A's data", p, markerOfA)
	}
}

// JSON decodes rec's body into v, and fails the test when it is not JSON.
func JSON(t testing.TB, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decoding the response %q: %v", rec.Body, err)
	}
}
