package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// openRouterURL is the default provider's address, llm_base_url's default.
const openRouterURL = "https://openrouter.ai/api/v1"

// connectionsView is the Connections screen. Every key, password and token
// in it is only a SecretState (R8-5).
type connectionsView struct {
	Summary    string          `json:"summary"`
	CapNote    string          `json:"cap_note"`
	Model      modelPanel      `json:"model"`
	Mailboxes  []mailboxRow    `json:"mailboxes"`
	RampNote   string          `json:"ramp_note"`
	Server     mailServer      `json:"server"`
	Domains    []domainPanel   `json:"domains"`
	Publishing publishingPanel `json:"publishing"`
	// CompanyDomain is the install's company domain, which no mailbox may
	// send from; "" when none is set. Nothing on the screen changes it.
	CompanyDomain string `json:"company_domain"`
}

// modelPanel is the model provider. BaseURL is "" for OpenRouter.
type modelPanel struct {
	Provider string      `json:"provider"` // "openrouter" or "other"
	BaseURL  string      `json:"base_url"`
	Key      SecretState `json:"key"`
	Note     string      `json:"note"` // when the model last answered, and today's spend
}

// modelInput is the model form. An empty Key keeps the kept key, and is
// tested with it only at the address it was saved for.
type modelInput struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Key      string `json:"key"`
}

