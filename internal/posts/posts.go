// Package posts stores weekly social-post batches, enforces the rules every
// post must pass before approval or publishing, records the owner's decisions,
// and tracks each network target through hand-off and outcome.
//
// Posts always wait for the owner (invariant R5-1): nothing in this package
// approves a post automatically.
package posts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	statusDraft     = "draft"
	statusApproved  = "approved"
	statusRejected  = "rejected"
	statusCancelled = "cancelled"

	targetWaiting    = "waiting"
	targetHandedOver = "handed_over"
	targetPublished  = "published"
	targetFailed     = "failed"
	targetCancelled  = "cancelled"
)

// Post is one row of posts together with the networks its targets cover.
type Post struct {
	ID            int64
	WeekOf        string
	Body          string
	OriginalBody  string
	Status        string
	ScheduledAt   time.Time
	Networks      []string
	Missing       []string
	PromptID      string
	PromptVersion int
	Model         string
	CreatedAt     time.Time
	DecidedAt     time.Time
}

// Target is one row of post_targets: a post's delivery to one social network.
type Target struct {
	ID          int64
	PostID      int64
	Network     string
	Status      string
	ExternalID  string
	URL         string
	Error       string
	PublishedAt time.Time
	UpdatedAt   time.Time
}

// Service owns the posts and post_targets tables.
type Service struct {
	db       *sql.DB
	settings *settings.Store
	log      *actionlog.Log
	clock    clock.Clock
}

// New returns a Service over db.
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, settings: st, log: l, clock: c}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const (
	postColumns = `id, week_of, body, original_body, status, scheduled_at, missing_json,
		prompt_id, prompt_version, model, created_at, decided_at`
	targetColumns = `id, post_id, network, status, external_id, url, error, published_at, updated_at`
)

// WeekOf returns the local date (YYYY-MM-DD) of the Monday starting t's week
// in the owner's working-hours time zone.
func (s *Service) WeekOf(ctx context.Context, t time.Time) (string, error) {
	return weekOf(ctx, s.settings, t)
}

