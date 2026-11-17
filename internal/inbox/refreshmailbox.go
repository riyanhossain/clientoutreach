package inbox

import "context"

// RefreshMailbox reads mailbox id of the pool now, as the sequence runner
// asks before it sends from that mailbox, so a reply that arrived there since
// the last poll stops its enrolment first. The inbox reads version 1's
// mailbox, which is mailbox 1 of the pool, so it reads that mailbox for every
// id until it reads each mailbox of the pool on its own (CO-059).
func (s *Service) RefreshMailbox(ctx context.Context, _ int64) error {
	return s.Refresh(ctx)
}
