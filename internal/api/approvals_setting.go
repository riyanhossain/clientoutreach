package api

import (
	"context"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/app"
)

// causeSendWithoutReviewOff is the trust change's cause when the owner turns
// send_without_review off.
const causeSendWithoutReviewOff = "send_without_review_off"

// addSendWithoutReview adds whether the agent sends without the owner's
// review, and the campaigns that start at once when it is turned on: the
// active ones that have already earned trust (architecture-r9 §8.4).
func addSendWithoutReview(ctx context.Context, svc app.Services, out *settingsResponse) error {
	on, err := svc.Settings.SendWithoutReview(ctx)
	if err != nil {
		return err
	}
	out.SendWithoutReview, out.WillStart = on, []willStartCampaign{}
	rows, err := svc.DB.QueryContext(ctx, `SELECT id, name FROM campaigns
		WHERE trust = 'trusted' AND status = 'active' ORDER BY name, id`)
	if err != nil {
		return fmt.Errorf("listing trusted campaigns: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c willStartCampaign
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return fmt.Errorf("scanning trusted campaign: %w", err)
		}
		out.WillStart = append(out.WillStart, c)
	}
	return rows.Err()
}

// saveSendWithoutReview saves the owner's choice, when one was sent, and
// records settings.changed. Turning it off first returns every campaign to
// review all and every step no person approved to Approvals; the setting is
// saved last, so a failure part way leaves it on for the owner to try again.
func saveSendWithoutReview(ctx context.Context, svc app.Services, on *bool) error {
	if on == nil {
		return nil
	}
	was, err := svc.Settings.SendWithoutReview(ctx)
	if err != nil {
		return err
	}
	if was && !*on {
		if err := svc.Approvals.ReviewAll(ctx, causeSendWithoutReviewOff); err != nil {
			return err
		}
		if err := svc.Approvals.ReturnUnreviewed(ctx); err != nil {
			return err
		}
	}
	return saveSetting(ctx, svc, "send_without_review", *on)
}
