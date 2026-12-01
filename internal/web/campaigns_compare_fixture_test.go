package web_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

type compareFixture struct {
	campaignFixture
	results *results.Service
	nextSeq int
}

func newCompareFixture(t *testing.T) *compareFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk, safety.WithRand(rand.New(halfway{})))
	ld := leads.New(db, log, clk)
	campaigns := campaign.New(db, st, ld, g, log, clk)
	approvals := approval.New(db, st, log, clk)
	res := results.New(db, st, clk)

	places := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(places.Close)
	src := osm.New(ld, q, clk, osm.WithNominatimURL(places.URL), osm.WithOverpassURL(places.URL))

	mail := emailtest.NewServers(t)
	cfg := mail.Config
	cfg.Clock = clk
	messages := message.New(db, clk)

	srv := httptest.NewServer(web.New(web.Deps{
		DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Leads: ld, Guard: g, Approvals: approvals, Notifier: n,
		Campaigns: campaigns, OSM: src, Email: email.New(cfg),
		Messages: messages, Results: res,
	}).Handler())
	t.Cleanup(srv.Close)

	return &compareFixture{
		campaignFixture: campaignFixture{
			fixture:   fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
			guard:     g,
			leads:     ld,
			campaigns: campaigns,
			messages:  messages,
			mail:      mail,
			approvals: approvals,
		},
		results: res,
	}
}

func (f *compareFixture) saveEmail(t *testing.T, name, status, area string) (campaign.Campaign, int64) {
	t.Helper()
	var raw json.RawMessage
	src := "manual"
	if area != "" {
		b, err := json.Marshal(campaign.SourceConfig{
			Areas:      []osm.Area{{Country: "US", Name: area, OSMAreaID: austinAreaID}},
			Categories: []string{"amenity=dentist"},
			Evidence:   campaign.EvidenceSiteCheck,
		})
		if err != nil {
			t.Fatalf("encoding source config: %v", err)
		}
		src, raw = "osm", b
	}
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: name, Segment: "A", Source: src, SourceConfig: raw,
		Channel: "email", Countries: []string{"US"}, DailyCap: 10, MinScore: 50, Status: status,
	}, nil, nil)
	if err != nil {
		t.Fatalf("saving email campaign %q: %v", name, err)
	}
	return c, f.variantID(t, c.ID, "default")
}

func (f *compareFixture) saveLinkedIn(t *testing.T, name, status string, phrases ...string) (campaign.Campaign, int64) {
	t.Helper()
	raw, err := json.Marshal(struct {
		Phrases []string `json:"phrases"`
	}{Phrases: phrases})
	if err != nil {
		t.Fatalf("encoding posts config: %v", err)
	}
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: name, Segment: "B", Source: "posts", SourceConfig: raw,
		Channel: "linkedin", DailyCap: 10, MinScore: 0, Status: status,
	}, nil, nil)
	if err != nil {
		t.Fatalf("saving LinkedIn campaign %q: %v", name, err)
	}
	return c, f.variantID(t, c.ID, "default")
}

type seedLead struct {
	enrolledDaysAgo int
	sentDaysAgo     int // -1 means never sent
	replyClass      string
	stage           leads.Stage
	costMicros      int64
}

func (f *compareFixture) seed(t *testing.T, campaignID, variantID int64, channel string, s seedLead) {
	t.Helper()
	f.nextSeq++
	n := f.nextSeq
	stage := s.stage
	if stage == "" {
		stage = leads.StageContacted
	}
	l, _, err := f.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "business", Name: fmt.Sprintf("Example Lead %d", n),
		Website: fmt.Sprintf("https://lead%d.example.com", n),
		Country: "US", Segment: "A", Source: "manual",
		SourceRef: fmt.Sprintf("lead%d.example.com", n),
	})
	if err != nil {
		t.Fatalf("adding lead: %v", err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE leads SET stage = ? WHERE id = ?`, stage, l.ID); err != nil {
		t.Fatalf("setting lead stage: %v", err)
	}
	enrolledAt := f.clk.Now().AddDate(0, 0, -s.enrolledDaysAgo)
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO enrollments
		(lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at)
		VALUES (?, ?, ?, 'active', '', ?, ?)`,
		l.ID, campaignID, variantID, store.Ms(enrolledAt), store.Ms(enrolledAt))
	if err != nil {
		t.Fatalf("enrolling lead: %v", err)
	}
	enrID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("enrolment id: %v", err)
	}
	if s.sentDaysAgo >= 0 {
		sentAt := f.clk.Now().AddDate(0, 0, -s.sentDaysAgo)
		_, err := f.db.ExecContext(t.Context(), `INSERT INTO messages
			(lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr, subject, body, status, sent_at,
			external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
			VALUES (?, ?, ?, 'out', 1, 'owner@example.com', 'bot@example.com', 'Hello', 'Body', 'sent', ?, '', '',
			'draft.sequence', 1, '', '', ?)`,
			l.ID, enrID, channel, store.Ms(sentAt), store.Ms(sentAt))
		if err != nil {
			t.Fatalf("inserting sent message: %v", err)
		}
		if s.replyClass != "" {
			replyAt := sentAt.Add(2 * time.Hour)
			_, err := f.db.ExecContext(t.Context(), `INSERT INTO messages
				(lead_id, channel, direction, to_addr, from_addr, subject, body, status,
				external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
				VALUES (?, ?, 'in', 'bot@example.com', 'owner@example.com', 'Re: Hello', 'Reply', 'received',
				'', '', '', 0, '', ?, ?)`,
				l.ID, channel, s.replyClass, store.Ms(replyAt))
			if err != nil {
				t.Fatalf("inserting reply: %v", err)
			}
		}
	}
	if s.costMicros > 0 {
		_, err := f.db.ExecContext(t.Context(), `INSERT INTO llm_calls
			(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens, cost_micros, duration_ms, lead_id, status, error)
			VALUES (?, 'draft', 'test-model', 'draft.sequence', 1, 100, 50, ?, 500, ?, 'ok', '')`,
			store.Ms(enrolledAt), s.costMicros, l.ID)
		if err != nil {
			t.Fatalf("inserting llm_call: %v", err)
		}
	}
}
