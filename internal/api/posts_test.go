package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
)

type postsAPI struct {
	h        http.Handler
	agents   []fleet.Agent
	week     string
	postID   int64
	target   int64
	services app.Services
}

func newPostsAPI(t *testing.T) postsAPI {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	clk := clock.NewFake(time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC))
	reg, err := fleet.Open(ctx, filepath.Join(dir, "registry.db"), clk)
	if err != nil {
		t.Fatalf("opening registry: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	browsers := fleetapp.New(fleetapp.Config{}, reg, clk, &http.Client{})
	h := host.New(host.Config{DataDir: dir}, reg, host.Deps{
		Local: fleetclient.LocalDeps{Registry: reg, Browsers: browsers},
		Options: func(string) app.Options {
			return app.Options{Clock: clk, Model: llmtest.NewFake(), Notify: []notify.Option{
				notify.WithRunner(func(string, ...string) error { return nil }),
			}}
		},
	}, clk)
	var agents []fleet.Agent
	for _, name := range []string{"Posts A", "Posts B"} {
		agentRow, err := reg.CreateAgent(ctx, name, "grow_audience")
		if err != nil {
			t.Fatalf("creating agent: %v", err)
		}
		if err := h.Start(ctx, agentRow.ID); err != nil {
			t.Fatalf("starting agent %s: %v", agentRow.ID, err)
		}
		agents = append(agents, agentRow)
	}
	t.Cleanup(func() {
		for _, agentRow := range agents {
			_ = h.Stop(context.Background(), agentRow.ID)
		}
	})
	svc, ok := h.Agent(agents[0].ID)
	if !ok {
		t.Fatal("agent A is not running")
	}
	services := svc.Services()
	if err := services.Settings.SetPublishNetworks(ctx, []string{"bluesky"}); err != nil {
		t.Fatalf("setting test publishing network: %v", err)
	}
	postsWeek := "2026-12-07"
	handler := New(Deps{
		Agents: h, Gate: func(next http.Handler) http.Handler { return next },
		Auth: fakeAuth{}, UI: fstest.MapFS{"index.html": {Data: []byte("app")}}, Clock: clk,
	})
	return postsAPI{h: handler, agents: agents, week: postsWeek, services: services}
}

func (f *postsAPI) addPost(t *testing.T, body string, missing []string) int64 {
	t.Helper()
	scheduled := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)
	if err := f.services.Posts.InsertDrafts(t.Context(), f.week, []posts.Post{{
		Body: body, ScheduledAt: scheduled, Networks: []string{"bluesky"}, Missing: missing,
	}}); err != nil {
		t.Fatalf("inserting test post: %v", err)
	}
	got, err := f.services.Posts.Week(t.Context(), f.week)
	if err != nil {
		t.Fatalf("reading test week: %v", err)
	}
	f.postID = got[len(got)-1].ID
	_, targets, err := f.services.Posts.Get(t.Context(), f.postID)
	if err != nil {
		t.Fatalf("reading test targets: %v", err)
	}
	f.target = targets[0].ID
	return f.postID
}

func (f postsAPI) request(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func TestApproveWeekAsToday(t *testing.T) {
	f := newPostsAPI(t)
	f.addPost(t, "A clean post for the week.", nil)
	cleanID := f.postID
	f.addPost(t, "A post awaiting a missing fact.", []string{"launch date"})
	blockedID := f.postID

	rec := f.request(t, http.MethodPost, fmt.Sprintf("/api/agents/%s/posts/week/%s/approve", f.agents[0].ID, f.week), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve week status = %d, body %s", rec.Code, rec.Body)
	}
	var result struct {
		Approved int `json:"approved"`
	}
	apitest.JSON(t, rec, &result)
	if result.Approved != 1 {
		t.Fatalf("approved = %d, want 1", result.Approved)
	}
	clean, _, err := f.services.Posts.Get(t.Context(), cleanID)
	if err != nil {
		t.Fatalf("reading clean post: %v", err)
	}
	blocked, _, err := f.services.Posts.Get(t.Context(), blockedID)
	if err != nil {
		t.Fatalf("reading blocked post: %v", err)
	}
	if clean.Status != "approved" || blocked.Status != "draft" {
		t.Errorf("statuses = %q and %q, want approved and draft", clean.Status, blocked.Status)
	}
}

func TestEditKeepsOriginalBody(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "The original draft body.", nil)
	for _, body := range []string{"First revised body.", "Second revised body."} {
		rec := f.request(t, http.MethodPost, fmt.Sprintf("/api/agents/%s/posts/%d/edit", f.agents[0].ID, id), map[string]string{"body": body})
		if rec.Code != http.StatusOK {
			t.Fatalf("edit status = %d, body %s", rec.Code, rec.Body)
		}
	}
	got, _, err := f.services.Posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading edited post: %v", err)
	}
	if got.Body != "Second revised body." || got.OriginalBody != "The original draft body." {
		t.Errorf("post body/original = %q/%q, want second revision/original draft", got.Body, got.OriginalBody)
	}
}

func TestHandedOverPostCannotBeEdited(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "Already handed to the publisher.", nil)
	if err := f.services.Posts.Approve(t.Context(), id); err != nil {
		t.Fatalf("approving post: %v", err)
	}
	if err := f.services.Posts.MarkHandedOver(t.Context(), f.target, "example-external-id"); err != nil {
		t.Fatalf("marking post handed over: %v", err)
	}
	rec := f.request(t, http.MethodPost, fmt.Sprintf("/api/agents/%s/posts/%d/edit", f.agents[0].ID, id), map[string]string{"body": "Too late."})
	if rec.Code != http.StatusConflict {
		t.Fatalf("edit handed-over post status = %d, body %s; want 409", rec.Code, rec.Body)
	}
	got, _, err := f.services.Posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading handed-over post: %v", err)
	}
	if got.Body != "Already handed to the publisher." || got.Status != "approved" {
		t.Errorf("handed-over post changed: body=%q status=%q", got.Body, got.Status)
	}
}

