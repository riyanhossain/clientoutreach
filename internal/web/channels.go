package web

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// problemDays is how far back the bounce and stop-request table looks.
const problemDays = 14

// channelsView is the channel screen: email and any chosen social networks.
type channelsView struct {
	Status, Reason string // safety.State's for email: "ok", "stopped" or "disabled"
	LastSuccess    string
	FirstSent      int
	FirstCap       int
	Ramp           string // where the ramp-up is, or empty once it is over
	Today          []todaySends
	Test           *healthResult // set after Test connection or a refused resume
	// TurnOn offers Turn on email: the channel is disabled and Test
	// connection just passed. The page itself never logs in to the mailbox.
	TurnOn          bool
	Unresolved      []unresolvedRow
	BrowserChannels []browserChannelView
	ShowSocial      bool
	Networks        []socialNetworkRow
	PostsToday      int
	Days            []int // day of the month of each column, oldest first
	Bounces, Stops  []int
	BounceTotal     int
	StopTotal       int
}

type todaySends struct {
	Label     string
	Sent, Cap int
}

type healthResult struct {
	OK      bool
	Message string
}

type unresolvedRow struct {
	ID            int64
	IsPost        bool
	IsBrowser     bool
	Network       string
	Action        string
	Excerpt       string
	Lead, Subject string
	StepNo        int
	At            string
}

func (s *Server) channelsPage(w http.ResponseWriter, r *http.Request) {
	s.renderChannels(w, r, nil)
}

// testEmail logs in to the mailbox through Health, which sends nothing, and
// shows the answer on the channel screen.
func (s *Server) testEmail(w http.ResponseWriter, r *http.Request) {
	h := s.d.Email.Health(r.Context())
	res := healthResult{OK: h.Status == "ok", Message: "The connection works."}
	switch h.Status {
	case "ok":
	case "disabled":
		res.Message = "Email is not set up: " + h.Reason + ". Mailboxes are added and tested on the Connections screen."
	default:
		res.Message = "The connection failed: " + h.Reason
	}
	s.renderChannels(w, r, &res)
}

// resumeChannel turns email or a social network on, from disabled or stopped,
// only while its underlying connection answers ok.
func (s *Server) resumeChannel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "email" {
		s.resumeEmail(w, r)
		return
	}
	if bc := s.browserChannel(name); bc != nil {
		s.resumeBrowserChannel(w, r, bc)
		return
	}
	if !slices.Contains(settings.SocialNetworks(), name) {
		http.NotFound(w, r)
		return
	}
	s.resumeSocialNetwork(w, r, name)
}

