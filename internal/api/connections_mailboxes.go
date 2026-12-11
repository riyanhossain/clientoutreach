package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// mailboxRow is one mailbox of the pool. Sent of Cap are its first
// contacts today against its own cap.
type mailboxRow struct {
	ID       int64       `json:"id"`
	Address  string      `json:"address"`
	Way      string      `json:"way"`
	State    string      `json:"state"`
	Tone     string      `json:"tone"`
	Note     string      `json:"note"`
	Sent     int         `json:"sent"`
	Cap      int         `json:"cap"`
	SentNote string      `json:"sent_note"`
	Paused   bool        `json:"paused"` // offers Resume, the only way out of a pause
	Password SecretState `json:"password"`
	Warning  string      `json:"warning"` // a missing SPF or DMARC record; it does not stop the mailbox
}

// mailboxCounts are a mailbox's first contacts today and its bounces and
// stop requests in the last 7 days.
type mailboxCounts struct{ sent, bounces, stops int }

// addMailboxes fills the pool's rows, the ramp note, the summary and what
// the agent can send today.
func addMailboxes(ctx context.Context, svc app.Services, v *connectionsView, oc ownerClock) error {
	mailboxes, err := svc.Pool.List(ctx)
	if err != nil {
		return err
	}
	counts, err := readMailboxCounts(ctx, svc, oc)
	if err != nil {
		return err
	}
	var ramp struct{ StartPerDay, EndPerDay, Days int }
	if err := svc.Settings.Get(ctx, "email_ramp", &ramp); err != nil {
		return err
	}
	warnings, err := senderWarnings(ctx, svc)
	if err != nil {
		return err
	}
	connected, paused, waiting := 0, 0, 0
	for _, m := range mailboxes {
		row, err := readMailboxRow(ctx, svc, oc, m, counts[m.ID], ramp.Days)
		if err != nil {
			return err
		}
		row.Warning = warnings[m.Domain]
		v.Mailboxes = append(v.Mailboxes, row)
		if row.Password.Set {
			connected++
		}
		switch row.State {
		case "Paused":
			paused++
		case "Not ready":
			waiting++
		}
	}
	v.RampNote = fmt.Sprintf("A new mailbox starts at %d new contacts a day and rises to its cap over %d days. "+
		"You can set its cap anywhere from 1 to 50.", ramp.StartPerDay, ramp.Days)
	v.Summary = connectionsSummary(v.Model.Key.Set || v.Model.Provider == "other", connected)
	v.CapNote, err = capNote(ctx, svc, connected, paused, waiting)
	return err
}

// readMailboxRow describes m: its state, which only the owner's Resume lifts
// once paused, and its first contacts today against its own cap.
func readMailboxRow(ctx context.Context, svc app.Services, oc ownerClock, m pool.Mailbox, c mailboxCounts,
	rampDays int) (mailboxRow, error) {
	limit, ramping, err := svc.Guard.MailboxCap(ctx, m.ID, "first_contact", oc.now)
	if err != nil {
		return mailboxRow{}, err
	}
	ready, why, err := svc.Pool.Ready(ctx, m.ID)
	if err != nil {
		return mailboxRow{}, err
	}
	row := mailboxRow{ID: m.ID, Address: m.Address, Way: wayName(m.Way), Sent: c.sent, Cap: limit, Tone: "neutral",
		Password: secretStateOf(svc.Secrets, secrets.Name("mailbox:"+m.Address)),
		Note:     countOf(c.bounces, "bounce", "bounces") + ", " + countOf(c.stops, "stop request", "stop requests") + " in 7 days"}
	switch {
	case m.RampStartedAt.IsZero():
		row.SentNote = "Ramp starts at first send"
	case ramping:
		row.SentNote = fmt.Sprintf("Ramp day %d of %d", int(oc.now.Sub(m.RampStartedAt)/(24*time.Hour))+1, rampDays)
	default:
		row.SentNote = "Warmed up"
	}
	switch {
	case m.Status == "paused":
		row.State, row.Tone, row.Paused = "Paused", "negative", true
		row.Note = "Paused at " + oc.when(m.PausedAt) + ": " + pauseText(m.PauseReason)
	case !row.Password.Set:
		row.State, row.Tone = "Needs its password", "warning"
		row.Note = "Enter it under Add a mailbox, with the same details."
	case !ready:
		row.State, row.Tone, row.Note = "Not ready", "warning", why
	case ramping:
		row.State = "Ramping"
	default:
		row.State, row.Tone = "Healthy", "positive"
	}
	return row, nil
}

