package api

import (
	"context"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

type campaignStepResultJSON struct {
	StepNo   int              `json:"step_no"`
	Sent     int              `json:"sent"`
	Replies  campaignRateJSON `json:"replies"`
	Positive campaignRateJSON `json:"positive"`
}

// campaignStepResults gives each step's sends and, out of them, its replies
// and positive replies as rates.
func campaignStepResults(ctx context.Context, svc app.Services, campaignID int64) ([]campaignStepResultJSON, error) {
	counts, err := svc.Results.Steps(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	out := make([]campaignStepResultJSON, 0, len(counts))
	for _, c := range counts {
		out = append(out, campaignStepResultJSON{
			StepNo: c.StepNo, Sent: c.Sent,
			Replies:  campaignRate(results.RangeOf(c.Replied, c.Sent)),
			Positive: campaignRate(results.RangeOf(c.Positive, c.Sent)),
		})
	}
	return out, nil
}
