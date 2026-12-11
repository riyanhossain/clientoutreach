package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// leadsPerPage is how many leads one page of the Leads screen lists.
const leadsPerPage = 50

// maxImportBytes is the largest CSV file the Leads screen imports.
const maxImportBytes = 5 << 20

// allStages lists every stage in pipeline order, then the exit stages.
var allStages = []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted, leads.StageReplied,
	leads.StagePositive, leads.StageCallBooked, leads.StageWon, leads.StageLost, leads.StageDisqualified,
	leads.StageDoNotContact}

type leadsPage struct {
	Summary   leadsSummary  `json:"summary"`
	Total     int           `json:"total"` // the leads matching the filters, on every page
	Page      int           `json:"page"`
	PerPage   int           `json:"per_page"`
	Stages    []stageOption `json:"stages"`
	Segments  []string      `json:"segments"`
	Countries []string      `json:"countries"`
	Leads     []leadRow     `json:"leads"`
}

type leadsSummary struct {
	Total     int `json:"total"`
	Qualified int `json:"qualified"`
	Contacted int `json:"contacted"`
	Replied   int `json:"replied"`
}

type stageOption struct {
	Value leads.Stage `json:"value"`
	Label string      `json:"label"`
}

type leadRow struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	Domain     string        `json:"domain"`
	Country    string        `json:"country"`
	Segment    string        `json:"segment"`
	Source     string        `json:"source"`
	Stage      leads.Stage   `json:"stage"`
	StageLabel string        `json:"stage_label"`
	Score      *int          `json:"score"` // null until the lead is scored
	UpdatedAt  time.Time     `json:"updated_at"`
	Contact    contactAnswer `json:"contact"`
}

// contactAnswer is campaign.Service.Contactable's answer: whether a first email
// may go to the lead and, when not, why.
type contactAnswer struct {
	Contactable bool   `json:"contactable"`
	Reason      string `json:"reason,omitempty"`
}

