package drafting_test

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

const (
	socialHandle = "in/alex-example"
	socialPost   = "https://www.linkedin.com/feed/update/urn:li:activity:101"
)

type socialEnv struct {
	db        *sql.DB
	clk       *clock.Fake
	settings  *settings.Store
	log       *actionlog.Log
	leads     *leads.Service
	signals   *signals.Store
	guard     *safety.Guard
	campaigns *campaign.Service
	messages  *message.Store
	approvals *approval.Service
	llm       *llmtest.Fake
	social    *drafting.Social
}

func newSocialEnv(t *testing.T, replies ...string) socialEnv {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	l := actionlog.New(db, clk)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	ld := leads.New(db, l, clk)
	sg := signals.New(db, l, clk)
	g := safety.New(db, st, l, n, clk, safety.WithSignals(sg))
	cs := campaign.New(db, st, ld, g, l, clk)
	ms := message.New(db, clk)
	ap := approval.New(db, st, l, clk)
	fake := llmtest.NewFake(replies...)
	soc := drafting.NewSocial(db, fake, st, sg, ld, cs, ms, ap, l, clk)
	if err := st.SetProfile(t.Context(), profile); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	return socialEnv{
		db: db, clk: clk, settings: st, log: l, leads: ld, signals: sg, guard: g,
		campaigns: cs, messages: ms, approvals: ap, llm: fake, social: soc,
	}
}

func (e socialEnv) person(t *testing.T, name, handle string) leads.Lead {
	t.Helper()
	var ids []leads.Identity
	if handle != "" {
		ids = append(ids, leads.Identity{Channel: "linkedin", Kind: "handle", Value: handle, Published: true})
	}
	l, _, err := e.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "person", Name: name, Source: "posts", SourceRef: "linkedin:" + handle,
		Identities: ids,
	})
	if err != nil {
		t.Fatalf("Upsert lead: %v", err)
	}
	return l
}

func (e socialEnv) socialCampaign(t *testing.T, name, variantBrief string) int64 {
	t.Helper()
	res, err := e.db.ExecContext(t.Context(), `INSERT INTO campaigns
		(name, segment, source, source_config_json, channel, countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'B', 'posts', '{"phrases":["booking flow"]}', 'linkedin', '[]', 10, 0, 'active', 0)`, name)
	if err != nil {
		t.Fatalf("inserting campaign: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	if _, err := e.db.ExecContext(t.Context(),
		`INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'default', ?, 1)`,
		id, variantBrief); err != nil {
		t.Fatalf("inserting variant: %v", err)
	}
	return id
}

func (e socialEnv) record(t *testing.T, sg signals.Signal) int64 {
	t.Helper()
	if sg.Channel == "" {
		sg.Channel = "linkedin"
	}
	if sg.At.IsZero() {
		sg.At = e.clk.Now()
	}
	id, _, err := e.signals.Record(t.Context(), sg)
	if err != nil {
		t.Fatalf("Record signal: %v", err)
	}
	return id
}

func (e socialEnv) run(t *testing.T) {
	t.Helper()
	if err := e.social.HandleSocial(t.Context(), nil); err != nil {
		t.Fatalf("HandleSocial: %v", err)
	}
}

func socialReply(t *testing.T, body string, missing ...string) string {
	t.Helper()
	if missing == nil {
		missing = []string{}
	}
	b, err := json.Marshal(map[string]any{"body": body, "missing_facts": missing})
	if err != nil {
		t.Fatalf("encoding social reply: %v", err)
	}
	return string(b)
}

func (e socialEnv) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	es, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return es
}

func (e socialEnv) assertPendingSocial(t *testing.T, leadID, msgID int64) {
	t.Helper()
	items, err := e.approvals.Pending(t.Context())
	if err != nil || len(items) != 1 || items[0].Kind != "social" || items[0].LeadID != leadID || items[0].EnrollmentID != 0 {
		t.Fatalf("pending approvals = %+v, err = %v; want one social item for lead %d", items, err, leadID)
	}
	_, linked, err := e.approvals.Get(t.Context(), items[0].ID)
	if err != nil || len(linked) != 1 || linked[0].ID != msgID {
		t.Errorf("linked messages = %+v, err = %v; want [%d]", linked, err, msgID)
	}
}
