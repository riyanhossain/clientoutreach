package web_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const typedKey = "sk-or-v1-typed-in-the-test"

func modelForm() url.Values {
	return url.Values{"slot": {"1"}, "provider": {"openrouter"}, "key": {typedKey},
		"model_sort": {"example/small"}, "model_write": {"example/large"}}
}

func mailboxForm() url.Values {
	return url.Values{"slot": {"1"}, "way": {"other"}, "address": {"owner@example.com"}, "login": {"owner"},
		"password": {"typed-password"}, "imap_addr": {"imap.example.com:993"}, "smtp_addr": {"smtp.example.com:587"}}
}

// stepOf returns the step list's entry for title.
func stepOf(t *testing.T, page, title string) string {
	t.Helper()
	i := strings.Index(page, title)
	if i < 0 {
		t.Fatalf("the step list has no %q", title)
	}
	start := strings.LastIndex(page[:i], "<a ")
	end := strings.Index(page[i:], "</a>")
	return page[start : i+end]
}

func TestWelcomeStartsWithTheRules(t *testing.T) {
	h := newHarness(t)

	page := h.get(t, "/welcome")

	for _, want := range []string{
		"<h1>Set up your first bot</h1>", "<b>Step 1 of 5.</b>",
		"Every email says who it is from and how to stop it.",
		"Anyone who says stop is never contacted again, by any bot.",
		"Daily caps and each country&#39;s rule are built in.",
		"Nothing is sent until you approve it.",
		"These rules cannot be switched off.",
		`href="/welcome?step=2"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("step 1 lacks %q", want)
		}
	}
	if strings.Contains(page, "<input") || strings.Contains(page, "checkbox") {
		t.Error("step 1 offers a switch beside the rules")
	}
}

func TestWelcomeJobStepCreatesTheBotAndGoesToTheModel(t *testing.T) {
	h := newHarness(t)
	form := newBotForm()
	form.Set("start", "freelancer")
	form["answer"] = []string{"Brand identities for clinics.", "Clinic owners.", "Austin, Texas.", "", ""}

	resp := h.post(t, "/welcome/2", form, h.srv.URL)

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/welcome?slot=1&step=3" {
		t.Fatalf("answer = %d to %q, want 303 to step 3", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(h.app.created) != 1 || !strings.Contains(h.app.created[0].Brief, "Who hires you: Clinic owners.") {
		t.Errorf("CreateBot got %+v", h.app.created)
	}
}

func TestWelcomeModelStepPassesTheConnectionAndMovesOn(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", nil))
	h.app.answer = fleetapp.ConnectResult{OK: true, Detail: "Both models answered."}

	resp := h.post(t, "/welcome/3", modelForm(), h.srv.URL)

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/welcome?slot=1&step=4" {
		t.Fatalf("answer = %d to %q, want 303 to step 4", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(h.app.models) != 1 {
		t.Fatalf("ConnectModel calls = %d, want 1", len(h.app.models))
	}
	c := h.app.models[0]
	want := map[string]string{"score": "example/small", "classify": "example/small", "extract": "example/small",
		"draft": "example/large", "reply": "example/large", "review": "example/large", "plan": "example/large"}
	if c.BaseURL != "https://openrouter.ai/api/v1" || c.Key != typedKey || c.Test || len(c.Models) != len(want) {
		t.Errorf("ConnectModel got %+v", c)
	}
	for task, model := range want {
		if c.Models[task] != model {
			t.Errorf("model for %s = %q, want %q", task, c.Models[task], model)
		}
	}
}

func TestWelcomeTestOnlyStaysOnTheStepAndSaysSo(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", nil))
	h.app.answer = fleetapp.ConnectResult{OK: true, Detail: "Signed in. Nothing was sent."}
	form := mailboxForm()
	form.Set("test", "1")

	resp := h.post(t, "/welcome/4", form, h.srv.URL)

	page := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Signed in. Nothing was sent.") {
		t.Fatalf("a passing test answered %d without its result:\n%s", resp.StatusCode, page)
	}
	if len(h.app.mailboxes) != 1 || !h.app.mailboxes[0].Test || h.app.mailboxes[0].IMAPAddr != "imap.example.com:993" {
		t.Errorf("ConnectMailbox got %+v, want one test", h.app.mailboxes)
	}
	if strings.Contains(page, "typed-password") {
		t.Error("the page shows the password back")
	}
}

func TestSkippedStepsShowAsNotDoneFromSummary(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", func(s *fleetclient.Summary) { s.Setup.Model = true }))

	page := h.get(t, "/welcome?slot=1&step=5")

	for _, done := range []string{"The rules every bot follows", "Describe the job", "Connect a model"} {
		if !strings.Contains(stepOf(t, page, done), "Done") {
			t.Errorf("%q is not shown as done", done)
		}
	}
	if strings.Contains(stepOf(t, page, "Connect a way to send"), "Done") {
		t.Error("the skipped mailbox step is shown as done")
	}
	if step4 := h.get(t, "/welcome?slot=1&step=4"); !strings.Contains(step4, `href="/welcome?slot=1&amp;step=5">Skip for now`) {
		t.Error("the mailbox step cannot be skipped")
	}
	if step3 := h.get(t, "/welcome?slot=1&step=3"); !strings.Contains(step3, `href="/welcome?slot=1&amp;step=4">Skip for now`) {
		t.Error("the model step cannot be skipped")
	}
	if first := h.get(t, "/welcome?slot=1"); !strings.Contains(first, "<b>Step 4 of 5.</b>") {
		t.Error("the first run for a bot does not open on the step it is missing")
	}
}

func TestFailedConnectionShowsPlainErrorAndKeepsOtherFields(t *testing.T) {
	tests := []struct {
		name      string
		answer    fleetapp.ConnectResult
		err       error
		path      string
		form      url.Values
		message   string
		kept      []string
		secretFld string
	}{
		{"model refused", fleetapp.ConnectResult{Detail: "That key was refused. Check it was copied whole."}, nil,
			"/welcome/3", modelForm(), "That key was refused. Check it was copied whole.",
			[]string{`value="example/small"`, `value="example/large"`}, `name="key"`},
		{"bot unreachable", fleetapp.ConnectResult{}, errors.New("bot-1 /fleet/v1/connections/mailbox: dial tcp: connection refused"),
			"/welcome/4", mailboxForm(), "Could not reach the bot. It may still be starting; try again in a moment.",
			[]string{`value="owner@example.com"`, `value="owner"`, `value="imap.example.com:993"`, `value="smtp.example.com:587"`},
			`name="password"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, live(1, "Clients for the studio", nil))
			h.app.answer, h.app.connErr = tt.answer, tt.err

			resp := h.post(t, tt.path, tt.form, h.srv.URL)

			page := readBody(t, resp)
			if resp.StatusCode != http.StatusOK || !strings.Contains(page, tt.message) {
				t.Fatalf("answer %d lacks %q:\n%s", resp.StatusCode, tt.message, page)
			}
			for _, want := range tt.kept {
				if !strings.Contains(page, want) {
					t.Errorf("the field %s was not kept", want)
				}
			}
			secret := page[strings.Index(page, tt.secretFld):]
			secret = secret[:strings.Index(secret, ">")]
			if strings.Contains(secret, "value=") || strings.Contains(page, typedKey) || strings.Contains(page, "typed-password") {
				t.Errorf("the secret field is not empty again: %s", secret)
			}
			if strings.Contains(page, "bot-1") || strings.Contains(page, "dial tcp") {
				t.Error("the error names the container or the transport")
			}
		})
	}
}

