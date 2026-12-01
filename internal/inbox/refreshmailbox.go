package inbox

import "context"

// RefreshMailbox reads mailbox id of the pool now, from its own cursor, so
// a reply that reached it since the last poll is handled before it sends
// again. It does nothing while the channel is disabled.
func (s *Service) RefreshMailbox(ctx context.Context, id int64) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	if on, err := s.channelOn(ctx, s.fetcher.Name()); err != nil || !on {
		return err
	}
	m, err := s.pool.Get(ctx, id)
	if err != nil {
		return err
	}
	return s.read(ctx, m)
}
