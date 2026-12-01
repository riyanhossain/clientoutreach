package e2e

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

const (
	angleDowntime   = "Preventing espresso downtime with quarterly filter service"
	angleWater      = "Cutting scale repairs with scheduled water filtration"
	angleAlt        = "Replacing espresso seals before rush hour breakdowns"
	step1Brief      = "Reference one quote from their site and offer quarterly preventive espresso maintenance."
	step2Brief      = "Short follow-up asking if preventive maintenance is on their schedule."
	newStep2Brief   = "Ask one direct question about their commercial espresso maintenance schedule and keep it under three sentences."
	rewriteStepJSON = `{"name":"","brief":"` + newStep2Brief + `","missing_facts":[]}`
)

func twoAngleProposal() string {
	return mustJSON(map[string]any{
		"sections": []map[string]any{{
			"channel": "email", "who": "Independent specialty cafes in Springfield running commercial espresso machines",
			"where": map[string]any{
				"places": []map[string]string{{"country": "US", "name": "Springfield"}}, "categories": []string{"amenity=cafe"},
				"overture_categories": []string{}, "phrases": []string{}, "pages": []string{},
			},
			"evidence": campaign.EvidenceQuotes, "fit": "Mentions commercial espresso machines or water filtration scale issues",
			"angles":       []string{angleDowntime, angleWater},
			"steps":        []map[string]any{{"StepNo": 1, "OffsetDays": 0, "Brief": step1Brief}, {"StepNo": 2, "OffsetDays": 3, "Brief": step2Brief}},
			"daily_volume": 10, "stop_when": "They reply or ask to stop", "success": "Booked maintenance call",
		}},
		"missing": []string{},
	})
}

// improveHarness runs a real app instance with an approved two-angle R4 email
// strategy, fake clock, fake model, and fake mail servers.
type improveHarness struct {
	*harness
	model                         *promptModels
	strategies                    *strategy.Service
	campaigns                     *campaign.Service
	experiments                   *experiment.Service
	improve                       *improve.Service
	campaignID, betterID, worseID int64
	fleetToken                    string
	leadSeq                       int
}

func newImproveHarness(t *testing.T, fleetToken string) *improveHarness {
	t.Helper()
	if fleetToken != "" {
		t.Setenv("OUTREACH_FLEET_TOKEN", fleetToken)
		t.Setenv("OUTREACH_BOT_SLOT", "1")
	}
	dir := t.TempDir()
	mapSrv, sitesSrv, model := newStrategyMap(t, nil), newFakeSites(t, nil), newPromptModels()
	model.fakes["strategy.propose"] = llmtest.NewFake(twoAngleProposal())
	model.fakes["draft.fact_check"] = llmtest.NewFake(`{"statements":[]}`)
	h := &harness{
		t: t, ctx: t.Context(), clock: clock.NewFake(start), mail: emailtest.NewServers(t),
		cfg: config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"), Addr: "127.0.0.1:7878"},
	}
	mailCfg := h.mail.Config
	h.opts = app.Options{
		Clock: h.clock, Model: model, Email: &mailCfg, OverpassURL: mapSrv.srv.URL,
		NominatimURL: mapSrv.srv.URL, SiteClient: siteClient(sitesSrv.srv),
		Notify: []notify.Option{notify.WithRunner(noDesktop)},
	}
	h.build()
	t.Cleanup(func() { h.check(h.app.Close(), "closing the app") })
	t.Cleanup(h.requireNoFailedJobs)

	st := h.settings()
	h.check(st.SetProfile(h.ctx, espressoProfile), "setting owner profile")
	h.check(st.Set(h.ctx, "working_hours", workingHours), "setting working hours")
	h.turnOnEmail()
	h.postOK("/brief", url.Values{"brief": {espressoBrief}})

	cs := campaign.New(h.db(), st, h.leads(), h.app.Guard(), h.actions(), h.clock)
	osmSrc := osm.New(h.leads(), h.app.Jobs(), h.clock, osm.WithOverpassURL(mapSrv.srv.URL), osm.WithNominatimURL(mapSrv.srv.URL))
	ss := strategy.New(h.db(), st, model, cs, osmSrc, h.app.Jobs(), h.actions(), h.clock)
	rs := results.New(h.db(), st, h.clock)
	ih := &improveHarness{
		harness: h, model: model, strategies: ss, campaigns: cs,
		experiments: experiment.New(h.db(), rs, h.actions(), h.clock),
		improve:     improve.New(h.db(), cs, rs, ss, model, st, h.actions(), h.clock),
		fleetToken:  fleetToken,
	}
	ih.approveInitialStrategy()
	return ih
}