// resumeEmail turns email on only when the bot's goal allows cold email and
// the mailbox answers ok.
func (s *Server) resumeEmail(w http.ResponseWriter, r *http.Request) {
	goal, err := s.d.Settings.BotGoal(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if goal == "grow_audience" {
		s.renderChannels(w, r, &healthResult{Message: "Email stays off: this bot's goal is to grow an audience, " +
			"which uses posts and replies, not cold email."})
		return
	}
	if h := s.d.Email.Health(r.Context()); h.Status != "ok" {
		s.renderChannels(w, r, &healthResult{Message: "Email was not turned on: " + h.Reason + "."})
		return
	}
	if err := s.d.Guard.ResumeChannel(r.Context(), "email"); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

// resolveSent records the owner's answer that an unresolved send did go out.
func (s *Server) resolveSent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	e, ok := s.findUnresolvedEntry(w, r)
	if !ok {
		return
	}
	if e.PostTargetID != 0 {
		s.resolvePostSent(w, r, e)
		return
	}
	m, err := s.d.Messages.Get(ctx, e.MessageID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.d.Guard.Confirm(ctx, e.ID, ""); err != nil {
		s.fail(w, r, err)
		return
	}
	m.Status, m.SentAt = message.StatusSent, e.IntentAt
	if err := s.d.Messages.Update(ctx, m); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

// resolveNotSent records that an unresolved send did not go out and puts it
// back in line to send or publish.
func (s *Server) resolveNotSent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	e, ok := s.findUnresolvedEntry(w, r)
	if !ok {
		return
	}
	if e.PostTargetID != 0 {
		s.resolvePostNotSent(w, r, e)
		return
	}
	m, err := s.d.Messages.Get(ctx, e.MessageID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.d.Guard.Fail(ctx, e.ID, "the owner found it was not sent"); err != nil {
		s.fail(w, r, err)
		return
	}
	slot, err := s.d.Guard.NextSlot(ctx, e.Channel, e.Action)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m.Status, m.ScheduledAt = message.StatusScheduled, slot
	if err := s.d.Messages.Update(ctx, m); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

// findUnresolvedEntry returns the unresolved ledger entry {id}, or answers
// the request itself and reports false.
func (s *Server) findUnresolvedEntry(w http.ResponseWriter, r *http.Request) (safety.LedgerEntry, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return safety.LedgerEntry{}, false
	}
	entries, err := s.d.Guard.Unresolved(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return safety.LedgerEntry{}, false
	}
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	http.NotFound(w, r)
	return safety.LedgerEntry{}, false
}

func (s *Server) renderChannels(w http.ResponseWriter, r *http.Request, test *healthResult) {
	v, err := s.channelsView(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Test = test
	v.TurnOn = v.Status == "disabled" && test != nil && test.OK
	s.render(w, r, "channels/channels", v)
}

func (s *Server) channelsView(ctx context.Context) (channelsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return channelsView{}, err
	}
	state, err := s.d.Guard.ChannelState(ctx, "email")
	if err != nil {
		return channelsView{}, err
	}
	v := channelsView{Status: state.Status, Reason: state.Reason, LastSuccess: "Never"}
	if !state.LastSuccess.IsZero() {
		v.LastSuccess = when(state.LastSuccess, now)
	}
	if err := s.addTodaysSends(ctx, &v, now); err != nil {
		return channelsView{}, err
	}
	if err := s.addBrowserChannels(ctx, &v, now); err != nil {
		return channelsView{}, err
	}
	if err := s.addSocialNetworks(ctx, &v, now); err != nil {
		return channelsView{}, err
	}
	if v.Unresolved, err = s.unresolvedRows(ctx, now); err != nil {
		return channelsView{}, err
	}
	if err := s.addProblemDays(ctx, &v, now); err != nil {
		return channelsView{}, err
	}
	return v, nil
}

// addTodaysSends counts today's email sends by action, as the guard counts
// them against the caps: begun today and not failed.
func (s *Server) addTodaysSends(ctx context.Context, v *channelsView, now time.Time) error {
	start := dayStart(now)
	rows, err := s.d.DB.QueryContext(ctx, `SELECT action, COUNT(*) FROM send_ledger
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
	v.FirstSent = sent["first_contact"]
	if v.FirstCap, v.Ramp, err = s.firstContactCap(ctx); err != nil {
		return err
	}
	for _, a := range []struct{ action, label string }{{"follow_up", "Follow-ups today"}, {"reply", "Replies today"}} {
		limit, err := s.d.Settings.CapFor(ctx, "email", a.action)
		if err != nil {
			return err
		}
		v.Today = append(v.Today, todaySends{Label: a.label, Sent: sent[a.action], Cap: limit})
	}
	return nil
}

// firstContactCap is today's email first-contact cap as safety.Guard enforces
// it and, while the ramp-up is in progress, a note saying so.
func (s *Server) firstContactCap(ctx context.Context) (int, string, error) {
	limit, ramping, err := s.d.Guard.EffectiveCap(ctx, "email", "first_contact")
	if err != nil || !ramping {
		return limit, "", err
	}
	configured, err := s.d.Settings.CapFor(ctx, "email", "first_contact")
	if err != nil {
		return 0, "", err
	}
	return limit, fmt.Sprintf("Ramping up: %d of %d per day", limit, configured), nil
}

// daysBetween is how many calendar days b is after a, in b's location.
func daysBetween(a, b time.Time) int {
	ay, am, ad := a.In(b.Location()).Date()
	by, bm, bd := b.Date()
	d := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC).Sub(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC))
	return int(d / (24 * time.Hour))
}

func (s *Server) unresolvedRows(ctx context.Context, now time.Time) ([]unresolvedRow, error) {
	entries, err := s.d.Guard.Unresolved(ctx)
	if err != nil {
		return nil, err
	}
	var out []unresolvedRow
	for _, e := range entries {
		if e.PostTargetID != 0 {
			row, err := s.unresolvedPostRow(ctx, e, now)
			if err != nil {
				return nil, err
			}
			out = append(out, row)
			continue
		}
		m, err := s.d.Messages.Get(ctx, e.MessageID)
		if err != nil {
			return nil, err
		}
		var lead string
		if err := s.d.DB.QueryRowContext(ctx, `SELECT name FROM leads WHERE id = ?`, m.LeadID).Scan(&lead); err != nil {
			return nil, fmt.Errorf("reading the name of lead %d: %w", m.LeadID, err)
		}
		if e.Channel != "" && e.Channel != "email" {
			out = append(out, unresolvedRow{
				ID: e.ID, IsBrowser: true, Network: networkName(e.Channel),
				Action: toLowerAction(e.Action), Lead: lead,
				Excerpt: postExcerpt(m.Body, 90), At: when(e.IntentAt, now),
			})
			continue
		}
		out = append(out, unresolvedRow{ID: e.ID, Lead: lead, Subject: m.Subject, StepNo: m.StepNo, At: when(e.IntentAt, now)})
	}
	return out, nil
}

func toLowerAction(action string) string {
	switch action {
	case "comment":
		return "comment"
	case "connect":
		return "connection request"
	case "message":
		return "message"
	default:
		return "action"
	}
}

// addProblemDays counts the replies classified bounce and stop on each of
// the last problemDays days, today included.
func (s *Server) addProblemDays(ctx context.Context, v *channelsView, now time.Time) error {
	start := dayStart(now).AddDate(0, 0, 1-problemDays)
	v.Bounces, v.Stops = make([]int, problemDays), make([]int, problemDays)
	for i := range problemDays {
		v.Days = append(v.Days, start.AddDate(0, 0, i).Day())
	}
	rows, err := s.d.DB.QueryContext(ctx, `SELECT classification, created_at FROM messages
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
		i := daysBetween(start, store.FromMs(atMs).In(now.Location()))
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