// senderWarnings are the records CheckSender found missing, by domain. A row
// with a selector is an own_server preflight, not a sender check.
func senderWarnings(ctx context.Context, svc app.Services) (map[string]string, error) {
	domains, err := svc.Pool.Domains(ctx)
	if err != nil {
		return nil, err
	}
	warnings := map[string]string{}
	for _, d := range domains {
		if d.DKIMSelector != "" {
			continue
		}
		var missing []string
		for _, c := range d.Result.Checks {
			if !c.OK {
				missing = append(missing, c.Problem)
			}
		}
		warnings[d.Domain] = strings.Join(missing, " ")
	}
	return warnings, nil
}

// readMailboxCounts reads every mailbox's counts in one query.
func readMailboxCounts(ctx context.Context, svc app.Services, oc ownerClock) (map[int64]mailboxCounts, error) {
	start, week := oc.dayStart(), store.Ms(oc.now.AddDate(0, 0, -7))
	rows, err := svc.DB.QueryContext(ctx, `SELECT id,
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

// capNote says what the agent can send today, once a mailbox is connected:
// nothing while email is off, else the pool's cap, with the mailboxes that
// paused or wait for their domain's checks.
func capNote(ctx context.Context, svc app.Services, connected, paused, waiting int) (string, error) {
	if connected == 0 {
		return "", nil
	}
	st, err := svc.Guard.ChannelState(ctx, "email")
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
	limit, _, err := svc.Guard.EffectiveCap(ctx, "email", "first_contact")
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("This agent can send up to %d new emails today.", limit)
	if paused > 0 {
		note += " " + countOf(paused, "mailbox is", "mailboxes are") + " paused."
	}
	if waiting > 0 {
		note += " " + countOf(waiting, "mailbox waits", "mailboxes wait") + " for the domain checks below."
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

// pauseText says why a mailbox paused, in the owner's words.
func pauseText(reason string) string {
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
	case "sender_refused":
		return "its server refused to send from it, for example over a daily limit."
	case "server_unreachable":
		return "its server could not be reached three times in a row."
	}
	return reason + "."
}

// testMailbox signs in to one mailbox of the pool over IMAP with its kept
// password, sending nothing, and reads its domain's SPF and DMARC records
// again. A paused mailbox stays paused.
func testMailbox(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	m, ok := poolMailbox(w, r, svc)
	if !ok {
		return
	}
	res := testResult{OK: true, Lines: []string{"Signed in to " + m.Address + ". Nothing was sent."}}
	if h := svc.Mailbox.HealthMailbox(r.Context(), m.ID); h.Status != "ok" {
		res = testFailed("Could not sign in to " + m.Address + ": " + h.Reason + ".")
	}
	res.Lines = append(res.Lines, checkSender(r.Context(), svc, m)...)
	writeJSON(w, http.StatusOK, res)
}

// removeMailbox takes a mailbox out of the pool for good.
func removeMailbox(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	if m, ok := poolMailbox(w, r, svc); ok {
		answerDone(w, r, svc.Pool.Remove(r.Context(), m.ID))
	}
}

// resumeMailbox is the owner's Resume, the only way a paused mailbox sends
// again (invariant 16).
func resumeMailbox(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	if m, ok := poolMailbox(w, r, svc); ok {
		answerDone(w, r, svc.Pool.Resume(r.Context(), m.ID))
	}
}

// poolMailbox returns the mailbox {mid}, answering 404 for one the pool does
// not hold.
func poolMailbox(w http.ResponseWriter, r *http.Request, svc app.Services) (pool.Mailbox, bool) {
	id, ok := pathInt64(w, r, "mid")
	if !ok {
		return pool.Mailbox{}, false
	}
	m, err := svc.Pool.Get(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows) || err == nil && m.Status == "removed":
		notFound(w, "no_such_mailbox", "There is no mailbox with this ID.")
		return pool.Mailbox{}, false
	case err != nil:
		internalError(w, r, err)
		return pool.Mailbox{}, false
	}
	return m, true
}
