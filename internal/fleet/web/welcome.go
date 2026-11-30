package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// The first run (PRD-v2 §12.2): the rules, the job, a model, a way to send,
// and what happens next. Which steps are done is read from the bot's
// summary (Summary.Setup), never kept here. A key or password typed here is
// passed to the bot in the same request and is never put in a page, a log
// line or an address.

const (
	welcomeSteps = 5
	// openRouterURL is the default provider's address.
	openRouterURL = "https://openrouter.ai/api/v1"
	// unreachable stands for every failed connection call: the call's own
	// error names the container and the transport, so it goes to the log only.
	unreachable = "Could not reach the bot. It may still be starting; try again in a moment."
)

func stepTitles() []string {
	return []string{"The rules every bot follows", "Describe the job", "Connect a model", "Connect a way to send", "Read the proposed strategy"}
}

func rules() []string {
	return []string{
		"Every email says who it is from and how to stop it.",
		"Anyone who says stop is never contacted again, by any bot.",
		"Daily caps and each country's rule are built in.",
		"Nothing is sent until you approve it.",
	}
}

type welcomeView struct {
	Title            string
	Step, Slot       int
	Steps            []welcomeStep
	Rules            []string
	Back, Next       string // the previous and next steps' addresses; Next is also "Skip for now"
	Bot              botRow // the bot being set up; empty before step 2 creates it
	Budget           string
	Job              newBotView
	Model            modelStep
	Mailbox          mailboxStep
	Result           *stepResult // what a connection call found
	Problem          string      // what is wrong with the form, before any call
	Model3, Mailbox4 string      // the addresses of steps 3 and 4, for the last step
}

type welcomeStep struct {
	N           int
	Title, Href string
	Done, Now   bool
}

type stepResult struct {
	OK   bool
	Text string
}

// modelStep is step 3's form as the owner filled it; the key is never kept.
type modelStep struct{ Provider, BaseURL, Sort, Write string }

// mailboxStep is step 4's form as the owner filled it; the password is never kept.
type mailboxStep struct {
	settings.Mailbox
	Ways []wayOption
}

type wayOption struct {
	Title, Note, Needs, Href string
	Chosen, Later            bool
}

// stepHref is the address of step n for the bot in slot, 0 before it exists.
// Steps 3 to 5 need a bot; once it exists, its job is on its own page.
func stepHref(slot, n int) string {
	switch {
	case slot == 0 && n > 2:
		return "/welcome?step=2"
	case slot == 0:
		return fmt.Sprintf("/welcome?step=%d", n)
	case n == 2:
		return fmt.Sprintf("/bots/%d", slot)
	}
	return fmt.Sprintf("/welcome?slot=%d&step=%d", slot, n)
}

// finishHref is where "Finish setting up" leads a bot that lacks a
// connection, or "" when it has both.
func finishHref(slot int, model, sender bool) string {
	switch {
	case !model:
		return stepHref(slot, 3)
	case !sender:
		return stepHref(slot, 4)
	}
	return ""
}

// welcomeOf is step of the first run for the bot in slot (0 for none yet).
// A step out of range is the first one still to do. It is false when slot
// names no bot.
func welcomeOf(p page, slot, step int) (welcomeView, bool) {
	v := welcomeView{Title: "Set up your first bot", Slot: slot, Rules: rules()}
	if slot != 0 {
		i := slices.IndexFunc(p.rows, func(r botRow) bool { return r.Slot == slot })
		if i < 0 {
			return v, false
		}
		v.Bot, v.Budget = p.rows[i], money(p.rows[i].BudgetMicros)
		if len(p.rows) > 1 {
			v.Title = "Set up " + v.Bot.Name
		}
	}
	if step < 1 || step > welcomeSteps {
		switch {
		case slot == 0:
			step = 1
		case !v.Bot.HasModel:
			step = 3
		case !v.Bot.HasSender:
			step = 4
		default:
			step = 5
		}
	}
	v.Step = step
	done := []bool{slot != 0, slot != 0, v.Bot.HasModel, v.Bot.HasSender, false}
	for i, title := range stepTitles() {
		v.Steps = append(v.Steps, welcomeStep{N: i + 1, Title: title, Href: stepHref(slot, i+1), Done: done[i], Now: i+1 == step})
	}
	back, next := step-1, step+1
	if slot != 0 && back == 2 {
		back = 1
	}
	if slot != 0 && next == 2 {
		next = 3
	}
	v.Back, v.Next = stepHref(slot, back), stepHref(slot, next)
	v.Model3, v.Mailbox4 = stepHref(slot, 3), stepHref(slot, 4)
	return v, true
}

