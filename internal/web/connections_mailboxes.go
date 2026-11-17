package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// mailboxForm is the add-a-mailbox form as typed, never its password.
type mailboxForm struct {
	settings.Mailbox
	Cap string // the daily cap as typed; "" takes the way's default
}

// mailboxRow is one mailbox of the pool on the Connections screen.
type mailboxRow struct {
	ID                      int64
	Address, Way            string
	State, StateClass, Note string
	Sent, SentNote          string
	Paused                  bool        // offers Resume, the only way out of a pause
	SignIn                  *testResult // its sign-in test, just run
}

// mailboxCounts are a mailbox's first contacts today and its bounces and
// stop requests in the last 7 days.
type mailboxCounts struct{ sent, bounces, stops int }

// fillMailboxes fills the pool's table, the add form and the summary.
func (s *Server) fillMailboxes(ctx context.Context, v *connectionsView, now time.Time, in connectionsInput) error {
	mailboxes, err := s.d.Pool.List(ctx)
	if err != nil {
		return err
	}
	counts, err := s.mailboxCounts(ctx, now)
	if err != nil {
		return err
	}
	var ramp struct{ StartPerDay, EndPerDay, Days int }
	if err := s.d.Settings.Get(ctx, "email_ramp", &ramp); err != nil {
		return err
	}
	connected, paused, waiting := 0, 0, 0
	for _, m := range mailboxes {
		row, err := s.mailboxRow(ctx, now, m, counts[m.ID], ramp.Days)
		if err != nil {
			return err
		}
		if m.ID == in.signInID {
			row.SignIn = in.signIn
		}
		v.Rows = append(v.Rows, row)
		if s.keepsPassword(m.Address) {
			connected++
		}
		switch row.State {
		case "Paused":
			paused++
		case "Not ready":
			waiting++
		}
	}
	if in.form != nil {
		v.Form = *in.form
		v.PasswordKept = in.form.Address != "" && s.keepsPassword(in.form.Address)
	}
	v.RampNote = fmt.Sprintf("A new mailbox starts at %d new contacts a day and rises to its cap over %d days. "+
		"You can set its cap anywhere from 1 to 50.", ramp.StartPerDay, ramp.Days)
	v.Summary = connectionsSummary(v.KeyState != "Not set" || v.Provider == "other", connected)
	v.CapNote, err = s.capNote(ctx, connected, paused, waiting)
	return err
}

// mailboxRow describes m: its state, which only the owner's Resume lifts
// once paused, and its first contacts today against its own cap.
func (s *Server) mailboxRow(ctx context.Context, now time.Time, m pool.Mailbox, c mailboxCounts, rampDays int) (mailboxRow, error) {
	limit, ramping, err := s.d.Guard.MailboxCap(ctx, m.ID, "first_contact", now)
	if err != nil {
		return mailboxRow{}, err
	}
	ready, why, err := s.d.Pool.Ready(ctx, m.ID)
	if err != nil {
		return mailboxRow{}, err
	}
	row := mailboxRow{ID: m.ID, Address: m.Address, Way: wayName(m.Way), Sent: fmt.Sprintf("%d of %d", c.sent, limit),
		Note: count(c.bounces, "bounce", "bounces") + ", " + count(c.stops, "stop request", "stop requests") + " in 7 days"}
	switch {
	case m.RampStartedAt.IsZero():
		row.SentNote = "Ramp starts at first send"
	case ramping:
		row.SentNote = fmt.Sprintf("Ramp day %d of %d", int(now.Sub(m.RampStartedAt)/(24*time.Hour))+1, rampDays)
	default:
		row.SentNote = "Warmed up"
	}
	switch {
	case m.Status == "paused":
		row.State, row.StateClass, row.Paused = "Paused", "neg", true
		row.Note = "Paused at " + when(m.PausedAt, now) + ": " + pauseWords(m.PauseReason)
	case !s.keepsPassword(m.Address):
		row.State, row.StateClass = "Needs its password", "warn"
		row.Note = "Enter it under Add a mailbox, with the same details."
	case !ready:
		row.State, row.StateClass, row.Note = "Not ready", "warn", why
	case ramping:
		row.State = "Ramping"
	default:
		row.State, row.StateClass = "Healthy", "pos"
	}
	return row, nil
}