func (h *improveHarness) setSuggest(replies ...string) { h.useSuggestFake(llmtest.NewFake(replies...)) }

func (h *improveHarness) failSuggest(err error) {
	f := llmtest.NewFake()
	f.FailNext(err)
	h.useSuggestFake(f)
}

func (h *improveHarness) useSuggestFake(f *llmtest.Fake) {
	h.model.mu.Lock()
	h.model.fakes["improve.suggest"] = f
	h.model.mu.Unlock()
}

func (h *improveHarness) approveInitialStrategy() {
	h.t.Helper()
	h.postOK("/strategy/propose", nil)
	h.runOnce()
	v, ok, err := h.strategies.Latest(h.ctx)
	h.check(err, "reading proposed strategy")
	if !ok {
		h.t.Fatal("expected proposed strategy, found none")
	}
	h.postOK("/strategy/"+strconv.FormatInt(v.ID, 10)+"/approve", nil)
	h.runOnce()
	all, err := h.campaigns.List(h.ctx)
	h.check(err, "listing campaigns")
	if len(all) != 1 {
		h.t.Fatalf("campaigns after strategy approval = %d, want 1", len(all))
	}
	h.campaignID = all[0].ID
	_, _, variants := h.campaignState()
	for _, va := range variants {
		switch va.Name {
		case angleDowntime:
			h.betterID = va.ID
		case angleWater:
			h.worseID = va.ID
		}
	}
	if h.betterID == 0 || h.worseID == 0 {
		h.t.Fatalf("variants = %+v, want both strategy angles", variants)
	}
}

func (h *improveHarness) startExperiment() experiment.Experiment {
	h.t.Helper()
	h.advance(time.Hour)
	exp, ok, err := h.experiments.FindRunning(h.ctx, h.campaignID)
	h.check(err, "finding running experiment")
	if !ok {
		h.t.Fatal("expected experiment.watch to start an experiment")
	}
	return exp
}

func (h *improveHarness) getOK(path string) string {
	h.t.Helper()
	return string(h.doGET(path, ""))
}

