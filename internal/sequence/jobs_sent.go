package sequence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// confirmedQuery finds the messages left sending whose send the guard
// confirmed: the write after Confirm failed, or the run stopped before it.
const confirmedQuery = `
SELECT m.id, m.lead_id, m.channel, m.action, coalesce(m.enrollment_id, 0), coalesce(m.step_no, 0),
	l.external_id, l.confirmed_at
FROM messages m JOIN send_ledger l ON l.message_id = m.id
WHERE m.status = 'sending' AND l.confirmed_at IS NOT NULL
ORDER BY m.id`

// markConfirmed records as sent, at its confirmation, each message left
// sending whose send was confirmed. It reads them all before recording any:
// the pool has one connection.
func (r *Runner) markConfirmed(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, confirmedQuery)
	if err != nil {
		return fmt.Errorf("listing confirmed messages left sending: %w", err)
	}
	type confirmed struct {
		m          message.Message
		externalID string
		atMs       int64
	}
	var found []confirmed
	for rows.Next() {
		var c confirmed
		if err := rows.Scan(&c.m.ID, &c.m.LeadID, &c.m.Channel, &c.m.Action, &c.m.EnrollmentID, &c.m.StepNo,
			&c.externalID, &c.atMs); err != nil {
			rows.Close()
			return fmt.Errorf("listing confirmed messages left sending: %w", err)
		}
		found = append(found, c)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("listing confirmed messages left sending: %w", err)
	}
	for _, c := range found {
		if err := r.recordSent(ctx, c.m, c.externalID, store.FromMs(c.atMs)); err != nil {
			return err
		}
	}
	return nil
}

// recordSent records that m, still sending, went out at at with
// externalID, once its send is confirmed. The message and, for the last
// step, the enrolment change in one transaction; a first contact or a
// browser action moves the lead to contacted. A message no longer sending
// was recorded already, by its send or by an earlier tick, and is left.
func (r *Runner) recordSent(ctx context.Context, m message.Message, externalID string, at time.Time) error {
	last, err := r.lastStep(ctx, m)
	if err != nil {
		return err
	}
	var marked bool
	err = store.InTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE messages SET status = 'sent', sent_at = ?, external_id = ?
			WHERE id = ? AND status = 'sending'`, store.Ms(at), externalID, m.ID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if marked = n == 1; err != nil || !marked || !last {
			return err
		}
		return complete(ctx, tx, m.EnrollmentID, at)
	})
	if err != nil {
		return fmt.Errorf("recording message %d as sent: %w", m.ID, err)
	}
	if !marked {
		return nil
	}
	if m.Channel != "email" {
		// A lead already further along, such as one who wrote back, stays there.
		err := r.leads.SetStage(ctx, m.LeadID, leads.StageContacted, action(m))
		if errors.Is(err, leads.ErrIllegalStage) {
			return nil
		}
		return err
	}
	if action(m) != "first_contact" {
		return nil
	}
	return r.leads.SetStage(ctx, m.LeadID, leads.StageContacted, "first_contact")
}
