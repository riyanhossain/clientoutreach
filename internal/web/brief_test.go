package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestBriefScreenSavesBrief(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "bot_start_hint", "Email to businesses with a visible need."); err != nil {
		t.Fatalf("setting start hint: %v", err)
	}
	if err := f.settings.SetProfile(t.Context(), settings.OwnerProfile{
		Name:            "Sam Example",
		BusinessName:    "Northlane Studio",
		BusinessAddress: "418 Cedar Street, Austin, TX 78701",
		BookingURL:      "northlane.example/call",
	}); err != nil {
		t.Fatalf("setting profile: %v", err)
	}

	initial := f.get(t, "/brief")
	for _, want := range []string{
		"Email to businesses with a visible need.",
		"Read-only",
		"Sam Example, Northlane Studio",
		`href="/settings/profile"`,
		`href="/strategy"`,
		`<a href="/brief" aria-current="page">`,
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("GET /brief lacks %q", want)
		}
	}

	wantBrief := "What you do: Bookkeeping for independent veterinary practices.\n\nNever say: Never promise tax advice."
	resp := f.postForm(t, "/brief", url.Values{"brief": {wantBrief}})

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/brief" {
		t.Fatalf("POST /brief = %d to %q, want 303 to /brief", resp.StatusCode, resp.Header.Get("Location"))
	}
	got, err := f.settings.BotBrief(t.Context())
	if err != nil {
		t.Fatalf("BotBrief: %v", err)
	}
	if got != wantBrief {
		t.Errorf("saved brief = %q, want %q", got, wantBrief)
	}
	changed := f.settingsChanged(t)
	if len(changed) != 1 || !reflect.DeepEqual(changed[0].Detail, map[string]any{"key": "bot_brief"}) {
		t.Fatalf("settings.changed actions = %+v, want one with key bot_brief only", changed)
	}
	if raw, _ := json.Marshal(changed[0]); strings.Contains(string(raw), "Bookkeeping") {
		t.Errorf("settings.changed action leaked brief text: %s", raw)
	}
	if after := text(f.get(t, "/brief")); !strings.Contains(after, "Bookkeeping for independent veterinary practices.") {
		t.Errorf("reloaded /brief lacks saved brief:\n%s", after)
	}
}

func TestBriefEscapesTextAndRequiresSameOrigin(t *testing.T) {
	f := newFixture(t)
	const evil = `<script>alert(1)</script>`
	if err := f.settings.SetBotBrief(t.Context(), evil); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	if err := f.settings.Set(t.Context(), "bot_start_hint", evil); err != nil {
		t.Fatalf("setting start hint: %v", err)
	}

	body := f.get(t, "/brief")
	if strings.Contains(body, evil) {
		t.Fatalf("GET /brief contains unescaped script tag:\n%s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("GET /brief lacks escaped brief text")
	}

	resp := f.post(t, "/brief", http.Header{"Origin": {"http://evil.example"}}, "")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin POST /brief = %d, want 403", resp.StatusCode)
	}
}
