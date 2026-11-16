package drafting

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

// HandleSequence is the draft.sequence job handler. Its payload is
// {"enrollment_id": n}; an enrolment no longer in drafting is skipped.
func (s *Service) HandleSequence(ctx context.Context, payload json.RawMessage) error {
	var p struct {
		EnrollmentID int64 `json:"enrollment_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding draft.sequence payload: %w", err))
	}
	return s.draft(ctx, p.EnrollmentID)
}
