package campaign_test

import (
	"database/sql"
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// t0 is Monday 16 November 2026 at 10:00 UTC.
var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

// env is a campaign service over a fresh database, with the packages around it.
type env struct {
	db       *sql.DB
	clock    *clock.Fake
	log      *actionlog.Log
	guard    *safety.Guard
	messages *message.Store
	dns      *fakeDNS
	svc      *campaign.Service
}

// newEnv returns an env whose clock starts at t0, with the countries seeded,
// working hours in UTC, variant choice drawn from a fixed seed, and the
// recipient check reading DNS from a fake.
func newEnv(t *testing.T) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	l := actionlog.New(db, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, l, n, c)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	err := st.Set(t.Context(), "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}})
	if err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	dns := &fakeDNS{}
	svc := campaign.New(db, st, leads.New(db, l, c), g, l, c, campaign.WithRand(rand.New(rand.NewPCG(1, 2))),
		campaign.WithRecipientCheck(mailcheck.New(dns)))
	return env{db: db, clock: c, log: l, guard: g, messages: message.New(db, c), dns: dns, svc: svc}
}

// validCampaign is an active Segment A email campaign that Save accepts.
func validCampaign(name string) campaign.Campaign {
	return campaign.Campaign{Name: name, Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US", "CA", "GB"}, DailyCap: 50, MinScore: 60, Status: "active"}
}

// campaign saves c with the default steps and variant and returns it.
func (e env) campaign(t *testing.T, c campaign.Campaign) campaign.Campaign {
	t.Helper()
	saved, err := e.svc.Save(t.Context(), c, nil, nil)
	if err != nil {
		t.Fatalf("saving campaign %q: %v", c.Name, err)
	}
	return saved
}

// leadSpec describes a lead; zero fields take the values of an eligible
// lead: Segment A, qualified, in the US, score 80, with a published email.
type leadSpec struct {
	name, segment, stage, country string
	score                         int
	noEmail                       bool
	email                         string // "": info@<name>.example.com
}

// lead stores s and returns its id. Its address is s.email, or else
// info@<name>.example.com.
func (e env) lead(t *testing.T, s leadSpec) int64 {
	t.Helper()
	if s.segment == "" {
		s.segment = "A"
	}
	if s.stage == "" {
		s.stage = "qualified"
	}
	if s.country == "" {
		s.country = "US"
	}
	if s.score == 0 {
		s.score = 80
	}
	domain := s.name + ".example.com"
	now := store.Ms(e.clock.Now())
	id := e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score,
		score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', ?, ?, ?, ?, '', ?, ?, ?, '', 'manual', ?, ?, ?)`,
		s.name, "https://"+domain, domain, s.country, s.segment, s.stage, s.score, s.name, now, now)
	if s.email == "" {
		s.email = emailOf(s.name)
	}
	if !s.noEmail {
		e.exec(t, `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
			VALUES (?, 'email', 'email', ?, ?, 1)`, id, s.email, s.email)
	}
	return id
}

func emailOf(name string) string { return "info@" + name + ".example.com" }

// exec runs a statement and returns the last inserted id.
func (e env) exec(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	res, err := e.db.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id: %v", err)
	}
	return id
}

// count returns the single integer query selects.
func (e env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// enrolledNames returns the names of the leads enrolled in campaignID, in
// enrolment order.
func (e env) enrolledNames(t *testing.T, campaignID int64) []string {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT l.name FROM enrollments e JOIN leads l ON l.id = e.lead_id
		WHERE e.campaign_id = ? ORDER BY e.id`, campaignID)
	if err != nil {
		t.Fatalf("listing enrolments: %v", err)
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scanning enrolment: %v", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing enrolments: %v", err)
	}
	return names
}

// runEnroll runs the campaign.enroll handler with the payload a schedule gives it.
func (e env) runEnroll(t *testing.T) {
	t.Helper()
	if err := e.svc.HandleEnroll(t.Context(), json.RawMessage("null")); err != nil {
		t.Fatalf("campaign.enroll: %v", err)
	}
}

func sameStrings(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }
