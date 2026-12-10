package api

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

type agentInput struct {
	Name string `json:"name"`
}

func post(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/api/agents", strings.NewReader(body))
}

func TestReadJSONDecodesABody(t *testing.T) {
	var in agentInput
	if err := readJSON(post(`{"name":"Web clients, Austin"}`), &in); err != nil || in.Name != "Web clients, Austin" {
		t.Errorf("readJSON = %v, %+v", err, in)
	}
}

func TestBodyOver1MBRefused(t *testing.T) {
	var in agentInput
	err := readJSON(post(`{"name":"`+strings.Repeat("x", 1<<20)+`"}`), &in)
	if err == nil || !strings.Contains(err.Error(), "1 MB") {
		t.Errorf("readJSON over 1 MB = %v, want an error naming the limit", err)
	}
}

func TestUnknownFieldRefused(t *testing.T) {
	var in agentInput
	if err := readJSON(post(`{"name":"a","slot":2}`), &in); err == nil {
		t.Error("readJSON accepted a field the route does not take")
	}
}

func TestInvalidAnswers422WithFields(t *testing.T) {
	rec := httptest.NewRecorder()
	invalid(rec, map[string]string{"name": "Say what this agent is for."})
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusUnprocessableEntity || body.Error.Code != "invalid" ||
		body.Error.Fields["name"] != "Say what this agent is for." {
		t.Errorf("got %d %+v", rec.Code, body.Error)
	}
}

func TestInternalErrorHidesDetail(t *testing.T) {
	var logged bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))

	rec := httptest.NewRecorder()
	internalError(rec, post(`{}`), errors.New("opening /data/agents/ag_7k2m9x4qpz3c/outreach.db: disk I/O error"))
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusInternalServerError || body.Error.Code != "internal" {
		t.Errorf("got %d %q, want 500 internal", rec.Code, body.Error.Code)
	}
	if strings.Contains(rec.Body.String(), "disk I/O") {
		t.Errorf("the response %q carries the error's detail", rec.Body)
	}
	if n := strings.Count(logged.String(), "disk I/O error"); n != 1 {
		t.Errorf("the error was logged %d times, want once: %s", n, logged.String())
	}
}