func weekOf(ctx context.Context, st *settings.Store, t time.Time) (string, error) {
	wh, err := st.WorkingHours(ctx)
	if err != nil {
		return "", fmt.Errorf("reading working hours: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return "", fmt.Errorf("loading working hours timezone: %w", err)
	}
	local := t.In(loc)
	// Monday is day 0 of the week, Sunday is day 6.
	offset := (int(local.Weekday()) + 6) % 7
	monday := time.Date(local.Year(), local.Month(), local.Day()-offset, 0, 0, 0, 0, loc)
	return monday.Format(time.DateOnly), nil
}

// InsertDrafts stores ps as draft posts for weekOf with one waiting target per
// network and one post.drafted action per post, all in a single transaction.
// If a post's Networks is empty, the bot's publish_networks setting is used.
func (s *Service) InsertDrafts(ctx context.Context, weekOf string, ps []Post) error {
	if err := checkMonday(weekOf); err != nil {
		return fmt.Errorf("inserting drafts: %w", err)
	}
	if len(ps) == 0 {
		return nil
	}
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		defaultNets, err := s.settings.WithTx(tx).PublishNetworks(ctx)
		if err != nil {
			return fmt.Errorf("reading publish networks: %w", err)
		}
		for i, p := range ps {
			if err := s.insertDraftTx(ctx, tx, weekOf, now, p, defaultNets); err != nil {
				return fmt.Errorf("post %d: %w", i, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("inserting drafts for week %s: %w", weekOf, err)
	}
	return nil
}

func (s *Service) insertDraftTx(ctx context.Context, tx *sql.Tx, weekOf string, now int64, p Post, defaultNets []string) error {
	if p.ScheduledAt.IsZero() {
		return errors.New("scheduled_at is required")
	}
	nets := p.Networks
	if len(nets) == 0 {
		nets = defaultNets
	}
	if err := checkNetworks(nets); err != nil {
		return err
	}
	missingJSON, err := encodeStringSlice(p.Missing)
	if err != nil {
		return fmt.Errorf("encoding missing facts: %w", err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO posts
		(week_of, body, original_body, status, scheduled_at, missing_json,
		 prompt_id, prompt_version, model, created_at, decided_at)
		VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		weekOf, p.Body, statusDraft, store.Ms(p.ScheduledAt), missingJSON,
		p.PromptID, p.PromptVersion, p.Model, now)
	if err != nil {
		return fmt.Errorf("inserting post: %w", err)
	}
	postID, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("reading post id: %w", err)
	}
	for _, n := range nets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO post_targets
			(post_id, network, status, external_id, url, error, published_at, updated_at)
			VALUES (?, ?, ?, '', '', '', NULL, ?)`,
			postID, n, targetWaiting, now); err != nil {
			return fmt.Errorf("inserting target %q: %w", n, err)
		}
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type:          actionlog.PostDrafted,
		PromptID:      p.PromptID,
		PromptVersion: p.PromptVersion,
		Model:         p.Model,
		Detail: map[string]any{
			"post_id":       postID,
			"week_of":       weekOf,
			"networks":      nets,
			"missing_count": len(p.Missing),
		},
	})
	return err
}

// Get returns post id and its targets, ordered by target id.
func (s *Service) Get(ctx context.Context, id int64) (Post, []Target, error) {
	return getPost(ctx, s.db, id)
}

func getPost(ctx context.Context, q querier, id int64) (Post, []Target, error) {
	p, err := scanPost(q.QueryRowContext(ctx, `SELECT `+postColumns+` FROM posts WHERE id = ?`, id))
	if err != nil {
		return Post{}, nil, fmt.Errorf("reading post %d: %w", id, err)
	}
	targets, err := targetsForPost(ctx, q, id)
	if err != nil {
		return Post{}, nil, err
	}
	p.Networks = targetNetworks(targets)
	return p, targets, nil
}

// Week returns every post for weekOf, oldest scheduled time first.
func (s *Service) Week(ctx context.Context, weekOf string) ([]Post, error) {
	return listPosts(ctx, s.db, `SELECT `+postColumns+` FROM posts
		WHERE week_of = ? ORDER BY scheduled_at ASC, id ASC`, weekOf)
}

// Pending returns every draft post waiting for the owner, oldest week first.
func (s *Service) Pending(ctx context.Context) ([]Post, error) {
	return listPosts(ctx, s.db, `SELECT `+postColumns+` FROM posts
		WHERE status = ? ORDER BY week_of ASC, scheduled_at ASC, id ASC`, statusDraft)
}

func listPosts(ctx context.Context, q querier, query string, args ...any) ([]Post, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing posts: %w", err)
	}
	var out []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scanning post: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("reading posts: %w", err)
	}
	rows.Close()
	// Close the outer rows before loading targets: the SQLite pool holds one connection.
	for i := range out {
		targets, err := targetsForPost(ctx, q, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Networks = targetNetworks(targets)
	}
	return out, nil
}

func targetsForPost(ctx context.Context, q querier, postID int64) ([]Target, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+targetColumns+` FROM post_targets
		WHERE post_id = ? ORDER BY id ASC`, postID)
	if err != nil {
		return nil, fmt.Errorf("reading targets for post %d: %w", postID, err)
	}
	defer rows.Close()
	var targets []Target
	for rows.Next() {
		tg, err := scanTarget(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning target for post %d: %w", postID, err)
		}
		targets = append(targets, tg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading targets for post %d: %w", postID, err)
	}
	return targets, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanPost(s scanner) (Post, error) {
	var (
		p            Post
		originalBody sql.NullString
		scheduledMs  int64
		missingJSON  string
		createdMs    int64
		decidedMs    sql.NullInt64
	)
	err := s.Scan(&p.ID, &p.WeekOf, &p.Body, &originalBody, &p.Status, &scheduledMs,
		&missingJSON, &p.PromptID, &p.PromptVersion, &p.Model, &createdMs, &decidedMs)
	if err != nil {
		return Post{}, err
	}
	if originalBody.Valid {
		p.OriginalBody = originalBody.String
	}
	p.ScheduledAt = store.FromMs(scheduledMs)
	p.CreatedAt = store.FromMs(createdMs)
	if decidedMs.Valid {
		p.DecidedAt = store.FromMs(decidedMs.Int64)
	}
	if err := json.Unmarshal([]byte(missingJSON), &p.Missing); err != nil {
		return Post{}, fmt.Errorf("decoding missing_json: %w", err)
	}
	if len(p.Missing) == 0 {
		p.Missing = nil
	}
	return p, nil
}

func scanTarget(s scanner) (Target, error) {
	var (
		tg          Target
		publishedMs sql.NullInt64
		updatedMs   int64
	)
	err := s.Scan(&tg.ID, &tg.PostID, &tg.Network, &tg.Status, &tg.ExternalID,
		&tg.URL, &tg.Error, &publishedMs, &updatedMs)
	if err != nil {
		return Target{}, err
	}
	if publishedMs.Valid {
		tg.PublishedAt = store.FromMs(publishedMs.Int64)
	}
	tg.UpdatedAt = store.FromMs(updatedMs)
	return tg, nil
}

func targetNetworks(targets []Target) []string {
	if len(targets) == 0 {
		return nil
	}
	nets := make([]string, len(targets))
	for i, tg := range targets {
		nets[i] = tg.Network
	}
	return nets
}

func checkMonday(weekOf string) error {
	d, err := time.Parse(time.DateOnly, weekOf)
	if err != nil {
		return fmt.Errorf("week %q must be YYYY-MM-DD: %w", weekOf, err)
	}
	if d.Weekday() != time.Monday {
		return fmt.Errorf("week %q is a %s, want Monday", weekOf, d.Weekday())
	}
	return nil
}

func checkNetworks(nets []string) error {
	if len(nets) == 0 {
		return errors.New("at least one network is required")
	}
	known := settings.SocialNetworks()
	for i, n := range nets {
		if !slices.Contains(known, n) {
			return fmt.Errorf("unknown network %q", n)
		}
		if slices.Contains(nets[:i], n) {
			return fmt.Errorf("network %q is listed twice", n)
		}
	}
	return nil
}

func encodeStringSlice(ss []string) (string, error) {
	if ss == nil {
		ss = []string{}
	}
	b, err := json.Marshal(ss)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
