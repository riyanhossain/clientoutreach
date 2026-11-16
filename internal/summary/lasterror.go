package summary

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// fillLastError reports the newest job.dead or channel.stopped in 24 hours.
// Its text is built from the job kind or the channel name only: an action's
// reason can quote a mail server's answer, which may hold an address.
func (s *Service) fillLastError(ctx context.Context, sum *fleetclient.Summary, now, _ time.Time) error {
	var at int64
	var typ, channel, kind string
	err := s.db.QueryRowContext(ctx, `SELECT at, type, channel, COALESCE(json_extract(detail_json, '$.kind'), '')
		FROM actions WHERE type IN (?, ?) AND at >= ? ORDER BY at DESC, id DESC LIMIT 1`,
		actionlog.JobDead, actionlog.ChannelStopped, store.Ms(now.Add(-24*time.Hour))).
		Scan(&at, &typ, &channel, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the last error: %w", err)
	}
	text := "Sending on " + channel + " stopped and waits for you to resume it."
	if typ == actionlog.JobDead {
		text = "A " + kind + " job failed and will not be retried."
	}
	sum.LastError = &fleetclient.SummaryError{At: store.FromMs(at), Text: text}
	return nil
}
