package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// hourly gives container one sample an hour for the last days days.
func hourly(container string, days int) []fleet.Sample {
	var out []fleet.Sample
	for at := now.Add(-time.Duration(days) * 24 * time.Hour); !at.After(now); at = at.Add(time.Hour) {
		out = append(out, fleet.Sample{At: at, Container: container, CPUMilli: 20, MemBytes: 50 << 20,
			RxBytes: int64(at.Hour()) << 20, TxBytes: 1 << 20})
	}
	return out
}

func TestResourcesPageDrawsOneChartPerContainer(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))
	for _, c := range []string{"fleet", "bot-1", "bot-2"} {
		h.app.samples[c] = hourly(c, 7)
	}

	for _, path := range []string{"/resources", "/resources?window=7d"} {
		page := h.get(t, path)
		for _, c := range []string{"fleet", "bot-1", "bot-2"} {
			for _, chart := range []string{`aria-label="CPU of ` + c + ` `, `aria-label="Memory of ` + c + ` `} {
				if n := strings.Count(page, chart); n != 1 {
					t.Errorf("%s draws %d charts labelled %q, want 1", path, n, chart)
				}
			}
		}
		if n := strings.Count(page, "<svg viewBox="); n != 6 {
			t.Errorf("%s draws %d charts, want 6", path, n)
		}
	}
	if page := h.get(t, "/resources?window=7d"); !strings.Contains(page, "over 7 days") {
		t.Error("the 7-day window is not drawn over 7 days")
	}
}

func TestFleetPageDrawsStackMemoryAndContainerTotals(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))
	for _, c := range []string{"fleet", "bot-1", "bot-2"} {
		h.app.samples[c] = hourly(c, 1)
	}

	page := h.get(t, "/")

	chart := page[strings.Index(page, `aria-label="Memory used by all containers over 24 hours"`):]
	chart = chart[:strings.Index(chart, "</svg>")]
	// Three containers of 50 MB each hour: a line near 150 MB, on a scale
	// that ends at 150 MB.
	if !strings.Contains(chart, ">150 MB</text>") || !strings.Contains(chart, `<path d="M52.0 `) || !strings.Contains(chart, " L") {
		t.Errorf("the stack-memory chart does not draw the containers' sum:\n%s", chart)
	}
	// fleet 50 MB and 2.0% from its last sample; each bot 48 MB and 2.1%
	// from its snapshot.
	total := rowOf(t, page, "Whole stack")
	for _, want := range []string{"6.2%", "146 MB"} {
		if !strings.Contains(total, want) {
			t.Errorf("the Whole stack row lacks %q:\n%s", want, total)
		}
	}
	containers := page[strings.Index(page, "<h2>Containers</h2>"):]
	if row := rowOf(t, containers, "Accounting firm leads</td>"); !strings.Contains(row, "08:00") {
		t.Errorf("bot-1's row does not show when it started:\n%s", row)
	}
	if row := rowOf(t, containers, "Fleet service</td>"); !strings.Contains(row, "—") {
		t.Errorf("the fleet's row shows an up-since time it does not know:\n%s", row)
	}
}

func TestNeedsYouListsEveryBotsItemsMostUrgentFirst(t *testing.T) {
	stopped := live(3, "Studio audience", nil)
	stopped.ContainerState = "exited"
	h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", func(s *fleetclient.Summary) {
		invoicing(s)
		s.NeedsYou.UnresolvedSends = 1
	}), stopped)

	page := h.get(t, "/needs-you")

	order := []string{"Studio audience is stopped", "2 replies to answer", "1 send to check", "12 sequences to approve", "3 sequences to approve"}
	last := -1
	for _, item := range order {
		i := strings.Index(page, item)
		if i < 0 {
			t.Fatalf("Needs you lacks %q", item)
		}
		if i < last {
			t.Errorf("%q is listed before a more urgent item", item)
		}
		last = i
	}
	if !strings.Contains(page, `href="http://127.0.0.1:7802/inbox"`) {
		t.Error("a reply does not link into its bot's own dashboard")
	}
}
