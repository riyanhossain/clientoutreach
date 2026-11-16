package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// leadsPerPage is how many leads one page of the Leads screen lists.
const leadsPerPage = 50

// manualSource is the source of a lead the owner adds by hand.
const manualSource = "manual"

// allStages lists every stage in pipeline order, then the exit stages.
var allStages = []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted, leads.StageReplied,
	leads.StagePositive, leads.StageCallBooked, leads.StageWon, leads.StageLost, leads.StageDisqualified,
	leads.StageDoNotContact}

type leadsView struct {
	Summary                     string
	Query                       string
	Stages, Segments, Countries []option
	Rows                        []leadRow
	Range                       string
	Prev, Next                  string // page links, empty when there is none
	Add                         url.Values
	AddError                    string
}

type option struct {
	Value, Label string
	Selected     bool
}

type leadRow struct {
	ID                                     int64
	Name, Domain, Country, Segment, Source string
	Stage, StageClass, Score, Updated      string
}

func (s *Server) leadsPage(w http.ResponseWriter, r *http.Request) {
	s.renderLeads(w, r, nil, "")
}

// renderLeads draws the Leads screen for the filters in r's query, with
// the add form refilled from add and its error, if any.
func (s *Server) renderLeads(w http.ResponseWriter, r *http.Request, add url.Values, addError string) {
	ctx := r.Context()
	q := r.URL.Query()
	page := max(atoiOr(q.Get("page"), 1), 1)
	f := leads.Filter{Segment: q.Get("segment"), Country: q.Get("country"), Query: q.Get("q"),
		Limit: leadsPerPage + 1, Offset: (page - 1) * leadsPerPage}
	if st := leads.Stage(q.Get("stage")); st != "" {
		f.Stages = []leads.Stage{st}
	}
	list, err := s.d.Leads.List(ctx, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := leadsView{Query: f.Query, Add: add, AddError: addError}
	if v.Summary, err = s.leadsSummary(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	if v.Segments, err = s.distinctOptions(ctx, "segment", f.Segment); err != nil {
		s.fail(w, r, err)
		return
	}
	if v.Countries, err = s.distinctOptions(ctx, "country", strings.ToUpper(f.Country)); err != nil {
		s.fail(w, r, err)
		return
	}
	goal, err := s.d.Settings.BotGoal(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Stages = stageOptions(q.Get("stage"), goal)
	if len(list) > leadsPerPage {
		list = list[:leadsPerPage]
		v.Next = pageLink(q, page+1)
	}
	if page > 1 {
		v.Prev = pageLink(q, page-1)
	}
	if len(list) > 0 {
		v.Range = fmt.Sprintf("%d to %d", f.Offset+1, f.Offset+len(list))
	}
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, l := range list {
		row := leadRow{ID: l.ID, Name: l.Name, Domain: l.Domain, Country: l.Country, Segment: l.Segment,
			Source: l.Source, Stage: goalStageLabel(l.Stage, goal), StageClass: stageClass(l.Stage), Score: "–",
			Updated: when(l.UpdatedAt, now)}
		if l.Score > 0 || l.ScoreReason != "" {
			row.Score = strconv.Itoa(l.Score)
		}
		v.Rows = append(v.Rows, row)
	}
	s.render(w, r, "leads/list", v)
}

// leadsSummary counts every lead and those now at the main stages.
func (s *Server) leadsSummary(ctx context.Context) (string, error) {
	var total, qualified, contacted, replied int
	err := s.d.DB.QueryRowContext(ctx, `SELECT COUNT(*),
			COUNT(*) FILTER (WHERE stage = 'qualified'),
			COUNT(*) FILTER (WHERE stage = 'contacted'),
			COUNT(*) FILTER (WHERE stage = 'replied')
		FROM leads`).Scan(&total, &qualified, &contacted, &replied)
	if err != nil {
		return "", fmt.Errorf("counting leads: %w", err)
	}
	return fmt.Sprintf("%s. %d qualified, %d contacted, %d replied.",
		countOf(total, "lead", "leads"), qualified, contacted, replied), nil
}

// distinctOptions lists the values a leads column takes, for a filter.
// column is one of two constants, never input.
func (s *Server) distinctOptions(ctx context.Context, column, selected string) ([]option, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT DISTINCT `+column+` FROM leads WHERE `+column+` != '' ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("listing lead %ss: %w", column, err)
	}
	defer rows.Close()
	var out []option
	for rows.Next() {
		var val string
		if err := rows.Scan(&val); err != nil {
			return nil, fmt.Errorf("listing lead %ss: %w", column, err)
		}
		out = append(out, option{Value: val, Label: val, Selected: val == selected})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing lead %ss: %w", column, err)
	}
	return out, nil
}

// addLead stores one lead the owner typed in, with source "manual".
func (s *Server) addLead(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	form := r.PostForm
	name := strings.TrimSpace(form.Get("name"))
	if name == "" {
		s.renderLeads(w, r, form, "A lead needs a name.")
		return
	}
	email, website := strings.TrimSpace(form.Get("email")), strings.TrimSpace(form.Get("website"))
	n := leads.NewLead{Kind: "business", Name: name, Website: website, Country: form.Get("country"),
		City: form.Get("city"), Segment: form.Get("segment"), Source: manualSource,
		SourceRef: leads.SourceRef(email, website)}
	// (source, source_ref) is unique and required; a lead with neither an
	// email nor a website is known by its name.
	if n.SourceRef == "" {
		n.SourceRef = strings.ToLower(name)
	}
	if email != "" {
		n.Identities = []leads.Identity{{Channel: "email", Kind: "email", Value: email}}
	}
	l, _, err := s.d.Leads.Upsert(r.Context(), n)
	if err != nil {
		s.renderLeads(w, r, form, err.Error())
		return
	}
	http.Redirect(w, r, leadURL(l.ID), http.StatusSeeOther)
}

// pageLink is the Leads screen with q's filters at page.
func pageLink(q url.Values, page int) string {
	p := url.Values{}
	for k, v := range q {
		if v[0] != "" && k != "page" {
			p.Set(k, v[0])
		}
	}
	if page > 1 {
		p.Set("page", strconv.Itoa(page))
	}
	if len(p) == 0 {
		return "/leads"
	}
	return "/leads?" + p.Encode()
}

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}

func leadURL(id int64) string { return fmt.Sprintf("/leads/%d", id) }

// stageLabel is the owner's word for a stage.
func stageLabel(st leads.Stage) string {
	switch st {
	case leads.StageCallBooked:
		return "Call booked"
	case leads.StageDoNotContact:
		return "Do not contact"
	default:
		s := string(st)
		if s == "" {
			return ""
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

// stageOptions lists every stage for the filter, named for the bot's goal.
func stageOptions(selected, goal string) []option {
	var out []option
	for _, st := range allStages {
		out = append(out, option{Value: string(st), Label: goalStageLabel(st, goal), Selected: selected == string(st)})
	}
	return out
}

// goalStageLabel names the last pipeline stage by the bot's goal: a call for
// book_calls, a signup for get_signups (architecture-fleet §8).
func goalStageLabel(st leads.Stage, goal string) string {
	if st == leads.StageCallBooked && goal == "get_signups" {
		return "Signed up"
	}
	return stageLabel(st)
}

// stageClass is a stage's pill colour: green for good news, blue for a
// reply, red for stop.
func stageClass(st leads.Stage) string {
	switch st {
	case leads.StagePositive, leads.StageCallBooked, leads.StageWon:
		return "pos"
	case leads.StageReplied:
		return "data"
	case leads.StageDoNotContact, leads.StageLost:
		return "neg"
	default:
		return ""
	}
}