func getConnections(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	v, err := readConnections(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func readConnections(ctx context.Context, svc app.Services) (connectionsView, error) {
	oc, err := ownerClockOf(ctx, svc)
	if err != nil {
		return connectionsView{}, err
	}
	v := connectionsView{Model: modelPanel{Provider: "other", Key: secretStateOf(svc.Secrets, "model_key")},
		Mailboxes: []mailboxRow{}, Domains: []domainPanel{}, CompanyDomain: svc.CompanyDomain}
	if err := svc.Settings.Get(ctx, "llm_base_url", &v.Model.BaseURL); err != nil {
		return connectionsView{}, err
	}
	if v.Model.BaseURL == openRouterURL {
		v.Model.Provider, v.Model.BaseURL = "openrouter", ""
	}
	if v.Model.Note, err = modelNote(ctx, svc, oc); err != nil {
		return connectionsView{}, err
	}
	for _, add := range []func(context.Context, app.Services, *connectionsView, ownerClock) error{
		addMailboxes, addMailServer, addPublishing,
	} {
		if err := add(ctx, svc, &v, oc); err != nil {
			return connectionsView{}, err
		}
	}
	return v, nil
}

// secretStateOf says whether a value is kept under name and since when,
// never what it is.
func secretStateOf(sec *secrets.Store, name secrets.Name) SecretState {
	st := SecretState{Set: sec.Has(name)}
	if at := sec.SetAt(name); st.Set && !at.IsZero() {
		st.UpdatedAt = &at
	}
	return st
}

// connectionsSummary says what is connected: the model, and how many
// mailboxes keep a password.
func connectionsSummary(model bool, mailboxes int) string {
	switch {
	case model && mailboxes > 0:
		return "The model and " + countOf(mailboxes, "mailbox", "mailboxes") + " are connected."
	case model:
		return "The model is connected. No mailbox yet."
	case mailboxes == 1:
		return "1 mailbox is connected. The model is not."
	case mailboxes > 1:
		return countOf(mailboxes, "mailbox", "mailboxes") + " are connected. The model is not."
	}
	return "Nothing is connected yet."
}

// modelNote says when the model last answered and what today has cost.
func modelNote(ctx context.Context, svc app.Services, oc ownerClock) (string, error) {
	var last sql.NullInt64
	if err := svc.DB.QueryRowContext(ctx, `SELECT MAX(at) FROM llm_calls WHERE status = 'ok'`).Scan(&last); err != nil {
		return "", fmt.Errorf("reading the last model answer: %w", err)
	}
	spent, err := llm.SpendSince(ctx, svc.DB, oc.dayStart())
	if err != nil {
		return "", err
	}
	budget, err := svc.Settings.DailyBudgetMicros(ctx)
	if err != nil {
		return "", err
	}
	note := fmt.Sprintf("%s spent today of %s.", dollarsText(spent), dollarsText(budget))
	if last.Valid {
		at := store.FromMs(last.Int64)
		said := oc.when(at)
		if sameDate(at.In(oc.now.Location()), oc.now) {
			said = "today at " + said
		}
		note = "Last answered " + said + ". " + note
	}
	return note, nil
}

// dollarsText shows micro-dollars with at least two decimals: "$0.14".
func dollarsText(micros int64) string {
	s := strings.TrimRight(fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000), "0")
	if i := strings.IndexByte(s, '.'); len(s)-i < 3 {
		s += strings.Repeat("0", 3-(len(s)-i))
	}
	return "$" + s
}

func saveModel(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	postModel(w, r, svc, false)
}

func testModel(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	postModel(w, r, svc, true)
}

// postModel tests the model form and, unless testOnly, keeps it once the
// test passes.
func postModel(w http.ResponseWriter, r *http.Request, svc app.Services, testOnly bool) {
	var in modelInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	in.Key = strings.TrimSpace(in.Key)
	if in.Provider != "other" {
		in.BaseURL = openRouterURL
	}
	if problem := checkModelAddress(&in.BaseURL); problem != "" {
		writeJSON(w, http.StatusOK, testFailed(problem))
		return
	}
	res, err := testModelConnection(r.Context(), svc, in)
	if err == nil && res.OK && !testOnly {
		err = storeModel(r.Context(), svc, in)
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// checkModelAddress normalises the provider's address and returns why it
// cannot be used, or "".
func checkModelAddress(baseURL *string) string {
	*baseURL = strings.TrimSuffix(strings.TrimSpace(*baseURL), "/")
	u, err := url.Parse(*baseURL)
	// An address carrying a user and password would put a secret in a setting.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "Enter the provider's address, such as https://openrouter.ai/api/v1 or http://localhost:11434/v1."
	}
	return ""
}

// keptProber is the model client's test with the key it keeps for an
// address (llm's ProbeKept), so a kept key never comes to the API.
type keptProber interface {
	ProbeKept(ctx context.Context, baseURL, model string) (status int, err error)
}

// testModelConnection asks every model in use one tiny question at in's
// address, with the typed key, or with no key typed the model client's key
// kept for that address.
func testModelConnection(ctx context.Context, svc app.Services, in modelInput) (testResult, error) {
	probe := func(model string) (int, error) { return llm.Probe(ctx, in.BaseURL, in.Key, model) }
	if in.Key == "" {
		kept, ok := svc.Model.(keptProber)
		if !ok {
			return testResult{}, fmt.Errorf("the model client %T cannot test with its kept key", svc.Model)
		}
		probe = func(model string) (int, error) { return kept.ProbeKept(ctx, in.BaseURL, model) }
	}
	models := map[string]string{}
	if err := svc.Settings.Get(ctx, "llm_models", &models); err != nil {
		return testResult{}, err
	}
	var inUse []string
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(inUse, m) {
			inUse = append(inUse, m)
		}
	}
	if len(inUse) == 0 {
		return testFailed("No model is chosen yet. Choose one for each job under Sending, then test again."), nil
	}
	slices.Sort(inUse)
	res := testResult{OK: true}
	for _, m := range inUse {
		start := svc.Clock.Now()
		status, err := probe(m)
		line, ok := probeLine(m, in.BaseURL, in.Key != "", status, err, svc.Clock.Now().Sub(start))
		res.OK = res.OK && ok
		res.Lines = append(res.Lines, line)
	}
	return res, nil
}

// probeLine says what one model's test found. The provider's own text is
// never shown, because it may echo the key. typed is whether the owner typed
// a key; without one, a kept key may or may not have gone with the test.
func probeLine(model, baseURL string, typed bool, status int, err error, took time.Duration) (string, bool) {
	no := model + " did not answer: "
	switch {
	case err != nil:
		return no + "could not reach " + baseURL + ". Check the address.", false
	case status == http.StatusOK:
		return fmt.Sprintf("%s answered in %d ms.", model, took.Milliseconds()), true
	case (status == http.StatusUnauthorized || status == http.StatusForbidden) && !typed:
		return no + "the provider needs a key, or refused the kept one. Paste the key and test again.", false
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return no + "the provider refused the key. Check it was copied whole.", false
	case status == http.StatusPaymentRequired:
		return no + "the provider says the account has no credit left.", false
	case status == http.StatusNotFound:
		return no + "the provider does not know this model. Check its name under Sending.", false
	}
	return fmt.Sprintf("%sthe provider answered HTTP %d.", no, status), false
}

// storeModel keeps in once its test passed: the key in the secrets store,
// the address in settings. A kept key belongs to the address it was saved
// with, so a new address without a new key drops it.
func storeModel(ctx context.Context, svc app.Services, in modelInput) error {
	var saved string
	if err := svc.Settings.Get(ctx, "llm_base_url", &saved); err != nil {
		return err
	}
	if in.Key == "" && in.BaseURL != saved && svc.Secrets.Has("model_key") {
		if err := svc.Secrets.Delete("model_key"); err != nil {
			return err
		}
		if err := recordSecretChange(ctx, svc, "model_key"); err != nil {
			return err
		}
	}
	if in.Key != "" {
		if err := storeSecret(ctx, svc, "model_key", "model_key", in.Key); err != nil {
			return err
		}
	}
	return saveSetting(ctx, svc, "llm_base_url", in.BaseURL)
}

// saveSetting sets key to value and records the change in one transaction,
// unless the value is already saved.
func saveSetting(ctx context.Context, svc app.Services, key string, value any) error {
	return store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		st := svc.Settings.WithTx(tx)
		var saved, next any
		if err := st.Get(ctx, key, &saved); err != nil {
			return err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encoding setting %q: %w", key, err)
		}
		if err := json.Unmarshal(raw, &next); err != nil {
			return fmt.Errorf("decoding setting %q: %w", key, err)
		}
		if reflect.DeepEqual(saved, next) {
			return nil
		}
		if err := st.Set(ctx, key, value); err != nil {
			return err
		}
		_, err = svc.Log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": key}})
		return err
	})
}

// storeSecret keeps value under name and records that label changed.
func storeSecret(ctx context.Context, svc app.Services, name secrets.Name, label, value string) error {
	if err := svc.Secrets.Set(name, value); err != nil {
		return err
	}
	return recordSecretChange(ctx, svc, label)
}

// recordSecretChange records that the secret called label changed, by its
// label only.
func recordSecretChange(ctx context.Context, svc app.Services, label string) error {
	_, err := svc.Log.Record(ctx, actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": label}})
	return err
}
