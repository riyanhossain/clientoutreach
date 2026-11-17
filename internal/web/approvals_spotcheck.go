package web

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// addSpotCheck adds what a spot check shows beyond a sequence: when its first
// email went out, which is the day its other steps count from, and whether
// its campaign is still trusted (architecture-fleet §13.3).
func (s *Server) addSpotCheck(ctx context.Context, v *itemView, enrollmentID int64, msgs []message.Message, now time.Time) (time.Time, error) {
	if err := s.d.DB.QueryRowContext(ctx, `SELECT campaign_id FROM enrollments WHERE id = ?`, enrollmentID).
		Scan(&v.CampaignID); err != nil {
		return time.Time{}, fmt.Errorf("reading the campaign of enrollment %d: %w", enrollmentID, err)
	}
	trust, err := s.campaignTrust(ctx, v.CampaignID)
	if err != nil {
		return time.Time{}, err
	}
	v.TrustedSince = trust.Since
	start := now
	for _, m := range msgs {
		if m.StepNo == 1 && !m.SentAt.IsZero() {
			start, v.FirstSent = m.SentAt, when(m.SentAt, now)
		}
	}
	return start, nil
}

// stillToCome reports whether m has not started to go out, so the owner may
// still edit it, as approval.EditMessage allows.
func stillToCome(m message.Message) bool {
	return slices.Contains([]string{message.StatusDraft, message.StatusApproved, message.StatusScheduled}, m.Status)
}

// sentHeading says when a message went out: "Sent today at 09:14".
func sentHeading(t, now time.Time) string {
	t = t.In(now.Location())
	if sameDay(t, now) {
		return "Sent today at " + t.Format("15:04")
	}
	return "Sent " + t.Format("Mon 2 Jan") + " at " + t.Format("15:04")
}