// listLeads answers one page of leads, newest first, for ?q= (name or
// domain), ?stage=, ?segment=, ?country= and ?page=.
func (s *server) listLeads(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx, q := r.Context(), r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(page, 1)
	f := leads.Filter{Segment: q.Get("segment"), Country: q.Get("country"), Query: q.Get("q"),
		Limit: leadsPerPage, Offset: (page - 1) * leadsPerPage}
	if st := leads.Stage(q.Get("stage")); st != "" {
		f.Stages = []leads.Stage{st}
	}
	p := leadsPage{Page: page, PerPage: leadsPerPage, Leads: []leadRow{}}
	goal, err := svc.Settings.BotGoal(ctx)
	if err == nil {
		p.Total, err = svc.Leads.Count(ctx, f)
	}
	if err == nil {
		p.Summary, err = summarizeLeads(ctx, svc.DB)
	}
	if err == nil {
		p.Segments, err = distinctValues(ctx, svc.DB, "segment")
	}
	if err == nil {
		p.Countries, err = distinctValues(ctx, svc.DB, "country")
	}
	var list []leads.Lead
	if err == nil {
		list, err = svc.Leads.List(ctx, f)
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	p.Stages = stageOptions(goal)
	for _, l := range list {
		addresses, reason, err := svc.Campaigns.Contactable(ctx, l.ID)
		if err != nil {
			internalError(w, r, err)
			return
		}
		p.Leads = append(p.Leads, leadRow{ID: l.ID, Name: l.Name, Domain: l.Domain, Country: l.Country,
			Segment: l.Segment, Source: l.Source, Stage: l.Stage, StageLabel: goalStageLabel(l.Stage, goal),
			Score: score(l), UpdatedAt: l.UpdatedAt, Contact: contactAnswer{len(addresses) > 0, reason}})
	}
	writeJSON(w, http.StatusOK, p)
}

// summarizeLeads counts every lead and those now at the main stages.
func summarizeLeads(ctx context.Context, db *sql.DB) (leadsSummary, error) {
	var s leadsSummary
	err := db.QueryRowContext(ctx, `SELECT COUNT(*),
			COUNT(*) FILTER (WHERE stage = 'qualified'),
			COUNT(*) FILTER (WHERE stage = 'contacted'),
			COUNT(*) FILTER (WHERE stage = 'replied')
		FROM leads`).Scan(&s.Total, &s.Qualified, &s.Contacted, &s.Replied)
	if err != nil {
		return s, fmt.Errorf("counting leads: %w", err)
	}
	return s, nil
}

// distinctValues lists the values a leads column takes, for a filter.
// column is one of two constants, never input.
func distinctValues(ctx context.Context, db *sql.DB, column string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT `+column+` FROM leads WHERE `+column+` != '' ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("listing lead %ss: %w", column, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("listing lead %ss: %w", column, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type newLeadInput struct {
	Name    string `json:"name"`
	Website string `json:"website"`
	Email   string `json:"email"`
	Country string `json:"country"`
	City    string `json:"city"`
	Segment string `json:"segment"`
}

// addLead stores one lead the owner typed in, with source "manual", and
// answers its id.
func (s *server) addLead(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in newLeadInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		invalid(w, map[string]string{"name": "A lead needs a name."})
		return
	}
	email, website := strings.TrimSpace(in.Email), strings.TrimSpace(in.Website)
	n := leads.NewLead{Kind: "business", Name: name, Website: website, Country: in.Country, City: in.City,
		Segment: in.Segment, Source: "manual", SourceRef: leads.SourceRef(email, website)}
	// (source, source_ref) is unique and required; a lead with neither an
	// email nor a website is known by its name.
	if n.SourceRef == "" {
		n.SourceRef = strings.ToLower(name)
	}
	if email != "" {
		n.Identities = []leads.Identity{{Channel: "email", Kind: "email", Value: email}}
	}
	l, created, err := svc.Leads.Upsert(r.Context(), n)
	if err == nil && created && l.Website != "" {
		err = queueSiteCheck(r.Context(), svc.Jobs, l.ID)
	}
	if err != nil {
		// Under Upsert's wrapping, the leads package names the field it
		// refused first: "country ...", "website ...", "email identity ...".
		if inner := errors.Unwrap(err); inner != nil {
			for _, field := range []string{"country", "website", "email"} {
				if strings.HasPrefix(inner.Error(), field) {
					invalid(w, map[string]string{field: inner.Error()})
					return
				}
			}
		}
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		ID int64 `json:"id"`
	}{l.ID})
}

type rowError struct {
	Line    int    `json:"line"` // 1 is the header
	Message string `json:"message"`
}

type importAnswer struct {
	Created int        `json:"created"`
	Merged  int        `json:"merged"`
	Skipped int        `json:"skipped"`
	Errors  []rowError `json:"errors"`
	// Problem is why the file was refused whole (no name column, too many
	// rows), with the rows stored before the import stopped.
	Problem string `json:"problem,omitempty"`
}

// importLeads imports the request's body, a CSV file of up to 5 MB, and
// answers what happened to each row.
func (s *server) importLeads(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImportBytes))
	if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
		invalid(w, map[string]string{"file": "The file is larger than 5 MB. Split it and import each part."})
		return
	}
	if err != nil || len(data) == 0 {
		invalid(w, map[string]string{"file": "Choose a CSV file to import."})
		return
	}
	var last int64
	if err := svc.DB.QueryRowContext(r.Context(), `SELECT coalesce(max(id), 0) FROM leads`).Scan(&last); err != nil {
		internalError(w, r, err)
		return
	}
	res, err := svc.Leads.ImportCSV(r.Context(), bytes.NewReader(data))
	if qErr := queueImportedSiteChecks(r.Context(), svc, last); qErr != nil {
		internalError(w, r, qErr)
		return
	}
	a := importAnswer{Created: res.Created, Merged: res.Merged, Skipped: res.Skipped, Errors: []rowError{}}
	for _, e := range res.Errors {
		a.Errors = append(a.Errors, rowError{Line: e.Line, Message: e.Message})
	}
	if err != nil {
		a.Problem = err.Error()
	}
	writeJSON(w, http.StatusOK, a)
}

