package web_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestSettingsFormShowsDefaults(t *testing.T) {
	f := newFixture(t)

	body := f.get(t, "/settings")

	for _, want := range []string{
		`name="timezone" value="UTC"`,
		`<option value="9" selected>09:00</option>`,
		`<option value="17" selected>17:00</option>`,
		`name="weekday" value="1" checked`,
		`name="cap.email.follow_up" value="40"`,
		`name="cap.email.reply" value="40"`,
		`name="ramp_start" value="5"`,
		`name="ramp_end" value="20"`,
		`name="ramp_days" value="21"`,
		`name="budget" value="$1.00"`,
		`name="follow_up_days" value="60"`,
		`name="model.review" value=""`,
		"set under <a href=\"/settings/connections\"",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page lacks %q", want)
		}
	}
	if strings.Contains(body, `name="weekday" value="6" checked`) {
		t.Error("Saturday is checked, but the default weekdays are Monday to Friday")
	}
}

func TestModelTasksIncludePlan(t *testing.T) {
	f := newFixture(t)

	body := f.get(t, "/settings")

	want := `<label for="model.plan">Planning strategies</label><input class="input mono" id="model.plan" name="model.plan" value=""`
	if !strings.Contains(body, want) {
		t.Errorf("settings page lacks %q", want)
	}
}

func TestSavingPlanModelStoresIt(t *testing.T) {
	f := newFixture(t)
	form := sendingForm()
	form.Set("model.plan", "example/strong-model")

	f.postForm(t, "/settings", form)

	if got, err := f.settings.ModelFor(t.Context(), "plan"); err != nil || got != "example/strong-model" {
		t.Errorf("ModelFor(plan) = %q, %v; want example/strong-model", got, err)
	}
}

func TestSavingCapsPersistsAndRecordsAction(t *testing.T) {
	f := newFixture(t)
	form := sendingForm()
	form.Set("cap.email.follow_up", "12")

	resp := f.postForm(t, "/settings", form)

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/settings" {
		t.Errorf("response = %d to %q, want %d back to /settings", resp.StatusCode, resp.Header.Get("Location"), http.StatusSeeOther)
	}
	got, err := f.settings.CapFor(t.Context(), "email", "follow_up")
	if err != nil {
		t.Fatalf("reading cap: %v", err)
	}
	if got != 12 {
		t.Errorf("follow-up cap = %d, want 12", got)
	}
	if first, _ := f.settings.CapFor(t.Context(), "email", "first_contact"); first != 20 {
		t.Errorf("first contact cap = %d, want 20 kept: each mailbox's cap_per_day replaces it", first)
	}
	changed := f.settingsChanged(t)
	if len(changed) != 1 || changed[0].Detail["key"] != "caps" {
		t.Errorf("settings.changed actions = %v, want one for caps, the only key that changed", changed)
	}
}

func TestInvalidWorkingHoursReRendersWithMessage(t *testing.T) {
	f := newFixture(t)
	form := sendingForm()
	form.Set("start_hour", "18")
	form.Set("end_hour", "9")
	form.Set("cap.email.follow_up", "12")

	resp := f.postForm(t, "/settings", form)
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	for _, want := range []string{
		"start must be before end",
		`<option value="18" selected>18:00</option>`,
		`<option value="9" selected>09:00</option>`,
		`name="cap.email.follow_up" value="12"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("re-rendered form lacks %q", want)
		}
	}
	wh, err := f.settings.WorkingHours(t.Context())
	if err != nil {
		t.Fatalf("reading working hours: %v", err)
	}
	if wh.StartHour != 9 || wh.EndHour != 17 {
		t.Errorf("working hours = %d–%d, want 9–17 unchanged", wh.StartHour, wh.EndHour)
	}
	if c, _ := f.settings.CapFor(t.Context(), "email", "follow_up"); c != 40 {
		t.Errorf("follow-up cap = %d, want 40: nothing is saved when the form has an error", c)
	}
	if changed := f.settingsChanged(t); len(changed) != 0 {
		t.Errorf("settings.changed actions = %v, want none", changed)
	}
}

func TestNonNumericCapReRendersWithMessage(t *testing.T) {
	f := newFixture(t)
	form := sendingForm()
	form.Set("cap.email.reply", "lots")

	resp := f.postForm(t, "/settings", form)
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(body, "Enter a whole number, 0 or more.") || !strings.Contains(body, `name="cap.email.reply" value="lots"`) {
		t.Error("re-rendered form lacks the message or the entered value")
	}
	if changed := f.settingsChanged(t); len(changed) != 0 {
		t.Errorf("settings.changed actions = %v, want none", changed)
	}
}

func TestNoEmailAutoSwitch(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "auto_mode", map[string]bool{"email/first_contact": true, "email/reply": true}); err != nil {
		t.Fatalf("setting auto mode: %v", err)
	}

	page := f.get(t, "/settings")

	for _, gone := range []string{"Sends without approval", "Needs approval", `class="toggle`, `name="cap.email.first_contact"`} {
		if strings.Contains(page, gone) {
			t.Errorf("Sending screen still shows %q", gone)
		}
	}
	for _, want := range []string{"Replies always wait for you", "First contacts a day Set per mailbox on Connections"} {
		if !strings.Contains(text(page), want) {
			t.Errorf("Sending screen lacks %q", want)
		}
	}
}

func TestSettingsPostFromAnotherSiteIsRefused(t *testing.T) {
	f := newFixture(t)

	resp := f.post(t, "/settings", http.Header{"Origin": {"http://evil.example"}}, "")

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
}

// sendingForm is the Sending form as the browser submits it with the
// fixture's settings unchanged.
func sendingForm() url.Values {
	return url.Values{
		"timezone":            {"UTC"},
		"start_hour":          {"9"},
		"end_hour":            {"17"},
		"weekday":             {"1", "2", "3", "4", "5"},
		"cap.email.follow_up": {"40"},
		"cap.email.reply":     {"40"},
		"ramp_start":          {"5"},
		"ramp_end":            {"20"},
		"ramp_days":           {"21"},
		"budget":              {"$1.00"},
		"follow_up_days":      {"60"},
		"model.score":         {""},
		"model.classify":      {""},
		"model.extract":       {""},
		"model.draft":         {""},
		"model.reply":         {""},
		"model.review":        {""},
	}
}

// postForm submits form to path from the same page, as the browser does, and
// returns the response without following a redirect.
func (f fixture) postForm(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin(path)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (f fixture) settingsChanged(t *testing.T) []actionlog.Entry {
	t.Helper()
	entries, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SettingsChanged}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return entries
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	return string(b)
}
