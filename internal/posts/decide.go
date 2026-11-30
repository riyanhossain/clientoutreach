package posts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Approve marks draft post id as approved and records post.approved in the same
// transaction. It refuses a post that is not a draft, has missing facts, or
// fails Validate against the bot's current identity.
func (s *Service) Approve(ctx context.Context, id int64) error {
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		p, _, err := getPost(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Status != statusDraft {
			return fmt.Errorf("post is %s; only a draft can be approved", p.Status)
		}
		profile, err := s.settings.WithTx(tx).Profile(ctx)
		if err != nil {
			return fmt.Errorf("reading profile: %w", err)
		}
		if err := checkApprovable(p, profile); err != nil {
			return err
		}
		return s.approveTx(ctx, tx, p, now)
	})
	if err != nil {
		return fmt.Errorf("approving post %d: %w", id, err)
	}
	return nil
}

// ApproveWeek approves every draft in weekOf that has no missing facts and
// passes Validate, leaving any other drafts waiting for the owner.
func (s *Service) ApproveWeek(ctx context.Context, weekOf string) (int, error) {
	now := store.Ms(s.clock.Now())
	var approved int
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		profile, err := s.settings.WithTx(tx).Profile(ctx)
		if err != nil {
			return fmt.Errorf("reading profile: %w", err)
		}
		drafts, err := listPosts(ctx, tx, `SELECT `+postColumns+` FROM posts
			WHERE week_of = ? AND status = ? ORDER BY scheduled_at ASC, id ASC`, weekOf, statusDraft)
		if err != nil {
			return err
		}
		for _, p := range drafts {
			if checkApprovable(p, profile) != nil {
				continue
			}
			if err := s.approveTx(ctx, tx, p, now); err != nil {
				return err
			}
			approved++
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("approving week %s: %w", weekOf, err)
	}
	return approved, nil
}

func checkApprovable(p Post, profile settings.OwnerProfile) error {
	if len(p.Missing) > 0 {
		return fmt.Errorf("missing facts: %s", strings.Join(p.Missing, "; "))
	}
	if problems := Validate(p.Body, p.Networks, profile); len(problems) > 0 {
		return errors.New(strings.Join(problems, " "))
	}
	return nil
}

func (s *Service) approveTx(ctx context.Context, tx *sql.Tx, p Post, now int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE posts SET status = ?, decided_at = ? WHERE id = ?`,
		statusApproved, now, p.ID); err != nil {
		return fmt.Errorf("updating post %d: %w", p.ID, err)
	}
	_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type:   actionlog.PostApproved,
		Detail: map[string]any{"post_id": p.ID, "week_of": p.WeekOf},
	})
	return err
}

// Edit replaces post id's body, keeping the first original_body, clearing
// missing facts, returning an approved post to draft, and recording post.edited
// in the same transaction. A post with any target already handed over cannot be
// edited.
func (s *Service) Edit(ctx context.Context, id int64, body string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		p, err := editablePost(ctx, tx, id)
		if err != nil {
			return err
		}
		// original_body reads the pre-update value, preserving the first draft body.
		if _, err := tx.ExecContext(ctx, `UPDATE posts
			SET body = ?, original_body = COALESCE(original_body, body),
			    status = ?, decided_at = NULL, missing_json = '[]'
			WHERE id = ?`, body, statusDraft, id); err != nil {
			return fmt.Errorf("updating post: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.PostEdited,
			Detail: map[string]any{
				"post_id":     id,
				"week_of":     p.WeekOf,
				"old_length":  len(p.Body),
				"new_length":  len(body),
				"from_status": p.Status,
			},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("editing post %d: %w", id, err)
	}
	return nil
}

// Reject marks post id as rejected, sets its waiting targets to cancelled, and
// records post.rejected in the same transaction. A post with any target already
// handed over cannot be rejected.
func (s *Service) Reject(ctx context.Context, id int64, reason string) error {
	return s.withdraw(ctx, id, statusRejected, actionlog.PostRejected, strings.TrimSpace(reason))
}

// Cancel marks post id as cancelled, sets its waiting targets to cancelled, and
// records post.cancelled in the same transaction. A post with any target
// already handed over cannot be cancelled.
func (s *Service) Cancel(ctx context.Context, id int64) error {
	return s.withdraw(ctx, id, statusCancelled, actionlog.PostCancelled, "")
}

func (s *Service) withdraw(ctx context.Context, id int64, status, actionType, reason string) error {
	now := store.Ms(s.clock.Now())
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		p, err := editablePost(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE posts SET status = ?, decided_at = ? WHERE id = ?`,
			status, now, id); err != nil {
			return fmt.Errorf("updating post: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE post_targets SET status = ?, updated_at = ?
			WHERE post_id = ? AND status = ?`, targetCancelled, now, id, targetWaiting); err != nil {
			return fmt.Errorf("cancelling waiting targets: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:   actionType,
			Reason: reason,
			Detail: map[string]any{"post_id": id, "week_of": p.WeekOf},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("setting post %d %s: %w", id, status, err)
	}
	return nil
}

// editablePost loads post id and rejects the change if it is already rejected
// or cancelled, or if any of its targets has left the waiting state for a
// network (handed_over, published or failed).
func editablePost(ctx context.Context, tx *sql.Tx, id int64) (Post, error) {
	p, err := scanPost(tx.QueryRowContext(ctx, `SELECT `+postColumns+` FROM posts WHERE id = ?`, id))
	if err != nil {
		return Post{}, fmt.Errorf("reading post: %w", err)
	}
	if p.Status != statusDraft && p.Status != statusApproved {
		return Post{}, fmt.Errorf("post is %s and can no longer change", p.Status)
	}
	var handedOver bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM post_targets
		WHERE post_id = ? AND status IN (?, ?, ?))`,
		id, targetHandedOver, targetPublished, targetFailed).Scan(&handedOver)
	if err != nil {
		return Post{}, fmt.Errorf("checking post targets: %w", err)
	}
	if handedOver {
		return Post{}, errors.New("post has a target already handed over and can no longer change")
	}
	return p, nil
}
