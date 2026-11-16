package web

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// connectionsInput is what the last POST asked for and what its test found.
// It never holds a key or a password, so the page cannot show one.
type connectionsInput struct {
	baseURL                           string // as typed; "" shows the saved one
	mailbox                           *settings.Mailbox
	modelTest, mailboxTest, savedTest *testResult
}

// connectionsView is the Connections screen.
type connectionsView struct {
	Summary, CapNote  string
	Provider, BaseURL string // Provider is "openrouter" or "other"
	KeyState          string // "Set on 17 Nov", "Set in the secrets file" or "Not set"
	ModelNote         string
	ModelTest         *testResult
	Row               *mailboxRow // nil until a mailbox is set up
	SavedTest         *testResult
	RampNote          string
	Form              settings.Mailbox // the mailbox form, never its password
	PasswordKept      bool
	MailboxTest       *testResult
}

type mailboxRow struct {
	Address, Way, State, StateClass, Sent, Checked string
}

func (s *Server) connectionsPage(w http.ResponseWriter, r *http.Request) {
	s.renderConnections(w, r, connectionsInput{})
}

func (s *Server) saveModel(w http.ResponseWriter, r *http.Request) { s.postModel(w, r, false) }
func (s *Server) testModel(w http.ResponseWriter, r *http.Request) { s.postModel(w, r, true) }