func (s *server) welcomePage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	slot, _ := strconv.Atoi(q.Get("slot"))
	step, _ := strconv.Atoi(q.Get("step"))
	v, ok := welcomeOf(p, slot, step)
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch {
	case slot != 0 && v.Step == 2, slot == 0 && v.Step > 2:
		http.Redirect(w, r, v.Next, http.StatusSeeOther)
		return
	}
	switch v.Step {
	case 2:
		v.Job = newBotViewOf(p, formFor(q.Get("start")), nil, "/welcome?step=2&")
	case 3:
		v.Model = modelStep{Provider: "openrouter"}
	case 4:
		v.Mailbox = mailboxStepOf(slot, settings.Mailbox{Way: q.Get("way")})
	}
	s.renderWelcome(w, r, p, v)
}

func (s *server) welcomeStep(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("step") {
	case "2":
		s.create(w, r, s.renderJobStep, func(slot int) string { return stepHref(slot, 3) })
	case "3":
		s.connectModel(w, r)
	case "4":
		s.connectMailbox(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *server) renderJobStep(w http.ResponseWriter, r *http.Request, p page, f newBotForm, errs map[string]string) {
	v, _ := welcomeOf(p, 0, 2)
	v.Job = newBotViewOf(p, f, errs, "/welcome?step=2&")
	s.renderWelcome(w, r, p, v)
}

// renderWelcome draws the first run inside the fleet's frame. The pattern
// picks templates/welcome/welcome.html and the New bot form it shares,
// templates/newbot/form.html.
func (s *server) renderWelcome(w http.ResponseWriter, r *http.Request, p page, v welcomeView) {
	s.render(w, r, p, "fleet", "*/[fw]*", v)
}

// postedStep reads a posted step's form and the bot it names.
func (s *server) postedStep(w http.ResponseWriter, r *http.Request, step int) (page, welcomeView, bool) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return page{}, welcomeView{}, false
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return page{}, welcomeView{}, false
	}
	slot, _ := strconv.Atoi(r.PostForm.Get("slot"))
	v, ok := welcomeOf(p, slot, step)
	if !ok || slot == 0 {
		http.NotFound(w, r)
		return page{}, welcomeView{}, false
	}
	return p, v, true
}

func (s *server) connectModel(w http.ResponseWriter, r *http.Request) {
	p, v, ok := s.postedStep(w, r, 3)
	if !ok {
		return
	}
	get := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
	v.Model = modelStep{Provider: get("provider"), BaseURL: get("base_url"), Sort: get("model_sort"), Write: get("model_write")}
	c := fleetapp.ModelConnection{BaseURL: openRouterURL, Key: get("key"), Test: get("test") != "",
		Models: map[string]string{"score": v.Model.Sort, "classify": v.Model.Sort, "extract": v.Model.Sort,
			"draft": v.Model.Write, "reply": v.Model.Write, "review": v.Model.Write, "plan": v.Model.Write}}
	if v.Model.Provider != "openrouter" {
		c.BaseURL = v.Model.BaseURL
	}
	if v.Problem = checkModelStep(v.Model, c.Key); v.Problem != "" {
		s.renderWelcome(w, r, p, v)
		return
	}
	res, err := s.app.ConnectModel(r.Context(), v.Slot, c)
	s.connected(w, r, p, v, "connecting a model", "key", res, err, c.Test)
}

