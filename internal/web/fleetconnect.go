package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// This file holds the two connection calls the fleet makes for its first
// run (architecture-fleet §7), and the checks, tests and storage they share
// with the connections screen. A key or a password is never answered,
// logged or recorded; an action names only which one changed.

// openRouterURL is the default provider's address, llm_base_url's default.
const openRouterURL = "https://openrouter.ai/api/v1"

// maxConnectBytes bounds a connection call's body.
const maxConnectBytes = 64 << 10

// modelConnection is a model connection the owner or the fleet asks for.
type modelConnection struct {
	BaseURL string
	Key     string            // "" keeps the key already kept
	Models  map[string]string // by task, merged into llm_models
}

// mailboxConnection is a mailbox the owner or the fleet asks for.
type mailboxConnection struct {
	settings.Mailbox
	Password string // "" keeps the password kept for the address
}

// testResult is what a connection test found, in the owner's words.
type testResult struct {
	OK    bool
	Lines []string
}

func failed(problem string) *testResult { return &testResult{Lines: []string{problem}} }

// checkModel normalises c and returns why it cannot be tested, or "".
func checkModel(c *modelConnection) string {
	c.BaseURL = strings.TrimSuffix(strings.TrimSpace(c.BaseURL), "/")
	u, err := url.Parse(c.BaseURL)
	// An address carrying a user and password would put a secret in a setting.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "Enter the provider's address, such as https://openrouter.ai/api/v1 or http://localhost:11434/v1."
	}
	for task, model := range c.Models {
		if !slices.Contains(llmTasks(), task) {
			return fmt.Sprintf("Unknown job %q: want one of %s.", task, strings.Join(llmTasks(), ", "))
		}
		if strings.TrimSpace(model) == "" {
			return "Name a model for " + taskName(task) + "."
		}
	}
	return ""
}

// checkMailbox fills in Gmail's servers and login, and returns why c cannot
// be tested, or "". A kept password is used only for the unchanged saved
// mailbox, so it never goes to a server the owner did not save it for.
func (s *Server) checkMailbox(ctx context.Context, c *mailboxConnection) (string, error) {
	if c.Way == "gmail" {
		// Google shows an app password in groups of four; it signs in without the spaces.
		c.Password = strings.ReplaceAll(c.Password, " ", "")
		c.Login = cmpOr(c.Login, c.Address)
		c.IMAPAddr = cmpOr(c.IMAPAddr, "imap.gmail.com:993")
		c.SMTPAddr = cmpOr(c.SMTPAddr, "smtp.gmail.com:587")
	}
	if err := c.Validate(); err != nil {
		return err.Error(), nil
	}
	// CO-061 removes this when the screens add mailboxes through pool.Add, which checks the mail server and preflight.
	if c.Way == "own_server" {
		return "Your own mail server arrives in a later release. Choose Gmail or another mailbox for now.", nil
	}
	if c.Password != "" {
		return "", nil
	}
	cur, err := s.currentMailbox(ctx)
	if err != nil {
		return "", err
	}
	if cur.Address != c.Address || cur.Login != c.Login || cur.IMAPAddr != c.IMAPAddr || cur.SMTPAddr != c.SMTPAddr ||
		!s.keepsPassword(c.Address) {
		return "Enter the password. A kept password is used only with the mailbox and servers it was saved for.", nil
	}
	return "", nil
}

func cmpOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// keptProber is the model client's test with the key it keeps for an
// address (llm's ProbeKept). The key never comes to the dashboard.
type keptProber interface {
	ProbeKept(ctx context.Context, baseURL, model string) (status int, err error)
}

