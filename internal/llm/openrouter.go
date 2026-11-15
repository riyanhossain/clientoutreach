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
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	defaultBaseURL = "https://openrouter.ai/api/v1"
	requestTimeout = 60 * time.Second
	maxReplyBytes  = 4 << 20

	statusOK     = "ok"
	statusError  = "error"
	statusBudget = "budget"
)

// Option configures the client returned by NewOpenRouter.
type Option func(*openRouter)

// WithBaseURL sends requests to url instead of OpenRouter, for tests.
func WithBaseURL(url string) Option {
	return func(o *openRouter) { o.baseURL = strings.TrimSuffix(url, "/") }
}

// WithHTTPClient sends requests through c.
func WithHTTPClient(c *http.Client) Option {
	return func(o *openRouter) { o.http = c }
}

type openRouter struct {
	apiKey   string
	baseURL  string
	http     *http.Client
	db       *sql.DB
	settings *settings.Store
	clock    clock.Clock
	log      *actionlog.Log
}

// NewOpenRouter returns a Client that calls OpenRouter's chat-completions
// endpoint with apiKey and logs every call to llm_calls and the action log.
func NewOpenRouter(apiKey string, db *sql.DB, s *settings.Store, c clock.Clock, l *actionlog.Log, opts ...Option) Client {
	o := &openRouter{
		apiKey: apiKey, baseURL: defaultBaseURL, http: &http.Client{},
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

	c := call{at: o.clock.Now(), status: statusOK}
	c.resp, c.costUnknown, c.err = o.send(ctx, model, r)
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

// send makes one chat-completions request. The returned Response always
// carries the model; costUnknown is true when a reply came back without a cost.
func (o *openRouter) send(ctx context.Context, model string, r Request) (resp Response, costUnknown bool, err error) {
	resp.Model = model
	body := chatRequest{
		Model:     model,
		Messages:  []chatMessage{{Role: "system", Content: r.System}, {Role: "user", Content: r.User}},
		MaxTokens: r.MaxTokens,
	}
	if r.JSON {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return resp, false, fmt.Errorf("encoding openrouter request: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return resp, false, fmt.Errorf("building openrouter request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+o.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := o.http.Do(req)
	if err != nil {
		return resp, false, fmt.Errorf("calling openrouter: %w", err)
	}
	defer res.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(res.Body, maxReplyBytes))
	if err != nil {
		return resp, false, fmt.Errorf("reading openrouter reply: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return resp, false, o.apiError(res.StatusCode, raw)
	}

	var reply chatReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return resp, false, fmt.Errorf("decoding openrouter reply: %w", err)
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

// apiError describes a non-200 reply. The server's message is external text,
// so the API key is scrubbed from it in case the server echoes it back.
func (o *openRouter) apiError(status int, body []byte) error {
	var reply struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := http.StatusText(status)
	if err := json.Unmarshal(body, &reply); err == nil && reply.Error.Message != "" {
		msg = reply.Error.Message
	}
	if o.apiKey != "" {
		msg = strings.ReplaceAll(msg, o.apiKey, "[redacted]")
	}
	return fmt.Errorf("openrouter: HTTP %d: %s", status, msg)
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