// queueImportedSiteChecks queues the site check of each lead with a website
// that an import created, which are the CSV leads after lead last.
func queueImportedSiteChecks(ctx context.Context, svc app.Services, last int64) error {
	rows, err := svc.DB.QueryContext(ctx, `SELECT id FROM leads WHERE id > ? AND source = 'csv' AND website != ''`, last)
	if err != nil {
		return fmt.Errorf("listing imported leads: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("listing imported leads: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("listing imported leads: %w", err)
	}
	for _, id := range ids {
		if err := queueSiteCheck(ctx, svc.Jobs, id); err != nil {
			return err
		}
	}
	return nil
}

// queueSiteCheck queues sitecheck.run for a new lead, as the map source does;
// scoring follows the check, and verification follows scoring. A lead with
// no website is never queued: scoring disqualifies a lead whose site was not
// checked, so it waits at found for the owner.
func queueSiteCheck(ctx context.Context, q *jobs.Queue, leadID int64) error {
	_, err := q.Enqueue(ctx, "sitecheck.run", map[string]int64{"lead_id": leadID},
		jobs.DedupeKey("sitecheck:"+strconv.FormatInt(leadID, 10)))
	return err
}

type stageInput struct {
	To   leads.Stage `json:"to"`
	Note string      `json:"note"`
}

// setStage moves a lead to the stage the owner chose, with cause
// "manual: <note>". A move the pipeline refuses answers 422 with its reason.
func (s *server) setStage(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	var in stageInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if !slices.Contains(allStages, in.To) {
		invalid(w, map[string]string{"to": "Choose a stage from the list."})
		return
	}
	cause := strings.TrimSpace("manual: " + strings.TrimSpace(in.Note))
	err := svc.Leads.SetStage(r.Context(), id, in.To, cause)
	if err == nil && in.To == leads.StageQualified {
		// The owner saying the lead is real is a verdict, so drafting's
		// "only a verified lead" has no side door.
		err = svc.Verify.Decide(r.Context(), id, verify.Verified, in.Note)
	}
	switch {
	case errors.Is(err, leads.ErrIllegalStage):
		invalid(w, map[string]string{"to": err.Error()})
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			Stage leads.Stage `json:"stage"`
		}{in.To})
	}
}

// leadID reads the route's {lid}, answering 404 when it is not a lead's id.
func leadID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("lid"), 10, 64)
	if err != nil {
		noSuchLead(w)
		return 0, false
	}
	return id, true
}

func noSuchLead(w http.ResponseWriter) {
	notFound(w, "no_such_lead", "There is no lead with this ID.")
}

// score is the lead's fit score, or nil before it is scored.
func score(l leads.Lead) *int {
	if l.Score > 0 || l.ScoreReason != "" {
		return &l.Score
	}
	return nil
}

// stageLabel is the owner's word for a stage.
func stageLabel(st leads.Stage) string {
	switch st {
	case leads.StageCallBooked:
		return "Call booked"
	case leads.StageDoNotContact:
		return "Do not contact"
	case "":
		return ""
	default:
		return strings.ToUpper(string(st[:1])) + string(st[1:])
	}
}

// stageOptions lists every stage, named for the agent's goal.
func stageOptions(goal string) []stageOption {
	var out []stageOption
	for _, st := range allStages {
		out = append(out, stageOption{Value: st, Label: goalStageLabel(st, goal)})
	}
	return out
}

// goalStageLabel names the last pipeline stage by the agent's goal: a call
// for book_calls, a signup for get_signups (architecture-fleet §8).
func goalStageLabel(st leads.Stage, goal string) string {
	if st == leads.StageCallBooked && goal == "get_signups" {
		return "Signed up"
	}
	return stageLabel(st)
}
