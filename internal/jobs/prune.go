package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// pruneAfter is how long a finished job is kept. The action log keeps the
// history after the row is gone.
const pruneAfter = 30 * 24 * time.Hour

// prune handles jobs.prune: it deletes done and dead jobs that finished more
// than 30 days ago.
func (q *Queue) prune(ctx context.Context, _ json.RawMessage) error {
	_, err := q.db.ExecContext(ctx, `DELETE FROM jobs WHERE status IN ('done', 'dead') AND finished_at < ?`,
		store.Ms(q.clock.Now().Add(-pruneAfter)))
	if err != nil {
		return fmt.Errorf("pruning finished jobs: %w", err)
	}
	return nil
}
