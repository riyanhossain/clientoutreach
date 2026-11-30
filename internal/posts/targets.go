package posts

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Due returns waiting targets of approved posts at or past their scheduled time
// that belong to the current week, oldest scheduled time first.
func (s *Service) Due(ctx context.Context) ([]Target, error) {
	now := s.clock.Now()
	curWeek, err := s.WeekOf(ctx, now)
	if err != nil {
		return nil, err
	}
	return listTargets(ctx, s.db, `SELECT t.id, t.post_id, t.network, t.status, t.external_id,
			t.url, t.error, t.published_at, t.updated_at
		FROM post_targets t
		JOIN posts p ON p.id = t.post_id
		WHERE t.status = ? AND p.status = ? AND p.week_of = ? AND p.scheduled_at <= ?
		ORDER BY p.scheduled_at ASC, t.id ASC`,
		targetWaiting, statusApproved, curWeek, store.Ms(now))
}

// Outstanding returns handed-over targets whose final outcome is not yet known,
// oldest updated time first.
func (s *Service) Outstanding(ctx context.Context) ([]Target, error) {
	return listTargets(ctx, s.db, `SELECT `+targetColumns+` FROM post_targets
		WHERE status = ? ORDER BY updated_at ASC, id ASC`, targetHandedOver)
}

func listTargets(ctx context.Context, q querier, query string, args ...any) ([]Target, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing targets: %w", err)
	}
	defer rows.Close()
	var out []Target
	for rows.Next() {
		tg, err := scanTarget(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning target: %w", err)
		}
		out = append(out, tg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading targets: %w", err)
	}
	return out, nil
}

// MarkHandedOver records that a waiting target was handed over to its
// publisher with externalID. The post's status is not checked: the owner may
// have edited it back to a draft while it was being handed over, and the
// network already has the earlier text.
func (s *Service) MarkHandedOver(ctx context.Context, targetID int64, externalID string) error {
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		tg, _, err := targetWithPostStatus(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if tg.Status != targetWaiting {
			return fmt.Errorf("target is %s; only a waiting target can be marked handed over", tg.Status)
		}
		_, err = tx.ExecContext(ctx, `UPDATE post_targets
			SET status = ?, external_id = ?, updated_at = ? WHERE id = ?`,
			targetHandedOver, externalID, now, targetID)
		return err
	})
	if err != nil {
		return fmt.Errorf("marking target %d handed over: %w", targetID, err)
	}
	return nil
}

