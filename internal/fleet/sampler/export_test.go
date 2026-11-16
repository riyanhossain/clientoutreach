package sampler

import "context"

// Round runs one sampling round, as Run does every 15 seconds.
func (s *Sampler) Round(ctx context.Context) { s.round(ctx) }
