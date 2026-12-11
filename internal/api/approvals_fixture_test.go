package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Agent A holds the data; agent B is empty, for the cross-agent checks.
const (
	agentA = "ag_aaaaaaaaaaaa"
	agentB = "ag_bbbbbbbbbbbb"
)

// approvalsT0 is a Monday morning in UTC, the owner's timezone in these tests.
var approvalsT0 = time.Date(2026, 11, 16, 11, 42, 0, 0, time.UTC)

// approvalsProfile is the owner every approvals test drafts for.
var approvalsProfile = settings.OwnerProfile{Name: "Sam Example", BusinessName: "Example Studio",
	BusinessAddress: "1 Example Street, Springfield", BookingURL: "https://book.example.com/call"}

// approvalsFixture is the API over two real agents built on temporary data
// directories, reaching no network.
type approvalsFixture struct {
	t   *testing.T
	clk *clock.Fake
	svc app.Services // agent A's
	h   http.Handler
}

func newApprovalsFixture(t *testing.T) approvalsFixture {
	t.Helper()
	clk := clock.NewFake(approvalsT0)
	reg, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "registry.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	agents := apitest.Agents{}
	for _, id := range []string{agentA, agentB} {
		dir := t.TempDir()
		a, err := app.Build(t.Context(), config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"),
			Registry:    fleetclient.Local(fleetclient.LocalDeps{Registry: reg}, id)},
			app.Options{Clock: clk, Model: llmtest.NewFake(),
				Notify: []notify.Option{notify.WithRunner(func(string, ...string) error { return nil })}})
		if err != nil {
			t.Fatalf("building agent %s: %v", id, err)
		}
		t.Cleanup(func() { a.Close() })
		agents[id] = a
	}
	f := approvalsFixture{t: t, clk: clk, svc: agents[agentA].Services(),
		h: New(Deps{Agents: agents, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := f.svc.Settings.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := f.svc.Settings.SetProfile(t.Context(), approvalsProfile); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	return f
}

func (f approvalsFixture) exec(query string, args ...any) int64 {
	f.t.Helper()
	res, err := f.svc.DB.ExecContext(f.t.Context(), query, args...)
	if err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (f approvalsFixture) addLead(n leads.NewLead) leads.Lead {
	f.t.Helper()
	if n.Kind == "" {
		n.Kind = "business"
	}
	n.Source, n.SourceRef = "test", n.Name
	l, _, err := f.svc.Leads.Upsert(f.t.Context(), n)
	if err != nil {
		f.t.Fatalf("adding lead %q: %v", n.Name, err)
	}
	return l
}

func (f approvalsFixture) addMessage(m message.Message) int64 {
	f.t.Helper()
	if m.Channel == "" {
		m.Channel = "email"
	}
	id, err := f.svc.Messages.Insert(f.t.Context(), m)
	if err != nil {
		f.t.Fatalf("inserting message: %v", err)
	}
	return id
}

// addSequenceItem queues a three-step sequence (days 0, 4 and 10) for lead,
// each body ending with the footer, and returns the item and message IDs.
func (f approvalsFixture) addSequenceItem(lead leads.Lead) (int64, []int64) {
	f.t.Helper()
	_, enrollmentID, ids := f.addSequenceDrafts(lead)
	itemID, err := f.svc.Approvals.Submit(f.t.Context(), approval.Item{Kind: "sequence", EnrollmentID: enrollmentID,
		LeadID: lead.ID}, ids)
	if err != nil {
		f.t.Fatalf("submitting sequence: %v", err)
	}
	return itemID, ids
}

// addSequenceDrafts stores a campaign of its own for lead and the drafts of
// a three-step sequence, and returns the campaign, enrolment and message IDs.
func (f approvalsFixture) addSequenceDrafts(lead leads.Lead) (int64, int64, []int64) {
	f.t.Helper()
	now := store.Ms(f.clk.Now())
	campaignID := f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'osm', '{}', 'email', '["US"]', 20, 50, 'active', ?)`, "Clinics for "+lead.Name, now)
	for i, offset := range []int{0, 4, 10} {
		f.exec(`INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, ?, ?, 'Brief.')`,
			campaignID, i+1, offset)
	}
	variantID := f.exec(`INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'Lead with the phone layout', 'Brief.', 1)`, campaignID)
	enrollmentID := f.exec(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason,
		created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', ?, ?)`, lead.ID, campaignID, variantID, now, now)
	var ids []int64
	for step := 1; step <= 3; step++ {
		ids = append(ids, f.addMessage(message.Message{LeadID: lead.ID, EnrollmentID: enrollmentID,
			Direction: message.DirectionOut, StepNo: step, To: "info@example.com", From: "sam@example.com",
			Subject: fmt.Sprintf("Step %d subject", step),
			Body:    fmt.Sprintf("Drafted step %d.", step) + message.Footer(approvalsProfile), Status: message.StatusDraft}))
	}
	return campaignID, enrollmentID, ids
}

