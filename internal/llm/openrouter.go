package llm

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	// openRouterURL is OpenRouter's address, llm_base_url's default. The
	// secrets file's key is an OpenRouter key and is sent nowhere else.
	openRouterURL  = "https://openrouter.ai/api/v1"
	requestTimeout = 60 * time.Second
	maxReplyBytes  = 4 << 20

	statusOK     = "ok"
	statusError  = "error"
	statusBudget = "budget"
)

// Option configures the client returned by NewOpenRouter.
type Option func(*openRouter)

// WithHTTPClient sends requests through c.
func WithHTTPClient(c *http.Client) Option {
	return func(o *openRouter) { o.http = c }
}

// WithSecrets reads the key from st on every call. A key there wins over the
// one NewOpenRouter was given, which is version 1's secrets file.
func WithSecrets(st *secrets.Store) Option {
	return func(o *openRouter) { o.secrets = st }
}

type openRouter struct {
	apiKey   string // the secrets file's OpenRouter key; the secrets store's wins
	secrets  *secrets.Store
	http     *http.Client
	db       *sql.DB
	settings *settings.Store
	clock    clock.Clock
	log      *actionlog.Log
}

// NewOpenRouter returns a Client that calls the chat-completions endpoint at
// the llm_base_url setting, OpenRouter's by default, and logs every call to
// llm_calls and the action log. The address and the key are read on every
// call, so a change on screen takes effect without a restart. apiKey is
// version 1's OpenRouter key, sent only to OpenRouter's address.
func NewOpenRouter(apiKey string, db *sql.DB, s *settings.Store, c clock.Clock, l *actionlog.Log, opts ...Option) Client {
	o := &openRouter{
		apiKey: apiKey, http: &http.Client{},
		db: db, settings: s, clock: c, log: l,
	}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// call is what gets logged about one Complete.
type call struct {
	at          time.Time
	status      string
	resp        Response
	duration    time.Duration
	costUnknown bool
	err         error
}

// Complete resolves the task's model, checks the daily budget, calls the
// model and validates the reply. It never retries; the job queue does.
func (o *openRouter) Complete(ctx context.Context, r Request) (Response, error) {
	model, err := o.settings.ModelFor(ctx, string(r.Task))
	if err != nil {
		return Response{}, err
	}
	over, err := o.overBudget(ctx)
	if err != nil {
		return Response{}, err
	}
	if over {
		return Response{}, o.record(ctx, r, call{
			at: o.clock.Now(), status: statusBudget, resp: Response{Model: model}, err: ErrBudgetExceeded,
		})
	}

	var baseURL string
	if err := o.settings.Get(ctx, "llm_base_url", &baseURL); err != nil {
		return Response{}, err
	}
	key := o.keyFor(baseURL, baseURL)

	c := call{at: o.clock.Now(), status: statusOK}
	c.resp, c.costUnknown, c.err = o.send(ctx, baseURL, key, model, r)
	c.duration = o.clock.Now().Sub(c.at)
	if c.err == nil {
		c.err = validate(r.JSON, c.resp.Text)
	}
	if c.err != nil {
		c.status = statusError
	}
	if err := o.record(ctx, r, c); err != nil {
		return Response{}, err
	}
	return c.resp, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatReply struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int      `json:"prompt_tokens"`
		CompletionTokens int      `json:"completion_tokens"`
		Cost             *float64 `json:"cost"` // US dollars; absent when unknown
	} `json:"usage"`
}

// keyFor is the one rule for which kept key goes to baseURL, given the saved
// llm_base_url: the key set on screen only to the saved address, and version
// 1's OpenRouter key only to OpenRouter. Any other address gets no key, so a
// kept key only ever goes back to where it was saved for.
func (o *openRouter) keyFor(baseURL, saved string) string {
	baseURL, saved = strings.TrimSuffix(baseURL, "/"), strings.TrimSuffix(saved, "/")
	if v, ok := o.secrets.Get("model_key"); ok && baseURL == saved {
		return v
	}
	if baseURL == openRouterURL {
		return o.apiKey
	}
	return ""
}

