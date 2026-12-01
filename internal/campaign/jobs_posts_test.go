package campaign_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
)

type postsSearchJobPayload struct {
	CampaignID int64  `json:"campaign_id"`
	Phrase     string `json:"phrase"`
}

func TestSourceQueuesOneSearchPerPhraseADay(t *testing.T) {
	e := newEnv(t)
	cfg := json.RawMessage(`{"phrases":["need a booking site","looking for a web designer"]}`)
	active := campaign.Campaign{
		Name: "LinkedIn Posts", Segment: "A", Source: "posts", Channel: "linkedin",
		SourceConfig: cfg, DailyCap: 10, Status: "active",
	}
	c := e.campaign(t, active)

	paused := active
	paused.Name, paused.Status = "Paused Posts", "paused"
	e.campaign(t, paused)

	draft := active
	draft.Name, draft.Status = "Draft Posts", "draft"
	e.campaign(t, draft)

	// Two runs on day 1 queue only one search per phrase.
	for range 2 {
		if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
			t.Fatalf("campaign.source day 1: %v", err)
		}
	}

	readJobs := func() ([]string, []postsSearchJobPayload) {
		t.Helper()
		rows, err := e.db.QueryContext(t.Context(),
			`SELECT dedupe_key, payload_json FROM jobs WHERE kind = 'source.posts.search' ORDER BY id`)
		if err != nil {
			t.Fatalf("listing source.posts.search jobs: %v", err)
		}
		defer rows.Close()
		var keys []string
		var payloads []postsSearchJobPayload
		for rows.Next() {
			var key, body string
			if err := rows.Scan(&key, &body); err != nil {
				t.Fatalf("scanning job: %v", err)
			}
			var p postsSearchJobPayload
			if err := json.Unmarshal([]byte(body), &p); err != nil {
				t.Fatalf("decoding payload %s: %v", body, err)
			}
			keys = append(keys, key)
			payloads = append(payloads, p)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("listing jobs: %v", err)
		}
		return keys, payloads
	}

	keys, payloads := readJobs()
	day1 := t0.Format(time.DateOnly)
	wantKeysDay1 := []string{
		fmt.Sprintf("posts:%d:need a booking site:%s", c.ID, day1),
		fmt.Sprintf("posts:%d:looking for a web designer:%s", c.ID, day1),
	}
	if !sameStrings(keys, wantKeysDay1) {
		t.Fatalf("day 1 dedupe keys = %v, want %v", keys, wantKeysDay1)
	}
	if len(payloads) != 2 || payloads[0] != (postsSearchJobPayload{c.ID, "need a booking site"}) ||
		payloads[1] != (postsSearchJobPayload{c.ID, "looking for a web designer"}) {
		t.Fatalf("day 1 payloads = %+v", payloads)
	}

	// Next day queues a fresh search per phrase, even while day 1's jobs remain queued.
	e.clock.Advance(24 * time.Hour)
	for range 2 {
		if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
			t.Fatalf("campaign.source day 2: %v", err)
		}
	}

	keys, _ = readJobs()
	day2 := t0.Add(24 * time.Hour).Format(time.DateOnly)
	wantKeys := append(wantKeysDay1,
		fmt.Sprintf("posts:%d:need a booking site:%s", c.ID, day2),
		fmt.Sprintf("posts:%d:looking for a web designer:%s", c.ID, day2),
	)
	if !sameStrings(keys, wantKeys) {
		t.Fatalf("day 2 dedupe keys = %v, want %v", keys, wantKeys)
	}
}

func TestEnrolSkipsBrowserCampaigns(t *testing.T) {
	e := newEnv(t)
	browserCamp := e.campaign(t, campaign.Campaign{
		Name: "LinkedIn Posts", Segment: "A", Source: "posts", Channel: "linkedin",
		SourceConfig: json.RawMessage(`{"phrases":["need a designer"]}`),
		Countries:    []string{"US"}, DailyCap: 10, MinScore: 60, Status: "active",
	})
	emailCamp := e.campaign(t, validCampaign("Email"))
	e.lead(t, leadSpec{name: "qualified"})

	// Explicit campaign_id targeting the browser campaign enrols nobody.
	payload := json.RawMessage(fmt.Sprintf(`{"campaign_id":%d}`, browserCamp.ID))
	if err := e.svc.HandleEnroll(t.Context(), payload); err != nil {
		t.Fatalf("campaign.enroll for browser campaign: %v", err)
	}
	if got := e.enrolledNames(t, browserCamp.ID); len(got) != 0 {
		t.Fatalf("enrolled in browser campaign = %v, want none", got)
	}

	// Running across all active campaigns enrols only in the email campaign.
	e.runEnroll(t)
	if got := e.enrolledNames(t, browserCamp.ID); len(got) != 0 {
		t.Fatalf("enrolled in browser campaign after full run = %v, want none", got)
	}
	if got := e.enrolledNames(t, emailCamp.ID); !sameStrings(got, []string{"qualified"}) {
		t.Fatalf("enrolled in email campaign = %v, want [qualified]", got)
	}
}