// mailboxCounts reads every mailbox's counts in one query.
func (s *Server) mailboxCounts(ctx context.Context, now time.Time) (map[int64]mailboxCounts, error) {
	start, week := dayStart(now), store.Ms(now.AddDate(0, 0, -7))
	rows, err := s.d.DB.QueryContext(ctx, `SELECT id,
		(SELECT COUNT(*) FROM send_ledger WHERE mailbox_id = mailboxes.id AND action = 'first_contact'
			AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL),
		(SELECT COUNT(*) FROM mailbox_events WHERE mailbox_id = mailboxes.id AND kind = 'bounce' AND at >= ?),
		(SELECT COUNT(*) FROM mailbox_events WHERE mailbox_id = mailboxes.id AND kind = 'stop' AND at >= ?)
		FROM mailboxes WHERE status != 'removed'`, store.Ms(start), store.Ms(start.AddDate(0, 0, 1)), week, week)
	if err != nil {
		return nil, fmt.Errorf("counting each mailbox's sends and problems: %w", err)
	}
	defer rows.Close()
	counts := map[int64]mailboxCounts{}
	for rows.Next() {
		var id int64
		var c mailboxCounts
		if err := rows.Scan(&id, &c.sent, &c.bounces, &c.stops); err != nil {
			return nil, fmt.Errorf("counting each mailbox's sends and problems: %w", err)
		}
		counts[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting each mailbox's sends and problems: %w", err)
	}
	return counts, nil
}

// capNote says what the bot can send today, once a mailbox is connected:
// nothing while email is off, else the pool's cap, with the mailboxes that
// paused or wait for their domain's checks.
func (s *Server) capNote(ctx context.Context, connected, paused, waiting int) (string, error) {
	if connected == 0 {
		return "", nil
	}
	st, err := s.d.Guard.ChannelState(ctx, "email")
	if err != nil {
		return "", err
	}
	switch st.Status {
	case "ok":
	case "stopped":
		return "Email is stopped. See why under Channels.", nil
	default:
		return "Email is off: turn it on under Channels.", nil
	}
	limit, _, err := s.d.Guard.EffectiveCap(ctx, "email", "first_contact")
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("This bot can send up to %d new emails today.", limit)
	if paused > 0 {
		note += " " + count(paused, "mailbox is", "mailboxes are") + " paused."
	}
	if waiting > 0 {
		note += " " + count(waiting, "mailbox waits", "mailboxes wait") + " for the domain checks below."
	}
	return note, nil
}

func wayName(way string) string {
	switch way {
	case "gmail":
		return "Gmail or Google Workspace"
	case "own_server":
		return "Your own mail server"
	}
	return "Any other mailbox"
}

// pauseWords says why a mailbox paused, in the owner's words.
func pauseWords(reason string) string {
	switch reason {
	case "bounces":
		return "too many of its sends bounced."
	case "stop_requests":
		return "too many people asked it to stop."
	case "refused":
		return "a receiving server refused its mail as spam."
	case "server_refused":
		return "a refusal named your mail server."
	case "blocklisted":
		return "your mail server is on a public blocklist."
	case "login_rejected":
		return "its server refused its password. Enter the new one under Add a mailbox, then resume."
	}
	return reason + "."
}

// testSavedMailbox signs in to one mailbox of the pool over IMAP with its
// kept password, sending nothing. A paused mailbox stays paused.
func (s *Server) testSavedMailbox(w http.ResponseWriter, r *http.Request) {
	m, ok := s.poolMailbox(w, r)
	if !ok {
		return
	}
	h := s.d.Mailbox.HealthMailbox(r.Context(), m.ID)
	res := testResult{OK: h.Status == "ok", Lines: []string{"Signed in to " + m.Address + ". Nothing was sent."}}
	if !res.OK {
		res.Lines = []string{"Could not sign in to " + m.Address + ": " + h.Reason + "."}
	}
	s.renderConnections(w, r, connectionsInput{signInID: m.ID, signIn: &res})
}

// removeMailbox takes a mailbox out of the pool for good.
func (s *Server) removeMailbox(w http.ResponseWriter, r *http.Request) {
	m, ok := s.poolMailbox(w, r)
	if !ok {
		return
	}
	s.keep(w, r, s.d.Pool.Remove(r.Context(), m.ID))
}

// resumeMailbox is the owner's Resume, the only way a paused mailbox sends
// again (invariant 16).
func (s *Server) resumeMailbox(w http.ResponseWriter, r *http.Request) {
	m, ok := s.poolMailbox(w, r)
	if !ok {
		return
	}
	s.keep(w, r, s.d.Pool.Resume(r.Context(), m.ID))
}

// poolMailbox returns the mailbox the path names, answering 404 for one the
// pool does not hold.
func (s *Server) poolMailbox(w http.ResponseWriter, r *http.Request) (pool.Mailbox, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return pool.Mailbox{}, false
	}
	m, err := s.d.Pool.Get(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows) || err == nil && m.Status == "removed":
		http.NotFound(w, r)
		return pool.Mailbox{}, false
	case err != nil:
		s.fail(w, r, err)
		return pool.Mailbox{}, false
	}
	return m, true
}
