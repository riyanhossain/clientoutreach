package web

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// connectionsInput is what the last POST asked for and what it found. It
// never holds a key or a password, so the page cannot show one.
type connectionsInput struct {
	baseURL                string // as typed; "" shows the saved one
	form                   *mailboxForm
	modelTest, mailboxTest *testResult
	signInID               int64 // the mailbox whose sign-in was just tested
	signIn                 *testResult
	server                 *settings.MailServer // as typed, when it was refused
	serverTest             *testResult
	domain, testTo         string // the domain just acted on, and the test's address as typed
	domainResult           *testResult
	publishing             *publishingInput // the Publishing panel's form, when it was posted
}

// connectionsView is the Connections screen.
type connectionsView struct {
	Summary, CapNote  string
	Provider, BaseURL string // Provider is "openrouter" or "other"
	KeyState          string // "Set on 17 Nov", "Set in the secrets file" or "Not set"
	ModelNote         string
	ModelTest         *testResult
	Rows              []mailboxRow
	RampNote          string
	Form              mailboxForm // the add form, never its password
	PasswordKept      bool
	MailboxTest       *testResult
	Server            settings.MailServer
	ServerTest        *testResult
	Domains           []domainPanel
	Publishing        publishingPanel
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

// saveMailbox tests the add form and, unless its Test button sent it, keeps
// it once the test passes: a new address joins the pool, and one already in
// it gets the new password.
func (s *Server) saveMailbox(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	f := r.PostForm
	typed := mailboxForm{Cap: strings.TrimSpace(f.Get("cap")), Mailbox: settings.Mailbox{Way: f.Get("way"),
		Address: strings.TrimSpace(f.Get("address")), Login: strings.TrimSpace(f.Get("login")),
		IMAPAddr: strings.TrimSpace(f.Get("imap_addr")), SMTPAddr: strings.TrimSpace(f.Get("smtp_addr"))}}
	in := connectionsInput{form: &typed}
	c := mailboxConnection{Password: f.Get("password"), Mailbox: typed.Mailbox}
	if typed.Cap != "" {
		n, err := strconv.Atoi(typed.Cap)
		if err != nil || n < 1 || n > 50 {
			in.mailboxTest = failed("A mailbox sends between 1 and 50 new contacts a day.")
			s.renderConnections(w, r, in)
			return
		}
		c.CapPerDay = n
	}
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

func (s *Server) renderConnections(w http.ResponseWriter, r *http.Request, in connectionsInput) {
	ctx := r.Context()
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := connectionsView{ModelTest: in.modelTest, MailboxTest: in.mailboxTest, ServerTest: in.serverTest,
		KeyState: s.keyState(now), Form: mailboxForm{Mailbox: settings.Mailbox{Way: "gmail"}}}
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
	if err := s.fillMailboxes(ctx, &v, now, in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.fillPreflight(ctx, &v, now, in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.fillPublishing(ctx, &v, now, in.publishing); err != nil {
		s.fail(w, r, err)
		return
	}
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

// connectionsSummary says what is connected: the model, and how many
// mailboxes keep a password.
func connectionsSummary(model bool, mailboxes int) string {
	switch {
	case model && mailboxes > 0:
		return "The model and " + count(mailboxes, "mailbox", "mailboxes") + " are connected."
	case model:
		return "The model is connected. No mailbox yet."
	case mailboxes == 1:
		return "1 mailbox is connected. The model is not."
	case mailboxes > 1:
		return count(mailboxes, "mailbox", "mailboxes") + " are connected. The model is not."
	}
	return "Nothing is connected yet."
}

// count is n with the noun that fits it, such as "1 mailbox" or "3 mailboxes".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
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