// send makes one chat-completions request. The returned Response always
// carries the model; costUnknown is true when a reply came back without a cost.
func (o *openRouter) send(ctx context.Context, baseURL, key, model string, r Request) (resp Response, costUnknown bool, err error) {
	resp.Model = model
	body := chatRequest{
		Model:     model,
		Messages:  []chatMessage{{Role: "system", Content: r.System}, {Role: "user", Content: r.User}},
		MaxTokens: r.MaxTokens,
	}
	if r.JSON {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	status, raw, err := post(ctx, o.http, baseURL, key, body)
	if err != nil {
		return resp, false, err
	}
	if status != http.StatusOK {
		return resp, false, apiError(status, raw, key)
	}

	var reply chatReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return resp, false, fmt.Errorf("decoding the model provider's reply: %w", err)
	}
	if len(reply.Choices) > 0 {
		resp.Text = reply.Choices[0].Message.Content
	}
	resp.InputTokens = reply.Usage.PromptTokens
	resp.OutputTokens = reply.Usage.CompletionTokens
	if reply.Usage.Cost == nil {
		return resp, true, nil
	}
	resp.CostMicros = int64(math.Round(*reply.Usage.Cost * 1e6))
	return resp, false, nil
}

// post sends body to baseURL's chat-completions endpoint and returns the
// status and the reply. Without a key no Authorization header is sent, as a
// model on the owner's own machine needs none.
func post(ctx context.Context, hc *http.Client, baseURL, key string, body chatRequest) (int, []byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, fmt.Errorf("encoding the model request: %w", err)
	}
	url := strings.TrimSuffix(baseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, fmt.Errorf("building the model request: %w", err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("calling the model provider: %w", err)
	}
	defer res.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(res.Body, maxReplyBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("reading the model provider's reply: %w", err)
	}
	return res.StatusCode, raw, nil
}

// apiError describes a non-200 reply. The server's message is external text,
// so the key is scrubbed from it in case the server echoes it back.
func apiError(status int, body []byte, key string) error {
	var reply struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := http.StatusText(status)
	if err := json.Unmarshal(body, &reply); err == nil && reply.Error.Message != "" {
		msg = reply.Error.Message
	}
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[redacted]")
	}
	return fmt.Errorf("model provider: HTTP %d: %s", status, msg)
}

// validate rejects an empty reply, and a reply that is not a JSON object when
// one was asked for. A JSON array or null is valid JSON but not an object.
func validate(wantJSON bool, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmptyReply
	}
	if wantJSON && (text[0] != '{' || !json.Valid([]byte(text))) {
		return ErrBadJSON
	}
	return nil
}

// record writes the llm_calls row and the llm.call action for c in one
// transaction, and returns c's error joined with any error writing them.
func (o *openRouter) record(ctx context.Context, r Request, c call) error {
	result, reason := actionlog.ResultSuccess, ""
	switch c.status {
	case statusError:
		result = actionlog.ResultFailed
	case statusBudget:
		result = actionlog.ResultSkipped
	}
	if c.err != nil {
		reason = c.err.Error()
	}
	detail := map[string]any{
		"task": string(r.Task), "input_tokens": c.resp.InputTokens, "output_tokens": c.resp.OutputTokens,
	}
	if c.costUnknown {
		detail["cost_unknown"] = true
	}

	// The call may have cost money even if the caller has given up, so the
	// log is written regardless of ctx being cancelled.
	ctx = context.WithoutCancel(ctx)
	err := store.InTx(ctx, o.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO llm_calls
			(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens,
			 cost_micros, duration_ms, lead_id, status, error)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			store.Ms(c.at), string(r.Task), c.resp.Model, r.PromptID, r.PromptVersion,
			c.resp.InputTokens, c.resp.OutputTokens, c.resp.CostMicros, c.duration.Milliseconds(),
			sql.NullInt64{Int64: r.LeadID, Valid: r.LeadID != 0}, c.status, reason)
		if err != nil {
			return fmt.Errorf("recording llm call: %w", err)
		}
		_, err = o.log.RecordTx(ctx, tx, actionlog.Entry{
			At: c.at, Type: actionlog.LLMCall, LeadID: r.LeadID,
			PromptID: r.PromptID, PromptVersion: r.PromptVersion, Model: c.resp.Model,
			Result: result, Reason: reason, Duration: c.duration, CostMicros: c.resp.CostMicros,
			Detail: detail,
		})
		return err
	})
	return errors.Join(c.err, err)
}