// MarkPublished records that a handed-over target was published at time at
// (defaulting to the clock's time if zero), stores an http(s) link if given,
// and records post.published in the same transaction.
func (s *Service) MarkPublished(ctx context.Context, targetID int64, rawURL string, at time.Time) error {
	now := s.clock.Now()
	if at.IsZero() {
		at = now
	}
	safeURL := safeHTTPURL(rawURL)
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		tg, _, err := targetWithPostStatus(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if tg.Status != targetHandedOver {
			return fmt.Errorf("target is %s; only a handed-over target can be marked published", tg.Status)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE post_targets
			SET status = ?, url = ?, published_at = ?, updated_at = ? WHERE id = ?`,
			targetPublished, safeURL, store.Ms(at), store.Ms(now), targetID); err != nil {
			return fmt.Errorf("updating target: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:    actionlog.PostPublished,
			Channel: tg.Network,
			Detail:  map[string]any{"post_id": tg.PostID, "target_id": tg.ID, "network": tg.Network},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("marking target %d published: %w", targetID, err)
	}
	return nil
}

// MarkFailed records that a waiting or handed-over target failed for reason and
// writes post.failed in the same transaction.
func (s *Service) MarkFailed(ctx context.Context, targetID int64, reason string) error {
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		tg, _, err := targetWithPostStatus(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if tg.Status != targetWaiting && tg.Status != targetHandedOver {
			return fmt.Errorf("target is %s; only a waiting or handed-over target can be marked failed", tg.Status)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE post_targets
			SET status = ?, error = ?, updated_at = ? WHERE id = ?`,
			targetFailed, reason, now, targetID); err != nil {
			return fmt.Errorf("updating target: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:    actionlog.PostFailed,
			Channel: tg.Network,
			Result:  actionlog.ResultFailed,
			Reason:  reason,
			Detail:  map[string]any{"post_id": tg.PostID, "target_id": tg.ID, "network": tg.Network},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("marking target %d failed: %w", targetID, err)
	}
	return nil
}

// Requeue puts a target back into waiting when the owner determines an
// unresolved or failed hand-off did not go out. Handed-over, published and
// cancelled targets cannot be requeued.
func (s *Service) Requeue(ctx context.Context, targetID int64) error {
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		tg, postStatus, err := targetWithPostStatus(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if tg.Status != targetWaiting && tg.Status != targetFailed {
			return fmt.Errorf("target is %s; cannot requeue", tg.Status)
		}
		if postStatus != statusApproved {
			return fmt.Errorf("post is %s; only an approved post's target can be requeued", postStatus)
		}
		_, err = tx.ExecContext(ctx, `UPDATE post_targets
			SET status = ?, external_id = '', error = '', updated_at = ? WHERE id = ?`,
			targetWaiting, now, targetID)
		return err
	})
	if err != nil {
		return fmt.Errorf("requeuing target %d: %w", targetID, err)
	}
	return nil
}

// ExpireWeeks cancels every draft and every remaining waiting target belonging
// to a week before the current week, recording post.cancelled for each affected
// post in the same transaction. It returns the number of posts affected.
func (s *Service) ExpireWeeks(ctx context.Context) (int, error) {
	now := s.clock.Now()
	nowMs := store.Ms(now)
	var expired int
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		curWeek, err := weekOf(ctx, s.settings.WithTx(tx), now)
		if err != nil {
			return err
		}
		posts, err := listPosts(ctx, tx, `SELECT `+postColumns+` FROM posts
			WHERE week_of < ? AND (
				status = ? OR EXISTS (SELECT 1 FROM post_targets t WHERE t.post_id = posts.id AND t.status = ?)
			)
			ORDER BY week_of ASC, id ASC`, curWeek, statusDraft, targetWaiting)
		if err != nil {
			return err
		}
		for _, p := range posts {
			if err := s.expirePostTx(ctx, tx, p, nowMs); err != nil {
				return err
			}
			expired++
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("expiring ended weeks: %w", err)
	}
	return expired, nil
}

func (s *Service) expirePostTx(ctx context.Context, tx *sql.Tx, p Post, nowMs int64) error {
	var handedOver bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM post_targets
		WHERE post_id = ? AND status IN (?, ?, ?))`,
		p.ID, targetHandedOver, targetPublished, targetFailed).Scan(&handedOver)
	if err != nil {
		return fmt.Errorf("checking targets for post %d: %w", p.ID, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE post_targets SET status = ?, updated_at = ?
		WHERE post_id = ? AND status = ?`, targetCancelled, nowMs, p.ID, targetWaiting); err != nil {
		return fmt.Errorf("cancelling waiting targets for post %d: %w", p.ID, err)
	}
	// If any target already went out, keep the post's approved status and only
	// cancel the remaining waiting targets.
	if !handedOver && (p.Status == statusDraft || p.Status == statusApproved) {
		if _, err := tx.ExecContext(ctx, `UPDATE posts SET status = ?, decided_at = ? WHERE id = ?`,
			statusCancelled, nowMs, p.ID); err != nil {
			return fmt.Errorf("cancelling post %d: %w", p.ID, err)
		}
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type:   actionlog.PostCancelled,
		Reason: "week_ended",
		Detail: map[string]any{"post_id": p.ID, "week_of": p.WeekOf},
	})
	return err
}

func targetWithPostStatus(ctx context.Context, tx *sql.Tx, targetID int64) (Target, string, error) {
	var (
		tg          Target
		publishedMs sql.NullInt64
		updatedMs   int64
		postStatus  string
	)
	err := tx.QueryRowContext(ctx, `SELECT t.id, t.post_id, t.network, t.status, t.external_id,
			t.url, t.error, t.published_at, t.updated_at, p.status
		FROM post_targets t JOIN posts p ON p.id = t.post_id
		WHERE t.id = ?`, targetID).
		Scan(&tg.ID, &tg.PostID, &tg.Network, &tg.Status, &tg.ExternalID,
			&tg.URL, &tg.Error, &publishedMs, &updatedMs, &postStatus)
	if err != nil {
		return Target{}, "", fmt.Errorf("reading target: %w", err)
	}
	if publishedMs.Valid {
		tg.PublishedAt = store.FromMs(publishedMs.Int64)
	}
	tg.UpdatedAt = store.FromMs(updatedMs)
	return tg, postStatus, nil
}

func safeHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return raw
}