// checkModelStep says what step 3's form lacks, or "".
func checkModelStep(m modelStep, key string) string {
	switch {
	case m.Provider == "openrouter" && key == "":
		return "Paste the key from your provider."
	case m.Provider != "openrouter" && !webAddress(m.BaseURL):
		return "Enter the provider's address, starting with https:// or http://."
	case m.Sort == "" || m.Write == "":
		return "Name a model for sorting and scoring, and one for planning and writing."
	}
	return ""
}

func webAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func (s *server) connectMailbox(w http.ResponseWriter, r *http.Request) {
	p, v, ok := s.postedStep(w, r, 4)
	if !ok {
		return
	}
	get := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
	v.Mailbox = mailboxStepOf(v.Slot, settings.Mailbox{Way: get("way"), Address: get("address"), Login: get("login"),
		IMAPAddr: get("imap_addr"), SMTPAddr: get("smtp_addr")})
	m := v.Mailbox.Mailbox
	c := fleetapp.MailboxConnection{Way: m.Way, Address: m.Address, Login: m.Login, Password: r.PostForm.Get("password"),
		IMAPAddr: m.IMAPAddr, SMTPAddr: m.SMTPAddr, Test: get("test") != ""}
	if m.Way == "gmail" {
		// Google's servers are fixed and its login is the address, so the form does not ask.
		m.Login, m.IMAPAddr, m.SMTPAddr = m.Address, "imap.gmail.com:993", "smtp.gmail.com:587"
	}
	if err := m.Validate(); err != nil {
		v.Problem = err.Error()
	} else if strings.TrimSpace(c.Password) == "" {
		v.Problem = "Enter the password."
	}
	if v.Problem != "" {
		s.renderWelcome(w, r, p, v)
		return
	}
	res, err := s.app.ConnectMailbox(r.Context(), v.Slot, c)
	s.connected(w, r, p, v, "connecting a mailbox", "password", res, err, c.Test)
}

// mailboxStepOf is step 4 with m's fields and the three ways to send, m.Way
// chosen; Gmail unless the owner chose another mailbox.
func mailboxStepOf(slot int, m settings.Mailbox) mailboxStep {
	if m.Way != "other" {
		m.Way = "gmail"
	}
	way := func(value string) string { return stepHref(slot, 4) + "&way=" + value }
	return mailboxStep{Mailbox: m, Ways: []wayOption{
		{Title: "Gmail or Google Workspace", Note: "Works in two minutes. About 20 to 30 new contacts a day; Google may suspend a mailbox used for more.",
			Needs: "Needs an app password", Href: way("gmail"), Chosen: m.Way == "gmail"},
		{Title: "Another mailbox", Note: "Business email you already have elsewhere. The same daily cap applies.",
			Needs: "Needs its IMAP and SMTP details", Href: way("other"), Chosen: m.Way == "other"},
		{Title: "Your own mail server", Note: "For volume: about 30 a day per mailbox, across many.",
			Needs: "Arrives in a later release", Later: true},
	}}
}

// connected answers a connection call: on to the next step once the
// connection is kept, otherwise the step again with what happened and the
// secret field empty. secret names what the owner must paste again.
func (s *server) connected(w http.ResponseWriter, r *http.Request, p page, v welcomeView,
	what, secret string, res fleetapp.ConnectResult, err error, testOnly bool) {
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), what, "slot", v.Slot, "err", err)
		v.Result = &stepResult{Text: unreachable}
	case res.OK && !testOnly:
		http.Redirect(w, r, v.Next, http.StatusSeeOther)
		return
	case res.OK:
		v.Result = &stepResult{OK: true, Text: res.Detail + " Nothing is kept yet: paste the " + secret + " again and choose Continue."}
	case res.Detail == "":
		v.Result = &stepResult{Text: "The bot could not use these details. Check each field and try again."}
	default:
		v.Result = &stepResult{Text: res.Detail}
	}
	s.renderWelcome(w, r, p, v)
}
