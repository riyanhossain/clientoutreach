package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const suppressionCSVHeader = "kind,value,reason,added_at\n"

// postSuppressions sends an import with body as the owner of session, or
// signed out when session is "".
func postSuppressions(t *testing.T, h http.Handler, session string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encoding the body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/suppressions", bytes.NewReader(b))
	req.Header.Set("Origin", "http://localhost:7878")
	if session != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// suppressionCounts reads an import's answer, failing unless it is a 200.
func suppressionCounts(t *testing.T, rec *httptest.ResponseRecorder) (added, skipped, invalid int) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s, want 200", rec.Code, rec.Body)
	}
	var got struct{ Added, Skipped, Invalid int }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body, err)
	}
	return got.Added, got.Skipped, got.Invalid
}

func TestImportAddsAddressesAndDomainsToTheSharedList(t *testing.T) {
	h, _, session := newSuppressionFixture(t)

	rec := postSuppressions(t, h, session, map[string]any{"confirm": true,
		"entries": " Client@Example.COM\r\n\nexample.org  \r\nhttps://www.Example.net/contact\n"})
	if a, s, i := suppressionCounts(t, rec); a != 3 || s != 0 || i != 0 {
		t.Errorf("counts = added %d, skipped %d, invalid %d; want 3, 0, 0", a, s, i)
	}
	want := suppressionCSVHeader +
		"email,client@example.com,owner_import,2026-12-10T11:44:00Z\n" +
		"domain,example.org,owner_import,2026-12-10T11:44:00Z\n" +
		"domain,example.net,owner_import,2026-12-10T11:44:00Z\n"
	if got := downloadSuppressions(t, h, session); got != want {
		t.Errorf("the download is\n%s\nwant\n%s", got, want)
	}
}

func TestImportCountsWhatWasAlreadyThereAsSkipped(t *testing.T) {
	h, reg, session := newSuppressionFixture(t)
	a, err := reg.CreateAgent(t.Context(), "Agent", "book_calls")
	if err != nil {
		t.Fatalf("registering an agent: %v", err)
	}
	if _, err := reg.Suppress(t.Context(), fleetclient.Suppression{AgentID: a.ID, Kind: "email", Value: "stop@example.com", Reason: "unsubscribe"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}

	rec := postSuppressions(t, h, session, map[string]any{"confirm": true, "entries": "STOP@example.com\nexample.org\nexample.org"})
	if a, s, i := suppressionCounts(t, rec); a != 1 || s != 2 || i != 0 {
		t.Errorf("counts = added %d, skipped %d, invalid %d; want 1, 2, 0", a, s, i)
	}
}

func TestImportCountsInvalidLinesAndStoresNoneOfThem(t *testing.T) {
	for name, tc := range map[string]struct {
		line        string
		wantInvalid int
	}{
		"a bare word":               {"studio", 1},
		"an address with no domain": {"jane@", 1},
		"a free-mail domain":        {"gmail.com", 1},
		"a line of spaces":          {"   \t ", 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, session := newSuppressionFixture(t)

			rec := postSuppressions(t, h, session, map[string]any{"confirm": true, "entries": "example.org\n" + tc.line + "\n"})
			if a, s, i := suppressionCounts(t, rec); a != 1 || s != 0 || i != tc.wantInvalid {
				t.Errorf("counts = added %d, skipped %d, invalid %d; want 1, 0, %d", a, s, i, tc.wantInvalid)
			}
			want := suppressionCSVHeader + "domain,example.org,owner_import,2026-12-10T11:44:00Z\n"
			if got := downloadSuppressions(t, h, session); got != want {
				t.Errorf("the download is\n%s\nwant only example.org", got)
			}
		})
	}
}

// suppressionLines returns n distinct example addresses, one per line.
func suppressionLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "lead-%d@example.com\n", i)
	}
	return b.String()
}

