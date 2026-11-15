//go:build darwin

package notify_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// scriptArg returns the AppleScript passed to the only recorded command.
func scriptArg(t *testing.T, rec *recorder) string {
	t.Helper()
	if len(rec.calls) != 1 {
		t.Fatalf("runner called %d times, want 1", len(rec.calls))
	}
	c := rec.calls[0]
	if c.name != "osascript" || len(c.args) != 2 || c.args[0] != "-e" {
		t.Fatalf("runner got %q %q, want osascript -e <script>", c.name, c.args)
	}
	return c.args[1]
}

// unescapedQuotes counts the double quotes that AppleScript reads as string
// delimiters: those not preceded by a backslash escape.
func unescapedQuotes(script string) int {
	count := 0
	for i := 0; i < len(script); i++ {
		switch script[i] {
		case '\\':
			i++
		case '"':
			count++
		}
	}
	return count
}

func TestAlertStoresRowAndCallsRunner(t *testing.T) {
	n, _, rec := newNotifier(t)

	if err := n.Alert(t.Context(), notify.KindHotLead, "Hot lead: Example Dental", "Asked for a quote", 7); err != nil {
		t.Fatalf("Alert: %v", err)
	}

	stored := mustList(t, n, false)
	if len(stored) != 1 || stored[0].Title != "Hot lead: Example Dental" || stored[0].LeadID != 7 {
		t.Errorf("stored alerts = %+v, want one row for lead 7", stored)
	}
	script := scriptArg(t, rec)
	if !strings.Contains(script, "Hot lead: Example Dental") {
		t.Errorf("script %q does not contain the title", script)
	}
}

func TestAlertEscapesQuotesAndBackslashes(t *testing.T) {
	tests := []struct {
		name, title, body string
		wantEscaped       string
	}{
		{"title", `He said "hi" \ bye`, "body", `He said \"hi\" \\ bye`},
		{"body breaking out of its string", "title", `x" with title "pwned`, `x\" with title \"pwned`},
		{"trailing backslash", "title", `ends with \`, `ends with \\`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, _, rec := newNotifier(t)
			if err := n.Alert(t.Context(), notify.KindNeedsReview, tt.title, tt.body, 0); err != nil {
				t.Fatalf("Alert: %v", err)
			}
			script := scriptArg(t, rec)
			if got := unescapedQuotes(script); got != 4 {
				t.Errorf("script %q has %d string delimiters, want 4 (balanced)", script, got)
			}
			if !strings.Contains(script, tt.wantEscaped) {
				t.Errorf("script %q does not contain %q", script, tt.wantEscaped)
			}
		})
	}
}

func TestAlertCutsBodyAt200Characters(t *testing.T) {
	n, _, rec := newNotifier(t)

	if err := n.Alert(t.Context(), notify.KindHotLead, "title", strings.Repeat("é", 250), 0); err != nil {
		t.Fatalf("Alert: %v", err)
	}

	if got := strings.Count(scriptArg(t, rec), "é"); got != 200 {
		t.Errorf("script has %d body characters, want 200", got)
	}
	if got := mustList(t, n, false)[0].Body; len([]rune(got)) != 250 {
		t.Errorf("stored body has %d characters, want the full 250", len([]rune(got)))
	}
}

func TestRunnerFailureDoesNotFailAlert(t *testing.T) {
	n, _, rec := newNotifier(t)
	rec.err = errors.New("osascript not found")

	if err := n.Alert(t.Context(), notify.KindHotLead, "title", "body", 7); err != nil {
		t.Fatalf("Alert returned %v, want nil when only the desktop notification fails", err)
	}
	if got := len(mustList(t, n, false)); got != 1 {
		t.Errorf("got %d stored alerts, want 1", got)
	}
}

func TestSkippedDuplicateShowsNoSecondNotification(t *testing.T) {
	n, _, rec := newNotifier(t)

	mustAlert(t, n, notify.KindHotLead, "title", 7)
	mustAlert(t, n, notify.KindHotLead, "title", 7)

	if len(rec.calls) != 1 {
		t.Errorf("runner called %d times, want 1", len(rec.calls))
	}
}
