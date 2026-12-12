package campaign

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// stuckAfter is how long an enrolment may stay drafting before its
// draft.sequence job is enqueued again.
const stuckAfter = time.Hour

// fetchPayload is the source.osm.fetch payload.
type fetchPayload struct {
	CampaignID int64    `json:"campaign_id"`
	Country    string   `json:"country"`
	Area       osm.Area `json:"area"`
	Categories []string `json:"categories"`
	Evidence   string   `json:"evidence"`
	Fit        string   `json:"fit"`
}

// overturePayload is the source.overture.fetch payload.
type overturePayload struct {
	CampaignID int64      `json:"campaign_id"`
	BBox       [4]float64 `json:"bbox"`
	Categories []string   `json:"categories"`
	Evidence   string     `json:"evidence"`
	Fit        string     `json:"fit"`
}

// readPayload is the source.web.read payload.
type readPayload struct {
	CampaignID int64  `json:"campaign_id"`
	URL        string `json:"url"`
	As         string `json:"as"`
	Fit        string `json:"fit"`
}

// postsSearchPayload is the source.posts.search payload.
type postsSearchPayload struct {
	CampaignID int64  `json:"campaign_id"`
	Phrase     string `json:"phrase"`
}

// HandleSource is the campaign.source job handler. For each active osm or web
// campaign it reads its SourceConfig and enqueues one source.osm.fetch per
// area when it has map categories, one source.overture.fetch per area with a
// box when it has Overture categories, and one source.web.read (as listing)
// per page; each carries a dedupe key per campaign and item. Phrases queue
// nothing for web campaigns (no web search in R4). For each active posts
// campaign it enqueues one source.posts.search per phrase a day. This handler
// is the only code that queues a listing read.
func (s *Service) HandleSource(ctx context.Context, _ json.RawMessage) error {
	campaigns, err := s.listCampaigns(ctx, "active", 0)
	if err != nil {
		return err
	}
	for _, c := range campaigns {
		if c.Source == "posts" {
			if err := s.queuePosts(ctx, c); err != nil {
				return err
			}
			continue
		}
		if c.Source != "osm" && c.Source != "web" {
			continue
		}
		var cfg SourceConfig
		if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
			return fmt.Errorf("decoding source config of campaign %d: %w", c.ID, err)
		}
		if err := s.queueOverture(ctx, c.ID, cfg); err != nil {
			return err
		}
		osmAreas := cfg.Areas
		if len(cfg.Categories) == 0 {
			osmAreas = nil // an Overture-only campaign has nothing to ask Overpass for
		}
		for _, a := range osmAreas {
			p := fetchPayload{
				CampaignID: c.ID,
				Country:    a.Country,
				Area:       a,
				Categories: cfg.Categories,
				Evidence:   cfg.Evidence,
				Fit:        cfg.Fit,
			}
			_, err := s.jobs.Enqueue(ctx, "source.osm.fetch", p, jobs.DedupeKey(fmt.Sprintf("osm:%d:%d", c.ID, a.OSMAreaID)))
			if err != nil {
				return err
			}
		}
		for _, page := range cfg.Pages {
			u := strings.TrimSpace(page)
			if u == "" {
				continue
			}
			p := readPayload{CampaignID: c.ID, URL: u, As: "listing", Fit: cfg.Fit}
			_, err := s.jobs.Enqueue(ctx, "source.web.read", p, jobs.DedupeKey(fmt.Sprintf("web.read:%d:listing:%s", c.ID, u)))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// queueOverture enqueues one source.overture.fetch per area of cfg with a
// box, when cfg has Overture categories.
func (s *Service) queueOverture(ctx context.Context, campaignID int64, cfg SourceConfig) error {
	if len(cfg.OvertureCategories) == 0 {
		return nil
	}
	for i, a := range cfg.Areas {
		if a.BBox == ([4]float64{}) {
			continue
		}
		p := overturePayload{CampaignID: campaignID, BBox: a.BBox, Categories: cfg.OvertureCategories,
			Evidence: cfg.Evidence, Fit: cfg.Fit}
		_, err := s.jobs.Enqueue(ctx, "source.overture.fetch", p, jobs.DedupeKey(fmt.Sprintf("overture:%d:%d", campaignID, i)))
		if err != nil {
			return err
		}
	}
	return nil
}

// queuePosts enqueues one source.posts.search per phrase of c for today.
func (s *Service) queuePosts(ctx context.Context, c Campaign) error {
	var cfg struct {
		Phrases []string `json:"phrases"`
	}
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		return fmt.Errorf("decoding source config of campaign %d: %w", c.ID, err)
	}
	dayStart, err := s.localDayStart(ctx)
	if err != nil {
		return err
	}
	day := dayStart.Format(time.DateOnly)
	for _, raw := range cfg.Phrases {
		phrase := strings.TrimSpace(raw)
		if phrase == "" {
			continue
		}
		p := postsSearchPayload{CampaignID: c.ID, Phrase: phrase}
		key := fmt.Sprintf("posts:%d:%s:%s", c.ID, phrase, day)
		if _, err := s.jobs.Enqueue(ctx, "source.posts.search", p, jobs.DedupeKey(key)); err != nil {
			return err
		}
	}
	return nil
}

type enrollPayload struct {
	CampaignID int64 `json:"campaign_id"`
}

// HandleEnroll is the campaign.enroll job handler. It enqueues draft.sequence
// again for enrolments drafting for more than an hour, then enrols eligible
// leads in each active email campaign, or only in the payload's campaign_id
// when one is given. Non-email campaigns are skipped: enrolment and sequences
// are email's. A run looks up at most lookupsPerRun recipient domains.
func (s *Service) HandleEnroll(ctx context.Context, payload json.RawMessage) error {
	var p enrollPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding campaign.enroll payload: %w", err))
	}
	if err := s.requeueStuckDrafts(ctx); err != nil {
		return err
	}
	campaigns, err := s.listCampaigns(ctx, "active", p.CampaignID)
	if err != nil {
		return err
	}
	lookupsLeft := lookupsPerRun
	for _, c := range campaigns {
		if c.Channel != "email" {
			continue
		}
		if err := s.enrollFor(ctx, c, &lookupsLeft); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) requeueStuckDrafts(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM enrollments WHERE status = 'drafting' AND updated_at < ?`,
		store.Ms(s.clock.Now().Add(-stuckAfter)))
	if err != nil {
		return fmt.Errorf("finding stuck drafts: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("finding stuck drafts: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("finding stuck drafts: %w", err)
	}
	for _, id := range ids {
		_, err := s.jobs.Enqueue(ctx, "draft.sequence", map[string]int64{"enrollment_id": id}, jobs.DedupeKey(draftKey(id)))
		if err != nil {
			return err
		}
	}
	return nil
}

// enrollFor enrols c's eligible leads, highest score first, up to its daily
// cap of new enrolments per local day, and only while fewer than twice the
// cap are drafting or awaiting approval, so the approval queue does not
// flood while the owner is away.
func (s *Service) enrollFor(ctx context.Context, c Campaign, lookupsLeft *int) error {
	dayStart, err := s.localDayStart(ctx)
	if err != nil {
		return err
	}
	var today, backlog int
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(created_at >= ?), 0),
		COALESCE(SUM(status IN ('drafting', 'pending_approval')), 0) FROM enrollments WHERE campaign_id = ?`,
		store.Ms(dayStart), c.ID).Scan(&today, &backlog)
	if err != nil {
		return fmt.Errorf("counting enrolments of campaign %d: %w", c.ID, err)
	}
	room := min(c.DailyCap-today, 2*c.DailyCap-backlog)
	if room <= 0 {
		return nil
	}

	candidates, err := s.candidates(ctx, c)
	if err != nil {
		return err
	}
	for _, l := range candidates {
		if room == 0 {
			break
		}
		ok, err := s.eligible(ctx, l, lookupsLeft)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if _, err := s.Enroll(ctx, l.ID, c.ID); err != nil {
			return err
		}
		room--
	}
	return nil
}