func TestWelcomeChecksTheFormBeforeCallingTheBot(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", nil))
	model := modelForm()
	model.Del("key")
	mail := mailboxForm()
	mail.Del("imap_addr")

	modelPage := readBody(t, h.post(t, "/welcome/3", model, h.srv.URL))
	mailPage := readBody(t, h.post(t, "/welcome/4", mail, h.srv.URL))

	if !strings.Contains(modelPage, "Paste the key from your provider.") {
		t.Error("a missing key is not asked for")
	}
	if !strings.Contains(mailPage, "Enter the IMAP server as host:port") {
		t.Error("a missing IMAP server is not asked for")
	}
	if len(h.app.models)+len(h.app.mailboxes) != 0 {
		t.Error("an incomplete form was passed to the bot")
	}
}

func TestWelcomeScreensNameNoContainersOrFiles(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", nil))
	h.app.connErr = errors.New("bot-1 /fleet/v1/connections/model answered 500: secrets.json missing")

	pages := []string{}
	for _, path := range []string{"/welcome", "/welcome?step=2", "/welcome?step=2&start=local", "/welcome?slot=1&step=3",
		"/welcome?slot=1&step=4", "/welcome?slot=1&step=4&way=other", "/welcome?slot=1&step=5"} {
		pages = append(pages, h.get(t, path))
	}
	pages = append(pages, readBody(t, h.post(t, "/welcome/3", modelForm(), h.srv.URL)))

	for i, page := range pages {
		lower := strings.ToLower(page)
		for _, word := range []string{"bot-1", ".env", "secrets", "llm_base_url", "docker"} {
			if strings.Contains(lower, word) {
				t.Errorf("page %d names %q", i+1, word)
			}
		}
	}
}

func TestWelcomeForUnknownBotIsNotFound(t *testing.T) {
	h := newHarness(t)

	resp, err := h.srv.Client().Get(h.srv.URL + "/welcome?slot=3&step=3")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestFirstRunSetsPlanModel(t *testing.T) {
	h := newHarness(t, live(1, "Clients for the studio", nil))
	h.app.answer = fleetapp.ConnectResult{OK: true, Detail: "Both models answered."}

	step3 := h.get(t, "/welcome?slot=1&step=3")
	if !strings.Contains(step3, "For planning and writing") {
		t.Errorf("step 3 does not label the writing field for planning and writing:\n%s", step3)
	}

	resp := h.post(t, "/welcome/3", modelForm(), h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", resp.StatusCode)
	}
	if len(h.app.models) != 1 {
		t.Fatalf("ConnectModel calls = %d, want 1", len(h.app.models))
	}
	got := h.app.models[0].Models
	for _, task := range []string{"plan", "draft", "reply", "review"} {
		if got[task] != "example/large" {
			t.Errorf("model for %s = %q, want example/large", task, got[task])
		}
	}
}

func TestFirstRunEndsOnStrategy(t *testing.T) {
	h := newHarness(t, live(2, "Clients for the studio", func(s *fleetclient.Summary) {
		s.Setup.Model, s.Setup.Sender = true, true
	}))

	page := h.get(t, "/welcome?slot=2&step=5")

	for _, want := range []string{
		"Read the proposed strategy",
		"Open its strategy",
		`href="http://127.0.0.1:7802/strategy"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("step 5 lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, `href="http://127.0.0.1:7802/"`) || strings.Contains(page, "Open its dashboard") {
		t.Errorf("step 5 still links to the dashboard instead of Strategy:\n%s", page)
	}
}
