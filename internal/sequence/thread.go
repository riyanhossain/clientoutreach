package sequence

import (
	"context"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// threadStart returns step 1 of m's enrolment when m, an email step after
// the first, goes out as a reply in step 1's thread: step 1 must be an email
// that was sent and has its Message-ID. Otherwise m goes unthreaded under its
// own subject, so no email carries "Re:" without answering a message the
// lead really received.
func (r *Runner) threadStart(ctx context.Context, m message.Message) (message.Message, bool, error) {
	if m.EnrollmentID == 0 || m.StepNo < 2 {
		return message.Message{}, false, nil
	}
	steps, err := r.messages.ListByEnrollment(ctx, m.EnrollmentID)
	if err != nil {
		return message.Message{}, false, err
	}
	for _, s := range steps {
		if s.StepNo == 1 && s.Channel == "email" && s.Status == message.StatusSent && s.ExternalID != "" {
			return s, true, nil
		}
	}
	return message.Message{}, false, nil
}