func (s *Service) localDayStart(ctx context.Context) (time.Time, error) {
	wh, err := s.settings.WorkingHours(ctx)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading time zone %q: %w", wh.Timezone, err)
	}
	y, m, d := s.clock.Now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc), nil
}

// listPage is the most leads.List returns at once.
const listPage = 500

// candidates returns c's qualified leads of its segment that meet its
// minimum score, in its countries whose email mode is not off, highest score
// first.
func (s *Service) candidates(ctx context.Context, c Campaign) ([]leads.Lead, error) {
	var out []leads.Lead
	for _, code := range c.Countries {
		country, ok, err := s.settings.Country(ctx, code)
		if err != nil {
			return nil, err
		}
		if !ok || country.EmailMode == settings.EmailMode("off") {
			continue
		}
		for offset := 0; ; offset += listPage {
			page, err := s.leads.List(ctx, leads.Filter{Stages: []leads.Stage{leads.StageQualified},
				Segment: c.Segment, Country: code, Limit: listPage, Offset: offset})
			if err != nil {
				return nil, err
			}
			for _, l := range page {
				ok, err := s.meetsMinScore(ctx, l, c.MinScore)
				if err != nil {
					return nil, err
				}
				if ok {
					out = append(out, l)
				}
			}
			if len(page) < listPage {
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b leads.Lead) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		return int(a.ID - b.ID)
	})
	return out, nil
}

// WithOwnerVerdicts lets a qualified lead the owner marked real in v meet a
// campaign's minimum score whatever its score: a lead with no website is
// never scored.
func WithOwnerVerdicts(v *verify.Service) Option {
	return func(s *Service) { s.verdicts = v }
}

// meetsMinScore reports whether l scores at least minScore or, failing
// that, the owner marked it real.
func (s *Service) meetsMinScore(ctx context.Context, l leads.Lead, minScore int) (bool, error) {
	if l.Score >= minScore || s.verdicts == nil {
		return l.Score >= minScore, nil
	}
	return s.verdicts.OwnerVerified(ctx, l.ID)
}

// eligible reports whether l has no enrolment in any campaign and is
// contactable. The domains of its addresses with no fresh answer are looked
// up first, while the run has lookups left.
func (s *Service) eligible(ctx context.Context, l leads.Lead, lookupsLeft *int) (bool, error) {
	var enrolled bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM enrollments WHERE lead_id = ?)`, l.ID).Scan(&enrolled)
	if err != nil || enrolled {
		return false, err
	}
	c, err := s.contactable(ctx, l.ID)
	if err != nil || c.reason != reasonNotChecked {
		return len(c.addresses) > 0, err
	}
	if err := s.lookUp(ctx, c.unchecked, lookupsLeft); err != nil {
		return false, err
	}
	c, err = s.contactable(ctx, l.ID)
	return len(c.addresses) > 0, err
}
