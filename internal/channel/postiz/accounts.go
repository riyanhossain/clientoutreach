package postiz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

const (
	callTimeout    = 30 * time.Second
	maxAnswerBytes = 1 << 20
	maxIDBytes     = 100
	maxNameBytes   = 200
	maxURLBytes    = 2048
	maxErrorBytes  = 1000
)

// errStatus is an answer outside 2xx; the caller decides what its status
// means.
type errStatus struct{ code int }

func (e errStatus) Error() string { return fmt.Sprintf("postiz answered %d", e.code) }

// Account is one network account connected in a Postiz workspace.
type Account struct {
	ID, Network, Name string
	Disabled          bool
}

// Accounts lists the accounts connected in the workspace key opens, for the
// Connections test. Postiz's public API reports an account disabled but not
// that it needs signing in again; that shows up as a failed post.
func Accounts(ctx context.Context, baseURL, key string, hc *http.Client) ([]Account, error) {
	var raw []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Identifier string `json:"identifier"`
		Disabled   bool   `json:"disabled"`
	}
	if err := call(ctx, hc, http.MethodGet, baseURL+"/integrations", key, nil, &raw); err != nil {
		return nil, fmt.Errorf("listing postiz accounts: %w", err)
	}
	out := make([]Account, 0, len(raw))
	for _, r := range raw {
		if !bounded(r.ID, maxIDBytes) || !bounded(r.Identifier, maxIDBytes) {
			return nil, errors.New("listing postiz accounts: malformed answer")
		}
		out = append(out, Account{ID: r.ID, Network: r.Identifier, Name: clip(r.Name, maxNameBytes), Disabled: r.Disabled})
	}
	return out, nil
}

// KeptAccounts is Accounts with the key kept in sec, so the Connections test
// with an empty key field never holds the key. It fails when none is kept.
func KeptAccounts(ctx context.Context, baseURL string, sec *secrets.Store, hc *http.Client) ([]Account, error) {
	key, ok := sec.Get(keyName)
	if !ok {
		return nil, errors.New("listing postiz accounts: no key is kept")
	}
	return Accounts(ctx, baseURL, key, hc)
}

// call sends one request to Postiz with key in the Authorization header,
// where Postiz expects the bare key, and decodes a 2xx answer into out. It
// follows no redirect and reads at most maxAnswerBytes. No error it returns
// carries the key, the request body or the answer.
func call(ctx context.Context, hc *http.Client, method, url, key string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encoding request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Authorization", key)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := noRedirect.Do(req)
	if err != nil {
		return fmt.Errorf("calling postiz: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
	if err != nil {
		return fmt.Errorf("reading postiz answer: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return errStatus{res.StatusCode}
	}
	if len(raw) > maxAnswerBytes {
		return errors.New("postiz answer is too large")
	}
	// A decoding error can quote the answer, so it is not wrapped.
	if json.Unmarshal(raw, out) != nil {
		return errors.New("postiz answer is malformed")
	}
	return nil
}

func bounded(s string, n int) bool { return s != "" && len(s) <= n && utf8.ValidString(s) }

// clip cuts s to at most n bytes without splitting a character.
func clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