func (h *improveHarness) doGET(path, auth string) []byte {
	h.t.Helper()
	req := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "http://"+h.cfg.Addr+path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("GET %s answered %d:\n%s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func (h *improveHarness) postRedirect(path string, form url.Values) string {
	h.t.Helper()
	resp := h.post(path, form)
	if resp.StatusCode != http.StatusSeeOther {
		body, _ := io.ReadAll(resp.Body)
		h.t.Fatalf("POST %s answered %s, want 303:\n%s", path, resp.Status, body)
	}
	return resp.Header.Get("Location")
}

func (h *improveHarness) getSummary() fleetclient.Summary {
	h.t.Helper()
	var sum fleetclient.Summary
	h.check(json.Unmarshal(h.doGET("/fleet/v1/summary", "Bearer "+h.fleetToken), &sum), "decoding summary")
	return sum
}

func (h *improveHarness) campaignState() (campaign.Campaign, []campaign.Step, []campaign.Variant) {
	h.t.Helper()
	c, steps, variants, err := h.campaigns.Get(h.ctx, h.campaignID)
	h.check(err, "reading campaign")
	return c, steps, variants
}

func (h *improveHarness) approvedStrategy() strategy.Version {
	h.t.Helper()
	v, ok, err := h.strategies.Approved(h.ctx)
	h.check(err, "reading approved strategy")
	if !ok {
		h.t.Fatal("expected an approved strategy")
	}
	return v
}

func (h *improveHarness) openSuggestions() []improve.Suggestion {
	h.t.Helper()
	list, err := h.improve.List(h.ctx, "open")
	h.check(err, "listing open suggestions")
	return list
}

func (h *improveHarness) actionsByType(typ string) []actionlog.Entry {
	h.t.Helper()
	entries, err := h.actions().List(h.ctx, actionlog.Filter{Types: []string{typ}, Limit: 50})
	h.check(err, "listing "+typ+" actions")
	return entries
}

func (h *improveHarness) seedClearExperiment() {
	h.t.Helper()
	h.advance(24 * time.Hour)
	h.seedArm(h.betterID, 100, 20, 5, 1)
	h.seedArm(h.worseID, 100, 3, 7, 1)
}

func (h *improveHarness) seedArm(variantID int64, total, interested, question, stop int) {
	h.t.Helper()
	now, nowMs, ms := h.clock.Now(), store.Ms(h.clock.Now()), h.messages()
	h.check(store.InTx(h.ctx, h.db(), func(tx *sql.Tx) error {
		for i := range total {
			h.leadSeq++
			host := fmt.Sprintf("cafe-%d.example", h.leadSeq)
			addr, stage, class := "hello@"+host, string(leads.StageContacted), ""
			if i < interested {
				stage, class = string(leads.StagePositive), "interested"
			} else if i < interested+question {
				stage, class = string(leads.StageReplied), "question"
			} else if i < interested+question+stop {
				stage, class = string(leads.StageReplied), "stop"
			}
			res, err := tx.ExecContext(h.ctx, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score, score_reason, source, source_ref, created_at, updated_at) VALUES ('business', ?, ?, ?, 'US', 'Springfield', 'A', ?, 85, 'fit', 'manual', ?, ?, ?)`,
				"Cafe "+strconv.Itoa(h.leadSeq), "http://"+host+"/", host, stage, "seed:"+host, nowMs, nowMs)
			if err != nil {
				return err
			}
			leadID, _ := res.LastInsertId()
			res, err = tx.ExecContext(h.ctx, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'completed', '', ?, ?)`, leadID, h.campaignID, variantID, nowMs, nowMs)
			if err != nil {
				return err
			}
			enID, _ := res.LastInsertId()
			if _, err = ms.InsertTx(h.ctx, tx, message.Message{LeadID: leadID, EnrollmentID: enID, Channel: "email", Direction: message.DirectionOut, StepNo: 1, To: addr, From: h.mail.Config.Address, Subject: "Espresso maintenance", Body: "Quarterly commercial espresso maintenance.", Status: message.StatusSent, SentAt: now, PromptID: "draft.sequence", PromptVersion: 2, Model: "llmtest/fake"}); err != nil {
				return err
			}
			if class != "" {
				if _, err = ms.InsertTx(h.ctx, tx, message.Message{LeadID: leadID, Channel: "email", Direction: message.DirectionIn, To: h.mail.Config.Address, From: addr, Subject: "Re: Espresso maintenance", Body: "Reply text.", Status: message.StatusReceived, Classification: class}); err != nil {
					return err
				}
			}
		}
		return nil
	}), "seeding experiment arm")
}

func (h *improveHarness) createLead(slug string, qualify bool) (leads.Lead, string) {
	h.t.Helper()
	host, addr, ld := slug+".example", "hello@"+slug+".example", h.leads()
	lead, _, err := ld.Upsert(h.ctx, leads.NewLead{Kind: "business", Name: "Cafe " + slug, Website: "http://" + host + "/", Country: "US", City: "Springfield", Segment: "A", Source: "manual", SourceRef: "ref:" + slug})
	h.check(err, "upserting lead "+slug)
	h.check(ld.AddIdentity(h.ctx, leads.Identity{LeadID: lead.ID, Channel: "email", Kind: "email", Value: addr, Published: true}), "adding identity")
	if qualify {
		h.check(ld.SetScore(h.ctx, lead.ID, 85, "fit"), "scoring lead")
		h.check(ld.SetStage(h.ctx, lead.ID, leads.StageQualified, "scored"), "qualifying lead")
	}
	return lead, addr
}

