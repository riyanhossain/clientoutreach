package web

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// campaignsView is the list of campaigns.
type campaignsView struct{ Campaigns []campaignRow }

type campaignRow struct {
	ID         int64
	Name       string
	Status     string
	Enrolments []string // such as "2 active", in enrolment order
}

// enrollmentStatuses are campaign.Enrollment statuses in the order a lead
// moves through them, with the words the owner reads.
var enrollmentStatuses = []struct{ status, label string }{
	{"drafting", "drafting"},
	{"pending_approval", "waiting for approval"},
	{"active", "active"},
	{"stopped", "stopped"},
	{"completed", "completed"},
}

func (s *Server) campaignsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	all, err := s.d.Campaigns.List(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var v campaignsView
	for _, c := range all {
		counts, err := s.d.Campaigns.Counts(ctx, c.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		summary := enrolmentSummary(counts)
		if c.Source == "posts" && len(summary) == 0 {
			summary = postsCampaignSummary(c)
		}
		v.Campaigns = append(v.Campaigns, campaignRow{ID: c.ID, Name: c.Name, Status: statusLabel(c.Status),
			Enrolments: summary})
	}
	s.render(w, r, "campaigns/list", v)
}

func postsCampaignSummary(c campaign.Campaign) []string {
	var cfg struct {
		Phrases []string `json:"phrases"`
	}
	_ = json.Unmarshal(c.SourceConfig, &cfg)
	if len(cfg.Phrases) == 0 {
		return []string{networkName(c.Channel)}
	}
	return []string{fmt.Sprintf("%s · %s", networkName(c.Channel), count(len(cfg.Phrases), "phrase", "phrases"))}
}

func enrolmentSummary(counts map[string]int) []string {
	var out []string
	for _, st := range enrollmentStatuses {
		if n := counts[st.status]; n > 0 {
			out = append(out, fmt.Sprintf("%d %s", n, st.label))
		}
	}
	return out
}

func statusLabel(status string) string {
	switch status {
	case "active":
		return "Active"
	case "paused":
		return "Paused"
	}
	return "Draft"
}

// campaignPage shows the form for campaign {id}, or an empty one for "new".
func (s *Server) campaignPage(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == "new" {
		s.renderCampaign(w, r, newCampaignForm(r.URL.Query().Get("channel")))
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	c, steps, variants, err := s.d.Campaigns.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	form, err := campaignFormOf(c, steps, variants)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderCampaign(w, r, form)
}

func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request) {
	s.saveCampaign(w, r, 0)
}

func (s *Server) updateCampaign(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.saveCampaign(w, r, id)
}

// saveCampaign saves the posted form as campaign id (0 for a new one). The
// Find button first resolves the place it names; a place that cannot be
// found, or any refused field, shows the form again with what was entered.
// "Back to review all" is a button of the same form: like Find, it saves
// nothing else and shows the form again as entered.
func (s *Server) saveCampaign(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	form := parseCampaignForm(r.PostForm)
	form.ID = id
	var stored campaign.Campaign
	if id != 0 {
		var err error
		stored, _, _, err = s.d.Campaigns.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !r.PostForm.Has("channel") {
			form.Channel = cmp.Or(stored.Channel, "email")
		}
		if r.PostForm.Get("review_all") != "" {
			if err := s.d.Approvals.SetTrust(ctx, id, "review_all", "owner"); err != nil {
				s.fail(w, r, err)
				return
			}
			s.renderCampaign(w, r, form)
			return
		}
	}
	if r.PostForm.Get("find") != "" {
		if err := s.findArea(ctx, &form); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if len(form.Errors) == 0 {
		c, steps, variants, err := form.campaign(stored)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		saved, err := s.d.Campaigns.Save(ctx, c, steps, variants)
		if err == nil {
			http.Redirect(w, r, fmt.Sprintf("/campaigns/%d", saved.ID), http.StatusSeeOther)
			return
		}
		field, ok := campaignErrorField(err)
		if !ok {
			s.fail(w, r, err)
			return
		}
		form.Errors[field] = innermost(err).Error()
	}
	s.renderCampaign(w, r, form)
}

// findArea resolves the place named in the form and adds it to the form's
// areas, or records why it could not. Only a database error is returned.
func (s *Server) findArea(ctx context.Context, form *campaignForm) error {
	if form.FindPlace == "" {
		form.Errors["areas"] = "Enter a town or city to find."
		return nil
	}
	country, ok, err := s.d.Settings.Country(ctx, form.FindCountry)
	if err != nil {
		return err
	}
	if !ok {
		form.Errors["areas"] = "Choose the country the place is in."
		return nil
	}
	area, err := s.d.OSM.ResolveArea(ctx, form.FindPlace, country.Code)
	switch {
	case errors.Is(err, osm.ErrAreaNotFound):
		form.Errors["areas"] = fmt.Sprintf("No place called %s was found in %s.", form.FindPlace, country.Name)
	case err != nil:
		slog.WarnContext(ctx, "place search failed", "err", err)
		form.Errors["areas"] = "The place search did not answer. Try again in a moment."
	default:
		form.Areas = append(form.Areas, area)
		form.FindPlace = ""
	}
	return nil
}

// renderCampaign draws the campaign form with the countries to choose from
// and, for a saved campaign, its trust, counts and activation warnings.
func (s *Server) renderCampaign(w http.ResponseWriter, r *http.Request, form campaignForm) {
	ctx := r.Context()
	countries, err := s.d.Settings.Countries(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	form.setCountries(countries)
	if form.ID != 0 {
		if err := s.addCampaignCounts(ctx, &form); err != nil {
			s.fail(w, r, err)
			return
		}
		if form.Channel == "email" {
			if form.Trust, err = s.campaignTrust(ctx, form.ID); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	if form.Status == "active" {
		if form.Warnings, err = s.activationWarnings(ctx, form.Channel, form.chosenCountries(countries)); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "campaigns/campaign", form)
}

// activationWarnings lists what will keep an active campaign from sending.
// They are advice: the campaign is saved either way.
func (s *Server) activationWarnings(ctx context.Context, channel string, countries []settings.Country) ([]string, error) {
	var warnings []string
	profile, err := s.d.Settings.Profile(ctx)
	if err != nil {
		return nil, err
	}
	if len(profile.Missing()) > 0 {
		warnings = append(warnings, "Your profile is missing details drafting needs.")
	}
	if channel == "linkedin" {
		if _, err := s.d.Settings.ModelFor(ctx, "draft"); errors.Is(err, settings.ErrNoModel) {
			warnings = append(warnings, "No model is set for drafting.")
		} else if err != nil {
			return nil, err
		}
		state, err := s.d.Guard.ChannelState(ctx, "linkedin")
		if err != nil {
			return nil, err
		}
		if state.Status != "ok" {
			warnings = append(warnings, "The LinkedIn channel is not turned on.")
		}
		return warnings, nil
	}
	for _, task := range []string{"score", "draft"} {
		_, err := s.d.Settings.ModelFor(ctx, task)
		if errors.Is(err, settings.ErrNoModel) {
			warnings = append(warnings, "No model is set for scoring or drafting.")
			break
		}
		if err != nil {
			return nil, err
		}
	}
	state, err := s.d.Guard.ChannelState(ctx, "email")
	if err != nil {
		return nil, err
	}
	if state.Status != "ok" {
		warnings = append(warnings, "The email channel is not working.")
	}
	sendable := false
	for _, c := range countries {
		sendable = sendable || c.EmailMode != "off"
	}
	if !sendable {
		warnings = append(warnings, "None of this campaign's countries allows email.")
	}
	return warnings, nil
}

// addCampaignCounts adds the enrolment summary and each variant's counts,
// matched by name as campaign.Save matches variants. Replied and positive follow the lead's stage, so a lead counts
// once however many messages it sent.
func (s *Server) addCampaignCounts(ctx context.Context, form *campaignForm) error {
	counts, err := s.d.Campaigns.Counts(ctx, form.ID)
	if err != nil {
		return err
	}
	form.Enrolments = enrolmentSummary(counts)
	for _, n := range counts {
		form.Enrolled += n
	}
	rows, err := s.d.DB.QueryContext(ctx, `SELECT v.name, COUNT(*),
		SUM(EXISTS (SELECT 1 FROM messages m WHERE m.enrollment_id = e.id AND m.direction = 'out' AND m.status = 'sent')),
		SUM(l.stage IN ('replied', 'positive', 'call_booked', 'won')),
		SUM(l.stage IN ('positive', 'call_booked', 'won'))
		FROM enrollments e JOIN leads l ON l.id = e.lead_id JOIN variants v ON v.id = e.variant_id
		WHERE e.campaign_id = ? GROUP BY v.id`, form.ID)
	if err != nil {
		return fmt.Errorf("counting variant results of campaign %d: %w", form.ID, err)
	}
	defer rows.Close()
	byName := map[string]variantCounts{}
	for rows.Next() {
		var name string
		var c variantCounts
		if err := rows.Scan(&name, &c.Enrolled, &c.Sent, &c.Replied, &c.Positive); err != nil {
			return fmt.Errorf("counting variant results of campaign %d: %w", form.ID, err)
		}
		byName[name] = c
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting variant results of campaign %d: %w", form.ID, err)
	}
	for i := range form.Variants {
		form.Variants[i].Counts = byName[form.Variants[i].Name]
	}
	return nil
}