func TestRejectPostAllowsNoReason(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "A draft without a rejection note.", nil)
	rec := f.request(t, http.MethodPost, fmt.Sprintf("/api/agents/%s/posts/%d/reject", f.agents[0].ID, id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reject without a reason status = %d, body %s", rec.Code, rec.Body)
	}
	got, _, err := f.services.Posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading rejected post: %v", err)
	}
	if got.Status != "rejected" {
		t.Errorf("status = %q, want rejected", got.Status)
	}
}

func TestCancelPostCancelsWaitingTargets(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "A scheduled post that the owner withdrew.", nil)
	rec := f.request(t, http.MethodPost, fmt.Sprintf("/api/agents/%s/posts/%d/cancel", f.agents[0].ID, id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, body %s", rec.Code, rec.Body)
	}
	got, targets, err := f.services.Posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading cancelled post: %v", err)
	}
	if got.Status != "cancelled" || len(targets) != 1 || targets[0].Status != "cancelled" {
		t.Errorf("cancelled post and targets = %q/%+v", got.Status, targets)
	}
}

func TestPostsIncludesDecisionReasonsBeyondActionLogPage(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "A rejected draft with a saved reason.", nil)
	if _, err := f.services.Log.Record(t.Context(), actionlog.Entry{
		Type: actionlog.PostRejected, Reason: "Keep this reason.", Detail: map[string]any{"post_id": id},
	}); err != nil {
		t.Fatalf("recording post rejection: %v", err)
	}
	for i := 0; i < 1000; i++ {
		if _, err := f.services.Log.Record(t.Context(), actionlog.Entry{
			Type: actionlog.PostCancelled, Reason: "Unrelated action.", Detail: map[string]any{"post_id": id + 1},
		}); err != nil {
			t.Fatalf("recording unrelated action %d: %v", i, err)
		}
	}

	rec := f.request(t, http.MethodGet,
		fmt.Sprintf("/api/agents/%s/posts?week=%s", f.agents[0].ID, f.week), nil)
	var week postsWeekResponse
	apitest.JSON(t, rec, &week)
	if len(week.Posts) != 1 || week.Posts[0].Reason != "Keep this reason." {
		t.Fatalf("post reason = %+v, want saved reason", week.Posts)
	}
}

func TestPostsRoutesAreAgentScoped(t *testing.T) {
	f := newPostsAPI(t)
	id := f.addPost(t, "Marker visible only to agent A.", nil)
	apiPath := fmt.Sprintf("/api/agents/{id}/posts?week=%s", f.week)
	apitest.CrossAgent(t, f.h, apiPath, f.agents[0].ID, f.agents[1].ID, "Marker visible only to agent A.")
	rec := f.request(t, http.MethodGet, strings.Replace(apiPath, "{id}", f.agents[0].ID, 1), nil)
	var week postsWeekResponse
	apitest.JSON(t, rec, &week)
	if len(week.Networks) != 1 || week.Networks[0] != "bluesky" ||
		len(week.Posts) != 1 || week.Posts[0].Targets[0].Status != "waiting" ||
		len(week.Posts[0].Lengths) != 1 || week.Posts[0].Lengths[0].Network != "bluesky" {
		t.Fatalf("week response omitted post networks, states, or character counts: %+v", week)
	}
	if week.Posts[0].Missing == nil || week.Posts[0].Problems == nil {
		t.Errorf("empty missing/problems fields should be arrays, got missing=%v problems=%v", week.Posts[0].Missing, week.Posts[0].Problems)
	}
	if week.Posts[0].Lengths[0].Count != len([]rune("Marker visible only to agent A.")) {
		t.Errorf("character count = %d, want %d", week.Posts[0].Lengths[0].Count, len([]rune("Marker visible only to agent A.")))
	}

	base := fmt.Sprintf("/api/agents/%s/posts", f.agents[1].ID)
	for _, tc := range []struct {
		name, path string
		body       any
	}{
		{"edit", fmt.Sprintf("%s/%d/edit", base, id), map[string]string{"body": "Agent B edit."}},
		{"reject", fmt.Sprintf("%s/%d/reject", base, id), map[string]string{"reason": "not suitable"}},
		{"cancel", fmt.Sprintf("%s/%d/cancel", base, id), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(t, http.MethodPost, tc.path, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Errorf("POST %s = %d, want 404: %s", tc.path, rec.Code, rec.Body)
			}
		})
	}
	weekPath := fmt.Sprintf("%s/week/%s/approve", base, f.week)
	if rec := f.request(t, http.MethodPost, weekPath, nil); rec.Code != http.StatusOK {
		t.Errorf("POST %s = %d, want 200: %s", weekPath, rec.Code, rec.Body)
	}

	got, _, err := f.services.Posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading agent A's post: %v", err)
	}
	if got.Body != "Marker visible only to agent A." || got.Status != "draft" {
		t.Errorf("agent B's requests changed agent A's post: %+v", got)
	}
	if !strings.Contains(f.request(t, http.MethodGet, strings.Replace(apiPath, "{id}", f.agents[0].ID, 1), nil).Body.String(), "Marker visible only to agent A.") {
		t.Fatal("agent A's list lost its marker")
	}
}