func (h *improveHarness) submitSequence(leadID, variantID int64, addr, b1, b2 string) (enID, itemID, m2 int64) {
	h.t.Helper()
	nowMs := store.Ms(h.clock.Now())
	res, err := h.db().ExecContext(h.ctx, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', ?, ?)`, leadID, h.campaignID, variantID, nowMs, nowMs)
	h.check(err, "inserting enrollment")
	enID, _ = res.LastInsertId()
	ms := h.messages()
	draft := func(step int, subj, body string) int64 {
		id, err := ms.Insert(h.ctx, message.Message{LeadID: leadID, EnrollmentID: enID, Channel: "email", Direction: message.DirectionOut, StepNo: step, To: addr, From: h.mail.Config.Address, Subject: subj, Body: body, Status: message.StatusDraft, PromptID: "draft.sequence", PromptVersion: 2, Model: "llmtest/fake"})
		h.check(err, "inserting draft")
		return id
	}
	m1, m2 := draft(1, "Espresso maintenance", b1), draft(2, "Follow-up", b2)
	itemID, err = h.app.Approvals().Submit(h.ctx, approval.Item{Kind: "sequence", EnrollmentID: enID, LeadID: leadID}, []int64{m1, m2})
	h.check(err, "submitting approval item")
	return enID, itemID, m2
}

func (h *improveHarness) seedOwnerDecisions(decided, editedStep2, rejected int, rejectReason string) {
	h.t.Helper()
	ap, nowMs := h.app.Approvals(), store.Ms(h.clock.Now())
	complete := func(enID int64) {
		_, err := h.db().ExecContext(h.ctx, `UPDATE enrollments SET status = 'completed', updated_at = ? WHERE id = ?`, nowMs, enID)
		h.check(err, "completing seeded enrollment")
		_, err = h.db().ExecContext(h.ctx, `UPDATE messages SET status = 'sent', sent_at = ? WHERE enrollment_id = ? AND status = 'approved'`, nowMs, enID)
		h.check(err, "marking seeded messages sent")
	}
	for i := range decided {
		h.leadSeq++
		lead, addr := h.createLead(fmt.Sprintf("decided-%d", h.leadSeq), false)
		enID, itemID, m2 := h.submitSequence(lead.ID, h.betterID, addr, "Step 1 draft body for espresso maintenance.", "Long wordy follow-up draft about preventive espresso servicing.")
		if i < editedStep2 {
			h.check(ap.EditMessage(h.ctx, m2, "Quick check-in", "Are you looking for quarterly espresso maintenance this month?"), "editing step 2")
			h.check(ap.Approve(h.ctx, itemID), "approving edited item")
			complete(enID)
		} else if i < editedStep2+rejected {
			h.check(ap.Reject(h.ctx, itemID, rejectReason), "rejecting item")
		} else {
			h.check(ap.Approve(h.ctx, itemID), "approving unchanged item")
			complete(enID)
		}
	}
}

func (h *improveHarness) seedApprovedSequence(slug string, variantID int64) (leadID, enrollmentID int64) {
	h.t.Helper()
	lead, addr := h.createLead(slug, true)
	f := "\n\n" + message.Footer(espressoProfile)
	enID, itemID, _ := h.submitSequence(lead.ID, variantID, addr, "We service commercial espresso machines quarterly."+f, "Checking back on quarterly preventive maintenance."+f)
	h.check(h.app.Approvals().Approve(h.ctx, itemID), "approving inflight sequence")
	return lead.ID, enID
}

func (h *improveHarness) seedQualifiedLead(slug string) leads.Lead {
	h.t.Helper()
	lead, _ := h.createLead(slug, true)
	h.check(store.InTx(h.ctx, h.db(), func(tx *sql.Tx) error {
		return evidence.Add(h.ctx, tx, evidence.Quote{LeadID: lead.ID, PageURL: "http://" + slug + ".example/", Quote: "We run two multi-group commercial espresso machines every weekday.", BearsOn: "what", FoundAt: h.clock.Now()})
	}), "adding evidence quote")
	return lead
}

type invariantSnapshot struct {
	strategyVersions, trustStreak int
	approved                      strategy.Version
	campaign                      campaign.Campaign
	steps                         []campaign.Step
	variants                      []campaign.Variant
	caps                          []settings.Cap
	budgetMicros                  int64
	mailboxes                     []pool.Mailbox
	countries                     []settings.Country
	trustLevel                    string
}

func (h *improveHarness) snapshot() invariantSnapshot {
	h.t.Helper()
	var s invariantSnapshot
	var err error
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM strategies`).Scan(&s.strategyVersions), "counting strategies")
	s.approved = h.approvedStrategy()
	s.campaign, s.steps, s.variants = h.campaignState()
	h.check(h.settings().Get(h.ctx, "caps", &s.caps), "reading caps")
	s.budgetMicros, err = h.settings().DailyBudgetMicros(h.ctx)
	h.check(err, "reading budget")
	s.mailboxes, err = h.pool().List(h.ctx)
	h.check(err, "listing mailboxes")
	s.countries, err = h.settings().Countries(h.ctx)
	h.check(err, "listing countries")
	s.trustLevel, s.trustStreak, err = h.app.Approvals().Trust(h.ctx, h.campaignID)
	h.check(err, "reading trust")
	return s
}