// wantSuppressionRefused checks rec is a 422 naming field, and that nothing
// was added to the list.
func wantSuppressionRefused(t *testing.T, h http.Handler, session string, rec *httptest.ResponseRecorder, field string) {
	t.Helper()
	var got struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusUnprocessableEntity || err != nil || got.Error.Fields[field] == "" {
		t.Errorf("answer = %d %s, want 422 with a %s field error", rec.Code, rec.Body, field)
	}
	if got := downloadSuppressions(t, h, session); got != suppressionCSVHeader {
		t.Errorf("the download is\n%s\nwant no entry", got)
	}
}

func TestImportIsRefusedWithoutConfirm(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"confirm false":   {"entries": "client@example.com", "confirm": false},
		"confirm missing": {"entries": "client@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, session := newSuppressionFixture(t)
			wantSuppressionRefused(t, h, session, postSuppressions(t, h, session, body), "confirm")
		})
	}
}

func TestImportIsRefusedWhenEmpty(t *testing.T) {
	for name, entries := range map[string]string{"nothing": "", "only blank lines": "\n  \r\n\t\n"} {
		t.Run(name, func(t *testing.T) {
			h, _, session := newSuppressionFixture(t)
			rec := postSuppressions(t, h, session, map[string]any{"entries": entries, "confirm": true})
			wantSuppressionRefused(t, h, session, rec, "entries")
		})
	}
}

func TestImportRefusesMoreThan1000Lines(t *testing.T) {
	h, _, session := newSuppressionFixture(t)

	rec := postSuppressions(t, h, session, map[string]any{"entries": suppressionLines(1001), "confirm": true})
	wantSuppressionRefused(t, h, session, rec, "entries")

	// Blank lines are not counted, so 1,000 entries among them are accepted.
	rec = postSuppressions(t, h, session, map[string]any{"entries": "\n\n" + suppressionLines(1000) + "\n", "confirm": true})
	if a, s, i := suppressionCounts(t, rec); a != 1000 || s != 0 || i != 0 {
		t.Errorf("counts = added %d, skipped %d, invalid %d; want 1000, 0, 0", a, s, i)
	}
}

func TestImportNeedsASession(t *testing.T) {
	h, _, session := newSuppressionFixture(t)

	rec := postSuppressions(t, h, "", map[string]any{"entries": "client@example.com", "confirm": true})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d, want 401", rec.Code)
	}
	if got := downloadSuppressions(t, h, session); got != suppressionCSVHeader {
		t.Errorf("the download is\n%s\nwant no entry", got)
	}
}

func TestAnImportedAddressIsRefusedForEveryAgent(t *testing.T) {
	h, reg, session := newSuppressionFixture(t)
	var agents []string
	for _, name := range []string{"First", "Second"} {
		a, err := reg.CreateAgent(t.Context(), name, "book_calls")
		if err != nil {
			t.Fatalf("registering an agent: %v", err)
		}
		agents = append(agents, a.ID)
	}

	suppressionCounts(t, postSuppressions(t, h, session, map[string]any{"entries": "client@example.com\nexample.org", "confirm": true}))
	for _, id := range agents {
		for _, to := range []string{"client@example.com", "someone.else@example.org"} {
			res, err := reg.Check(t.Context(), fleetclient.CheckRequest{AgentID: id, Channel: "email", To: to})
			if err != nil || res.Reason != "suppressed" {
				t.Errorf("Check(%s, %s) = %+v, %v; want suppressed", id, to, res, err)
			}
		}
	}
}

func TestImportEchoesAndLogsNoEntry(t *testing.T) {
	var logged bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	h, _, session := newSuppressionFixture(t)
	entries := []string{"client@example.com", "example.org", "studio", "gmail.com", "jane@"}

	var answers bytes.Buffer
	for _, body := range []map[string]any{
		{"entries": strings.Join(entries, "\n"), "confirm": true},
		{"entries": strings.Join(entries, "\n"), "confirm": true},
		{"entries": strings.Join(entries, "\n")},
	} {
		answers.Write(postSuppressions(t, h, session, body).Body.Bytes())
	}
	for _, e := range entries {
		if strings.Contains(answers.String(), e) || strings.Contains(logged.String(), e) {
			t.Errorf("%q appears in an answer or the log:\n%s\n%s", e, answers.String(), logged.String())
		}
	}
}