// postModel tests the model form and, unless testOnly, keeps it once the
// test passes. A failure shows the form again without the key.
func (s *Server) postModel(w http.ResponseWriter, r *http.Request, testOnly bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	c := modelConnection{BaseURL: openRouterURL, Key: strings.TrimSpace(r.PostForm.Get("key"))}
	if r.PostForm.Get("provider") == "other" {
		c.BaseURL = r.PostForm.Get("base_url")
	}
	in := connectionsInput{baseURL: c.BaseURL}
	if problem := checkModel(&c); problem != "" {
		in.modelTest = failed(problem)
		s.renderConnections(w, r, in)
		return
	}
	res, err := s.testModelConnection(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in.modelTest = &res
	if res.OK && !testOnly {
		s.keep(w, r, s.storeModel(r.Context(), c))
		return
	}
	s.renderConnections(w, r, in)
}

// saveMailbox tests the mailbox form and, unless its Test button sent it,
// keeps it once the test passes.
func (s *Server) saveMailbox(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	f := r.PostForm
	c := mailboxConnection{Password: f.Get("password"), Mailbox: settings.Mailbox{Way: f.Get("way"),
		Address: strings.TrimSpace(f.Get("address")), Login: strings.TrimSpace(f.Get("login")),
		IMAPAddr: strings.TrimSpace(f.Get("imap_addr")), SMTPAddr: strings.TrimSpace(f.Get("smtp_addr"))}}
	typed := c.Mailbox
	in := connectionsInput{mailbox: &typed}
	problem, err := s.checkMailbox(r.Context(), &c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if problem != "" {
		in.mailboxTest = failed(problem)
		s.renderConnections(w, r, in)
		return
	}
	res := s.testMailboxConnection(r.Context(), c)
	in.mailboxTest = &res
	if res.OK && f.Get("test") == "" {
		s.keep(w, r, s.storeMailbox(r.Context(), c))
		return
	}
	s.renderConnections(w, r, in)
}

// keep answers a save: back to the page, with nothing in the URL, unless
// storing failed.
func (s *Server) keep(w http.ResponseWriter, r *http.Request, stored error) {
	if stored != nil {
		s.fail(w, r, stored)
		return
	}
	http.Redirect(w, r, "/settings/connections", http.StatusSeeOther)
}

// testSavedMailbox signs in to the bot's mailbox with its kept password. A
// bot has one mailbox, number 1, until the sending pool (R3).
func (s *Server) testSavedMailbox(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") != "1" {
		http.NotFound(w, r)
		return
	}
	m, err := s.currentMailbox(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := connectionsInput{savedTest: failed("No mailbox is set up yet. Set one up below.")}
	if m.Address != "" {
		res := s.testMailboxConnection(r.Context(), mailboxConnection{Mailbox: m})
		in.savedTest = &res
	}
	s.renderConnections(w, r, in)
}

// currentMailbox is the mailbox the bot uses: the one set on screen, else
// version 1's secrets file's.
func (s *Server) currentMailbox(ctx context.Context) (settings.Mailbox, error) {
	var m settings.Mailbox
	if err := s.d.Settings.Get(ctx, "mailbox", &m); err != nil || m.Address != "" {
		return m, err
	}
	f := s.d.SecretsFile
	if f.EmailAddress == "" {
		return m, nil
	}
	way := "other"
	if f.IMAPAddr == "imap.gmail.com:993" {
		way = "gmail"
	}
	return settings.Mailbox{Way: way, Address: f.EmailAddress, Login: f.EmailLogin, IMAPAddr: f.IMAPAddr, SMTPAddr: f.SMTPAddr}, nil
}

func (s *Server) renderConnections(w http.ResponseWriter, r *http.Request, in connectionsInput) {
	ctx := r.Context()
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.currentMailbox(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := connectionsView{ModelTest: in.modelTest, MailboxTest: in.mailboxTest, SavedTest: in.savedTest,
		KeyState: s.keyState(now), Form: settings.Mailbox{Way: "gmail"}}
	if err := s.d.Settings.Get(ctx, "llm_base_url", &v.BaseURL); err != nil {
		s.fail(w, r, err)
		return
	}
	v.Provider, v.BaseURL = "other", cmpOr(in.baseURL, v.BaseURL)
	if v.BaseURL == openRouterURL {
		v.Provider, v.BaseURL = "openrouter", ""
	}
	if v.ModelNote, err = s.modelNote(ctx, now); err != nil {
		s.fail(w, r, err)
		return
	}
	var capNow int
	if v.Row, capNow, err = s.mailboxRow(ctx, now, m); err != nil {
		s.fail(w, r, err)
		return
	}
	switch {
	case in.mailbox != nil:
		v.Form = *in.mailbox
	case m.Address != "":
		v.Form = m
	}
	v.PasswordKept = v.Form.Address != "" && s.keepsPassword(v.Form.Address)
	var ramp struct{ StartPerDay, EndPerDay, Days int }
	if err := s.d.Settings.Get(ctx, "email_ramp", &ramp); err != nil {
		s.fail(w, r, err)
		return
	}
	v.RampNote = fmt.Sprintf("Starts at %d new contacts a day and rises to %d over %d days.", ramp.StartPerDay, ramp.EndPerDay, ramp.Days)
	v.Summary, v.CapNote = connectionsSummary(v.KeyState != "Not set" || v.Provider == "other",
		m.Address != "" && s.keepsPassword(m.Address), capNow)
	s.render(w, r, "settings/connections", v)
}

// keyState says whether a model key is kept and where, never what it is.
func (s *Server) keyState(now time.Time) string {
	if at := s.d.Secrets.SetAt("model_key"); !at.IsZero() {
		return "Set on " + at.In(now.Location()).Format("2 Jan")
	}
	if s.d.SecretsFile.OpenRouterAPIKey != "" {
		return "Set in the secrets file"
	}
	return "Not set"
}

func connectionsSummary(model, mailbox bool, capNow int) (summary, capNote string) {
	if mailbox {
		capNote = fmt.Sprintf("This bot can send up to %d new emails today.", capNow)
	}
	switch {
	case model && mailbox:
		return "The model and 1 mailbox are connected.", capNote
	case model:
		return "The model is connected. No mailbox yet.", ""
	case mailbox:
		return "1 mailbox is connected. The model is not.", capNote
	}
	return "Nothing is connected yet.", ""
}

// modelNote says when the model last answered and what today has cost.
func (s *Server) modelNote(ctx context.Context, now time.Time) (string, error) {
	var last sql.NullInt64
	if err := s.d.DB.QueryRowContext(ctx, `SELECT MAX(at) FROM llm_calls WHERE status = 'ok'`).Scan(&last); err != nil {
		return "", fmt.Errorf("reading the last model answer: %w", err)
	}
	spent, err := llm.SpendSince(ctx, s.d.DB, dayStart(now))
	if err != nil {
		return "", err
	}
	budget, err := s.d.Settings.DailyBudgetMicros(ctx)
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("%s spent today of %s.", dollars(spent), dollars(budget))
	if last.Valid {
		at := store.FromMs(last.Int64)
		said := when(at, now)
		if sameDay(at.In(now.Location()), now) {
			said = "today at " + said
		}
		note = "Last answered " + said + ". " + note
	}
	return note, nil
}

// mailboxRow describes m, the bot's mailbox, and returns today's cap for
// new contacts. It is nil while no mailbox is set up.
func (s *Server) mailboxRow(ctx context.Context, now time.Time, m settings.Mailbox) (*mailboxRow, int, error) {
	if m.Address == "" {
		return nil, 0, nil
	}
	var today channelsView
	if err := s.addTodaysSends(ctx, &today, now); err != nil {
		return nil, 0, err
	}
	st, err := s.d.Guard.ChannelState(ctx, "email")
	if err != nil {
		return nil, 0, err
	}
	row := &mailboxRow{Address: m.Address, Way: "Another mailbox", Checked: "Not yet",
		Sent: fmt.Sprintf("%d of %d", today.FirstSent, today.FirstCap)}
	if m.Way == "gmail" {
		row.Way = "Gmail"
	}
	if !st.LastSuccess.IsZero() {
		row.Checked = when(st.LastSuccess, now)
	}
	switch {
	case !s.keepsPassword(m.Address):
		row.State, row.StateClass = "Needs its password", "warn"
	case st.Status == "ok" && today.Ramp != "":
		row.State, row.StateClass = today.Ramp, ""
	case st.Status == "ok":
		row.State, row.StateClass = "Sending", "pos"
	case st.Status == "stopped":
		row.State, row.StateClass = "Stopped", "neg"
	default:
		row.State = "Off: turn it on under Channels"
	}
	return row, today.FirstCap, nil
}
