package fleet

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"
)

// WriteSuppressionsCSV writes the shared do-not-contact list to w as CSV, a
// header then every entry in the order added: kind, value, reason and
// added_at in RFC 3339. It holds people's addresses, so it is never logged.
func (s *Store) WriteSuppressionsCSV(ctx context.Context, w io.Writer) error {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, value, reason, created_at FROM suppressions ORDER BY id`)
	if err != nil {
		return fmt.Errorf("reading the do-not-contact list: %w", err)
	}
	defer rows.Close()
	out := csv.NewWriter(w)
	if err := out.Write([]string{"kind", "value", "reason", "added_at"}); err != nil {
		return fmt.Errorf("writing the do-not-contact list: %w", err)
	}
	for rows.Next() {
		var kind, value, reason string
		var at int64
		if err := rows.Scan(&kind, &value, &reason, &at); err != nil {
			return fmt.Errorf("reading the do-not-contact list: %w", err)
		}
		if err := out.Write([]string{kind, asText(value), asText(reason), fromMs(at).Format(time.RFC3339)}); err != nil {
			return fmt.Errorf("writing the do-not-contact list: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the do-not-contact list: %w", err)
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return fmt.Errorf("writing the do-not-contact list: %w", err)
	}
	return nil
}

// asText keeps a spreadsheet from running a value written by someone else as
// a formula, by starting it with an apostrophe.
func asText(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