// testModelConnection asks every model in use one tiny question at c's
// address, with the typed key, or with no key field the model client's kept
// key for that address.
func (s *Server) testModelConnection(ctx context.Context, c modelConnection) (testResult, error) {
	probe := func(model string) (int, error) { return llm.Probe(ctx, c.BaseURL, c.Key, model) }
	if c.Key == "" {
		kept, ok := s.d.Model.(keptProber)
		if !ok {
			return testResult{}, errors.New("the model client cannot test with its kept key")
		}
		probe = func(model string) (int, error) { return kept.ProbeKept(ctx, c.BaseURL, model) }
	}
	models, err := s.mergedModels(ctx, c.Models)
	if err != nil {
		return testResult{}, err
	}
	var inUse []string
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(inUse, m) {
			inUse = append(inUse, m)
		}
	}
	if len(inUse) == 0 {
		return *failed("No model is chosen yet. Choose one for each job under Sending, then test again."), nil
	}
	slices.Sort(inUse)
	res := testResult{OK: true}
	for _, m := range inUse {
		start := s.d.Clock.Now()
		status, err := probe(m)
		line, ok := probeLine(m, c.BaseURL, c.Key != "", status, err, s.d.Clock.Now().Sub(start))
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

// mergedModels is llm_models with extra's tasks replaced.
func (s *Server) mergedModels(ctx context.Context, extra map[string]string) (map[string]string, error) {
	models := map[string]string{}
	if err := s.d.Settings.Get(ctx, "llm_models", &models); err != nil {
		return nil, err
	}
	maps.Copy(models, extra)
	return models, nil
}

// testMailboxConnection signs in to c over IMAP and SMTP, sending nothing.
func (s *Server) testMailboxConnection(ctx context.Context, c mailboxConnection) testResult {
	err := s.d.Mailbox.Test(ctx, c.Mailbox, c.Password)
	switch {
	case err == nil:
		return testResult{OK: true, Lines: []string{"Signed in to " + c.IMAPAddr + " and " + c.SMTPAddr + ". Nothing was sent."}}
	case errors.Is(err, email.ErrAuth) && c.Way == "gmail":
		return *failed("Google refused the login. Gmail needs an app password here, not your usual password: " +
			"turn on 2-Step Verification, then create one at myaccount.google.com/apppasswords.")
	case errors.Is(err, email.ErrAuth):
		return *failed("The mailbox refused the login. Check the login and the password.")
	}
	detail := err.Error()
	if c.Password != "" {
		detail = strings.ReplaceAll(detail, c.Password, "[hidden]")
	}
	return *failed("Could not connect: " + detail + ". Check the server addresses.")
}

// storeModel keeps c once its test passed: the key in the secrets store,
// the address and models in settings. A kept key belongs to the address it
// was saved with, so a new address without a new key drops it.
func (s *Server) storeModel(ctx context.Context, c modelConnection) error {
	var saved string
	if err := s.d.Settings.Get(ctx, "llm_base_url", &saved); err != nil {
		return err
	}
	if c.Key == "" && c.BaseURL != saved && s.d.Secrets.Has("model_key") {
		if err := s.d.Secrets.Delete("model_key"); err != nil {
			return err
		}
		if err := s.recordSecretChange(ctx, "model_key"); err != nil {
			return err
		}
	}
	changes := []setting{{"llm_base_url", c.BaseURL}}
	if len(c.Models) > 0 {
		models, err := s.mergedModels(ctx, c.Models)
		if err != nil {
			return err
		}
		changes = append(changes, setting{"llm_models", models})
	}
	if c.Key != "" {
		if err := s.storeSecret(ctx, "model_key", "model_key", c.Key); err != nil {
			return err
		}
	}
	return refusedAsError(s.saveSettings(ctx, changes))
}

// storeMailbox keeps c once its test passed: the password in the secrets
// store under the address, the rest in the mailbox setting.
func (s *Server) storeMailbox(ctx context.Context, c mailboxConnection) error {
	if c.Password != "" {
		if err := s.storeSecret(ctx, secrets.Name("mailbox:"+c.Address), "mailbox_password", c.Password); err != nil {
			return err
		}
	}
	return refusedAsError(s.saveSettings(ctx, []setting{{"mailbox", c.Mailbox}}))
}

// refusedAsError turns a refused setting into an error: every value was
// checked before its test, so a refusal here is the server's fault.
func refusedAsError(refused map[string]string, err error) error {
	for key, problem := range refused {
		return fmt.Errorf("setting %s was refused: %s", key, problem)
	}
	return err
}

// storeSecret keeps value under name and records that label changed.
func (s *Server) storeSecret(ctx context.Context, name secrets.Name, label, value string) error {
	if err := s.d.Secrets.Set(name, value); err != nil {
		return err
	}
	return s.recordSecretChange(ctx, label)
}

// recordSecretChange records that the secret called label changed, by its
// label only.
func (s *Server) recordSecretChange(ctx context.Context, label string) error {
	_, err := s.d.Log.Record(ctx, actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": label}})
	return err
}

// keepsPassword reports whether a password is kept for address: in the
// secrets store, or in version 1's file for the file's own address.
func (s *Server) keepsPassword(address string) bool {
	f := s.d.SecretsFile
	return s.d.Secrets.Has(secrets.Name("mailbox:"+address)) || address == f.EmailAddress && f.EmailAppPassword != ""
}

func (s *Server) fleetConnectRoutes(mux *http.ServeMux) {
	mux.Handle("POST /fleet/v1/connections/model", s.fleetOnly(s.fleetConnectModel))
	mux.Handle("POST /fleet/v1/connections/mailbox", s.fleetOnly(s.fleetConnectMailbox))
}

// connectAnswer is what both connection calls answer.
type connectAnswer struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func (s *Server) fleetConnectModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BaseURL string            `json:"base_url"`
		Key     string            `json:"key"`
		Models  map[string]string `json:"models"`
		Test    bool              `json:"test"`
	}
	if !decodeConnect(w, r, &body) {
		return
	}
	c := modelConnection{BaseURL: cmpOr(body.BaseURL, openRouterURL), Key: strings.TrimSpace(body.Key), Models: body.Models}
	if problem := checkModel(&c); problem != "" {
		answerConnect(w, r, http.StatusBadRequest, connectAnswer{Detail: problem})
		return
	}
	res, err := s.testModelConnection(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.answerTest(w, r, res, body.Test, func() error { return s.storeModel(r.Context(), c) })
}

func (s *Server) fleetConnectMailbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Way      string `json:"way"`
		Address  string `json:"address"`
		Login    string `json:"login"`
		Password string `json:"password"`
		IMAPAddr string `json:"imap_addr"`
		SMTPAddr string `json:"smtp_addr"`
		Test     bool   `json:"test"`
	}
	if !decodeConnect(w, r, &body) {
		return
	}
	c := mailboxConnection{Password: body.Password, Mailbox: settings.Mailbox{Way: body.Way,
		Address: strings.TrimSpace(body.Address), Login: strings.TrimSpace(body.Login),
		IMAPAddr: strings.TrimSpace(body.IMAPAddr), SMTPAddr: strings.TrimSpace(body.SMTPAddr)}}
	problem, err := s.checkMailbox(r.Context(), &c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if problem != "" {
		answerConnect(w, r, http.StatusBadRequest, connectAnswer{Detail: problem})
		return
	}
	res := s.testMailboxConnection(r.Context(), c)
	s.answerTest(w, r, res, body.Test, func() error { return s.storeMailbox(r.Context(), c) })
}

// answerTest stores the connection when its test passed and the call asked
// for more than a test, then answers what the test found.
func (s *Server) answerTest(w http.ResponseWriter, r *http.Request, res testResult, testOnly bool, store func() error) {
	if res.OK && !testOnly {
		if err := store(); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	answerConnect(w, r, http.StatusOK, connectAnswer{OK: res.OK, Detail: strings.Join(res.Lines, " ")})
}

// decodeConnect reads a connection call's body. The decoder's message is not
// repeated: it could quote part of a secret.
func decodeConnect(w http.ResponseWriter, r *http.Request, dest any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConnectBytes))
	dec.DisallowUnknownFields()
	if dec.Decode(dest) != nil {
		answerConnect(w, r, http.StatusBadRequest, connectAnswer{Detail: "The request could not be read as a connection."})
		return false
	}
	return true
}

func answerConnect(w http.ResponseWriter, r *http.Request, status int, a connectAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(a); err != nil {
		slog.DebugContext(r.Context(), "fleet went away mid-answer", "err", err)
	}
}