// addReplyItem stores an inbound reply from lead, classified as the inbox
// does, and queues an urgent drafted answer to it.
func (f approvalsFixture) addReplyItem(lead leads.Lead, summary, theirs, answer string) (int64, int64) {
	f.t.Helper()
	externalID := fmt.Sprintf("<r%d@example.com>", lead.ID)
	inID := f.addMessage(message.Message{LeadID: lead.ID, Direction: message.DirectionIn, To: "sam@example.com",
		From: "owner@example.com", Subject: "Re: Your site", Body: theirs, Status: message.StatusReceived,
		SentAt: f.clk.Now(), ExternalID: externalID, Classification: "interested"})
	if _, err := f.svc.Log.Record(f.t.Context(), actionlog.Entry{Type: actionlog.ReplyClassified, Channel: "email",
		LeadID: lead.ID, Result: actionlog.ResultSuccess, Reason: "interested",
		Detail: map[string]any{"message_id": inID, "class": "interested", "summary": summary}}); err != nil {
		f.t.Fatalf("recording the class: %v", err)
	}
	id := f.addMessage(message.Message{LeadID: lead.ID, Direction: message.DirectionOut, To: "owner@example.com",
		From: "sam@example.com", Subject: "Re: Your site", Body: answer, Status: message.StatusDraft, InReplyTo: externalID})
	itemID, err := f.svc.Approvals.Submit(f.t.Context(), approval.Item{Kind: "reply", LeadID: lead.ID, Urgent: true},
		[]int64{id})
	if err != nil {
		f.t.Fatalf("submitting reply: %v", err)
	}
	return itemID, id
}

// addSpotCheck approves a sequence for lead, trusts its campaign, sends its
// first email and queues it as a spot check, as the trusted path does.
func (f approvalsFixture) addSpotCheck(lead leads.Lead) (int64, []int64) {
	f.t.Helper()
	seqID, ids := f.addSequenceItem(lead)
	if err := f.svc.Approvals.Approve(f.t.Context(), seqID); err != nil {
		f.t.Fatalf("approving the sequence: %v", err)
	}
	var campaignID, enrollmentID int64
	if err := f.svc.DB.QueryRowContext(f.t.Context(), `SELECT e.campaign_id, e.id FROM approval_items i
		JOIN enrollments e ON e.id = i.enrollment_id WHERE i.id = ?`, seqID).Scan(&campaignID, &enrollmentID); err != nil {
		f.t.Fatalf("reading the sequence's campaign: %v", err)
	}
	if err := f.svc.Approvals.SetTrust(f.t.Context(), campaignID, "trusted", "streak"); err != nil {
		f.t.Fatalf("SetTrust: %v", err)
	}
	now := store.Ms(f.clk.Now())
	f.exec(`UPDATE messages SET status = 'sent', sent_at = ? WHERE id = ?`, now, ids[0])
	spotID := f.exec(`INSERT INTO approval_items (kind, enrollment_id, lead_id, urgent, status, reject_reason,
		created_at) VALUES ('spot_check', ?, ?, 0, 'pending', '', ?)`, enrollmentID, lead.ID, now)
	for _, id := range ids {
		f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, spotID, id)
	}
	return spotID, ids
}

func (f approvalsFixture) item(id int64) (approval.Item, []message.Message) {
	f.t.Helper()
	it, ms, err := f.svc.Approvals.Get(f.t.Context(), id)
	if err != nil {
		f.t.Fatalf("getting item %d: %v", id, err)
	}
	return it, ms
}

// do sends a request to agent id's path with body as JSON when it is not nil.
func (f approvalsFixture) do(method, agent, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			f.t.Fatalf("encoding the body: %v", err)
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(method, "/api/agents/"+agent+path, &buf))
	return rec
}

// ok decodes rec into v, failing unless it is 200.
func (f approvalsFixture) ok(rec *httptest.ResponseRecorder, v any) {
	f.t.Helper()
	if rec.Code != http.StatusOK {
		f.t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	apitest.JSON(f.t, rec, v)
}

// errorCode is the code of rec's error, failing unless rec has status.
func (f approvalsFixture) errorCode(rec *httptest.ResponseRecorder, status int) errorBody {
	f.t.Helper()
	var body errorBody
	apitest.JSON(f.t, rec, &body)
	if rec.Code != status {
		f.t.Fatalf("status %d, want %d; body %s", rec.Code, status, rec.Body)
	}
	return body
}
