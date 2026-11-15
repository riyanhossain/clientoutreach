package sitecheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// leadPayload is the payload of sitecheck.run and of the lead.score job it
// enqueues.
type leadPayload struct {
	LeadID int64 `json:"lead_id"`
}

// job runs sitecheck.run.
type job struct {
	db    *sql.DB
	ck    *Checker
	leads *leads.Service
	queue *jobs.Queue
	log   *actionlog.Log
	clock clock.Clock
}

// NewHandler returns the sitecheck.run handler. It checks the lead's website,
// stores the result in site_checks, adds each published address as an email
// identity of the lead (leaving one that belongs to another lead with it),
// records sitecheck.done with the finding codes and enqueues lead.score. A
// lead without a website fails permanently.
func NewHandler(db *sql.DB, ck *Checker, ld *leads.Service, q *jobs.Queue, l *actionlog.Log, c clock.Clock) jobs.Handler {
	j := job{db: db, ck: ck, leads: ld, queue: q, log: l, clock: c}
	return j.run
}

func (j job) run(ctx context.Context, payload json.RawMessage) error {
	var p leadPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding sitecheck.run payload: %w", err))
	}
	lead, err := j.leads.Get(ctx, p.LeadID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if lead.Website == "" {
		return jobs.Permanent(fmt.Errorf("lead %d has no website", lead.ID))
	}

	r, err := j.ck.Check(ctx, lead.Website)
	if err != nil {
		return err
	}
	// AddIdentity runs its own transaction, and the pool's one connection
	// cannot hold two, so addresses are added before the check is stored.
	// Adding one again on a rerun does nothing.
	for _, a := range r.Emails {
		err := j.leads.AddIdentity(ctx, leads.Identity{
			LeadID: lead.ID, Channel: "email", Kind: "email", Value: a, Published: true,
		})
		if err != nil && !errors.Is(err, leads.ErrIdentityTaken) {
			return err
		}
	}
	return store.InTx(ctx, j.db, func(tx *sql.Tx) error { return j.save(ctx, tx, lead.ID, r) })
}

// save stores r, records sitecheck.done and enqueues lead.score, all in tx.
func (j job) save(ctx context.Context, tx *sql.Tx, leadID int64, r Result) error {
	findings, err := json.Marshal(r.Findings)
	if err != nil {
		return fmt.Errorf("encoding findings: %w", err)
	}
	emails, err := json.Marshal(r.Emails)
	if err != nil {
		return fmt.Errorf("encoding emails: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO site_checks
		(lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		leadID, store.Ms(j.clock.Now()), r.FinalURL, r.Status, r.LoadMs, string(findings), string(emails)); err != nil {
		return fmt.Errorf("storing site check of lead %d: %w", leadID, err)
	}

	codes := make([]string, 0, len(r.Findings))
	for _, f := range r.Findings {
		codes = append(codes, f.Code)
	}
	if _, err := j.log.RecordTx(ctx, tx, actionlog.Entry{
		Type: actionlog.SitecheckDone, LeadID: leadID, Detail: map[string]any{"findings": codes},
	}); err != nil {
		return err
	}
	_, err = j.queue.EnqueueTx(ctx, tx, "lead.score", leadPayload{LeadID: leadID},
		jobs.DedupeKey(fmt.Sprintf("score:%d", leadID)))
	return err
}

// Latest returns the newest stored check of lead leadID, and false when the
// lead has none.
func Latest(ctx context.Context, db *sql.DB, leadID int64) (Result, bool, error) {
	var r Result
	var findings, emails string
	err := db.QueryRowContext(ctx, `SELECT final_url, status, load_ms, findings_json, emails_json
		FROM site_checks WHERE lead_id = ? ORDER BY checked_at DESC, id DESC LIMIT 1`, leadID).
		Scan(&r.FinalURL, &r.Status, &r.LoadMs, &findings, &emails)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(findings), &r.Findings)
	}
	if err == nil {
		err = json.Unmarshal([]byte(emails), &r.Emails)
	}
	if err != nil {
		return Result{}, false, fmt.Errorf("reading latest site check of lead %d: %w", leadID, err)
	}
	return r, true, nil
}
