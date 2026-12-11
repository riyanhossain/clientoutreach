package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// problemDays is how far back the bounce and stop-request table looks.
const problemDays = 14

// channelsView is the Channels screen: email, the browser channels, the
// chosen social networks, the sends of unknown outcome, and the last 14
// days' bounces and stop requests.
type channelsView struct {
	Email           emailChannel       `json:"email"`
	Unresolved      []unresolvedRow    `json:"unresolved"`
	BrowserChannels []browserChannel   `json:"browser_channels"`
	ShowSocial      bool               `json:"show_social"`
	Networks        []socialNetworkRow `json:"networks"`
	PostsToday      int                `json:"posts_today"`
	Days            []int              `json:"days"` // day of the month of each column, oldest first
	Bounces         []int              `json:"bounces"`
	Stops           []int              `json:"stops"`
	BounceTotal     int                `json:"bounce_total"`
	StopTotal       int                `json:"stop_total"`
}

// emailChannel is the email channel's state and today's sends against its
// caps. Status is safety.State's: "ok", "stopped" or "disabled".
type emailChannel struct {
	Status      string       `json:"status"`
	Reason      string       `json:"reason"`
	LastSuccess string       `json:"last_success"`
	FirstSent   int          `json:"first_sent"`
	FirstCap    int          `json:"first_cap"`
	Ramp        string       `json:"ramp"` // where the ramp-up is, or empty once it is over
	Today       []todaySends `json:"today"`
}

type todaySends struct {
	Label string `json:"label"`
	Sent  int    `json:"sent"`
	Cap   int    `json:"cap"`
}

// testResult is what a connection test, a save or a resume found, in the
// owner's words. It never carries a key, a password or a token.
type testResult struct {
	OK    bool     `json:"ok"`
	Lines []string `json:"lines,omitempty"`
}

func testFailed(problem string) testResult { return testResult{Lines: []string{problem}} }

func getChannels(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	v, err := readChannels(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// testEmail logs in to the mailbox through Health, which sends nothing.
func testEmail(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	h := svc.Email.Health(r.Context())
	res := testResult{OK: true, Lines: []string{"The connection works."}}
	switch h.Status {
	case "ok":
	case "disabled":
		res = testFailed("Email is not set up: " + h.Reason + ". Mailboxes are added and tested on the Connections screen.")
	default:
		res = testFailed("The connection failed: " + h.Reason)
	}
	writeJSON(w, http.StatusOK, res)
}

// resumeChannel turns email, a browser channel or a social network on, from
// disabled or stopped, only while its connection answers ok.
func resumeChannel(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx, name := r.Context(), r.PathValue("name")
	var refusal string
	var err error
	switch bc := browserFor(svc, name); {
	case name == "email":
		refusal, err = emailRefusal(ctx, svc)
	case bc != nil && !publisherOnly(ctx, svc, name):
		refusal = browserResumeRefusal(ctx, bc)
	case slices.Contains(settings.SocialNetworks(), name):
		refusal = publisherRefusal(ctx, svc, name)
	default:
		notFound(w, "no_such_channel", "There is no channel by this name.")
		return
	}
	if err == nil && refusal == "" {
		err = svc.Guard.ResumeChannel(ctx, name)
	}
	switch {
	case err != nil:
		internalError(w, r, err)
	case refusal != "":
		writeJSON(w, http.StatusOK, testFailed(refusal))
	default:
		writeJSON(w, http.StatusOK, testResult{OK: true})
	}
}

// emailRefusal says why email cannot be turned on: the agent's goal is to
// grow an audience, or the mailbox does not answer ok. "" means it can.
func emailRefusal(ctx context.Context, svc app.Services) (string, error) {
	goal, err := svc.Settings.BotGoal(ctx)
	if err != nil {
		return "", err
	}
	if goal == "grow_audience" {
		return "Email stays off: this agent's goal is to grow an audience, which uses posts and replies, not cold email.", nil
	}
	if h := svc.Email.Health(ctx); h.Status != "ok" {
		return "Email was not turned on: " + h.Reason + ".", nil
	}
	return "", nil
}

func readChannels(ctx context.Context, svc app.Services) (channelsView, error) {
	oc, err := ownerClockOf(ctx, svc)
	if err != nil {
		return channelsView{}, err
	}
	state, err := svc.Guard.ChannelState(ctx, "email")
	if err != nil {
		return channelsView{}, err
	}
	v := channelsView{Email: emailChannel{Status: state.Status, Reason: state.Reason, LastSuccess: "Never"},
		Unresolved: []unresolvedRow{}, BrowserChannels: []browserChannel{}, Networks: []socialNetworkRow{}}
	if !state.LastSuccess.IsZero() {
		v.Email.LastSuccess = oc.when(state.LastSuccess)
	}
	for _, add := range []func(context.Context, app.Services, *channelsView, ownerClock) error{
		addTodaysSends, addBrowserChannels, addSocialNetworks, addUnresolved, addProblemDays,
	} {
		if err := add(ctx, svc, &v, oc); err != nil {
			return channelsView{}, err
		}
	}
	return v, nil
}

// addTodaysSends counts today's email sends by action, as the guard counts
// them against the caps: begun today and not failed.
func addTodaysSends(ctx context.Context, svc app.Services, v *channelsView, oc ownerClock) error {
	start := oc.dayStart()
	rows, err := svc.DB.QueryContext(ctx, `SELECT action, COUNT(*) FROM send_ledger
		WHERE channel = 'email' AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL GROUP BY action`,
		store.Ms(start), store.Ms(start.AddDate(0, 0, 1)))
	if err != nil {
		return fmt.Errorf("counting today's email sends: %w", err)
	}
	defer rows.Close()
	sent := map[string]int{}
	for rows.Next() {
		var action string
		var n int
		if err := rows.Scan(&action, &n); err != nil {
			return fmt.Errorf("counting today's email sends: %w", err)
		}
		sent[action] = n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting today's email sends: %w", err)
	}
	e := &v.Email
	e.FirstSent = sent["first_contact"]
	if e.FirstCap, e.Ramp, err = firstContactCap(ctx, svc); err != nil {
		return err
	}
	for _, a := range []struct{ action, label string }{{"follow_up", "Follow-ups today"}, {"reply", "Replies today"}} {
		limit, err := svc.Settings.CapFor(ctx, "email", a.action)
		if err != nil {
			return err
		}
		e.Today = append(e.Today, todaySends{Label: a.label, Sent: sent[a.action], Cap: limit})
	}
	return nil
}

// firstContactCap is today's email first-contact cap as safety.Guard enforces
// it and, while the ramp-up is in progress, a note saying so.
func firstContactCap(ctx context.Context, svc app.Services) (int, string, error) {
	limit, ramping, err := svc.Guard.EffectiveCap(ctx, "email", "first_contact")
	if err != nil || !ramping {
		return limit, "", err
	}
	configured, err := svc.Settings.CapFor(ctx, "email", "first_contact")
	if err != nil {
		return 0, "", err
	}
	return limit, fmt.Sprintf("Ramping up: %d of %d per day", limit, configured), nil
}

// addProblemDays counts the replies classified bounce and stop on each of
// the last problemDays days, today included.
func addProblemDays(ctx context.Context, svc app.Services, v *channelsView, oc ownerClock) error {
	start := oc.dayStart().AddDate(0, 0, 1-problemDays)
	v.Bounces, v.Stops = make([]int, problemDays), make([]int, problemDays)
	for i := range problemDays {
		v.Days = append(v.Days, start.AddDate(0, 0, i).Day())
	}
	rows, err := svc.DB.QueryContext(ctx, `SELECT classification, created_at FROM messages
		WHERE direction = 'in' AND classification IN ('bounce', 'stop') AND created_at >= ?`, store.Ms(start))
	if err != nil {
		return fmt.Errorf("counting bounces and stop requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var class string
		var atMs int64
		if err := rows.Scan(&class, &atMs); err != nil {
			return fmt.Errorf("counting bounces and stop requests: %w", err)
		}
		i := daysBetween(start, store.FromMs(atMs).In(oc.now.Location()))
		if i < 0 || i >= problemDays {
			continue
		}
		if class == "bounce" {
			v.Bounces[i]++
			v.BounceTotal++
		} else {
			v.Stops[i]++
			v.StopTotal++
		}
	}
	return rows.Err()
}

// daysBetween is how many calendar days b is after a, in b's location.
func daysBetween(a, b time.Time) int {
	ay, am, ad := a.In(b.Location()).Date()
	by, bm, bd := b.Date()
	d := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC).Sub(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC))
	return int(d / (24 * time.Hour))
}

// ownerClock is the time now in the owner's timezone, the one their working
// hours are set in, which every time on these screens is shown in.
type ownerClock struct{ now time.Time }

func ownerClockOf(ctx context.Context, svc app.Services) (ownerClock, error) {
	wh, err := svc.Settings.WorkingHours(ctx)
	if err != nil {
		return ownerClock{}, fmt.Errorf("reading the owner's timezone: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return ownerClock{}, fmt.Errorf("loading timezone %q: %w", wh.Timezone, err)
	}
	return ownerClock{svc.Clock.Now().In(loc)}, nil
}

// when formats t relative to now: the time alone today, "Tomorrow 08:05",
// or with its date.
func (c ownerClock) when(t time.Time) string {
	t = t.In(c.now.Location())
	switch {
	case sameDate(t, c.now):
		return t.Format("15:04")
	case sameDate(t, c.now.AddDate(0, 0, 1)):
		return "Tomorrow " + t.Format("15:04")
	default:
		return t.Format("Mon 2 Jan 15:04")
	}
}

// dayStart is midnight at the start of today.
func (c ownerClock) dayStart() time.Time {
	y, m, d := c.now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, c.now.Location())
}

// joinAnd joins words as "a", "a and b" or "a, b and c".
func joinAnd(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}
