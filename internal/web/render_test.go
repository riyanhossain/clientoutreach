package web_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// systemPageIn serves the dashboard of a bot named "Pet <clinic>" with
// fleetPublicURL, and returns its System page.
func systemPageIn(t *testing.T, fleetPublicURL string) string {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.Set(t.Context(), "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{time.Monday}}); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := st.SetBot(t.Context(), "Pet <clinic>", "book_calls"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}
	log := actionlog.New(db, clk)
	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: jobs.New(db, clk, log), Clock: clk,
		Approvals: approval.New(db, st, log, clk), FleetPublicURL: fleetPublicURL}).Handler())
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL + "/system")
	if err != nil {
		t.Fatalf("GET /system: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /system: status %d, err %v, body:\n%s", resp.StatusCode, err, body)
	}
	return string(body)
}

func TestInstanceFrameShowsBotNameAndAllBotsLinkOnlyInAFleet(t *testing.T) {
	inFleet := systemPageIn(t, "http://127.0.0.1:7878/")
	for _, want := range []string{`<p class="scope small muted">Pet &lt;clinic&gt;</p>`, `href="http://127.0.0.1:7878/"`, "All bots"} {
		if !strings.Contains(inFleet, want) {
			t.Errorf("in a fleet, the frame lacks %q", want)
		}
	}

	alone := systemPageIn(t, "")
	for _, unwanted := range []string{"Pet &lt;clinic&gt;", "All bots", "127.0.0.1:7878"} {
		if strings.Contains(alone, unwanted) {
			t.Errorf("standalone, the frame shows %q", unwanted)
		}
	}
}
