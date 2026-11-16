package fleet

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Sample is one resource reading of a container. CPUMilli is in tenths of a
// percent.
type Sample struct {
	At                         time.Time
	Container                  string
	CPUMilli                   int
	MemBytes, RxBytes, TxBytes int64
}

// AddSamples stores samples in one transaction.
func (s *Store) AddSamples(ctx context.Context, samples []Sample) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, sm := range samples {
			if _, err := tx.ExecContext(ctx, `INSERT INTO samples (at, container, cpu_milli, mem_bytes, rx_bytes, tx_bytes)
				VALUES (?, ?, ?, ?, ?, ?)`, ms(sm.At), sm.Container, sm.CPUMilli, sm.MemBytes, sm.RxBytes, sm.TxBytes); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("adding samples: %w", err)
	}
	return nil
}

// Samples returns container's samples taken at or after since, oldest first.
func (s *Store) Samples(ctx context.Context, container string, since time.Time) ([]Sample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, cpu_milli, mem_bytes, rx_bytes, tx_bytes FROM samples
		WHERE container = ? AND at >= ? ORDER BY at`, container, ms(since))
	if err != nil {
		return nil, fmt.Errorf("reading samples of %s: %w", container, err)
	}
	defer rows.Close()
	var samples []Sample
	for rows.Next() {
		sm := Sample{Container: container}
		var at int64
		if err := rows.Scan(&at, &sm.CPUMilli, &sm.MemBytes, &sm.RxBytes, &sm.TxBytes); err != nil {
			return nil, fmt.Errorf("reading samples of %s: %w", container, err)
		}
		sm.At = fromMs(at)
		samples = append(samples, sm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading samples of %s: %w", container, err)
	}
	return samples, nil
}

// PruneSamples deletes every sample taken before before, and returns how many
// it deleted.
func (s *Store) PruneSamples(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM samples WHERE at < ?`, ms(before))
	if err != nil {
		return 0, fmt.Errorf("pruning samples: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("pruning samples: %w", err)
	}
	return n, nil
}
