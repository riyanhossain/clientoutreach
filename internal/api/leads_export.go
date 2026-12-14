package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// exportBatch is how many leads one leads.Service.List call reads, its most.
const exportBatch = 500

var exportHeader = []string{"name", "domain", "email", "city", "country", "stage", "score", "verdict",
	"last_contacted"}

// leadsCSV answers every lead that matches the Leads list's ?q=, ?stage=,
// ?segment= and ?country=, newest first, as a file to download. It holds
// people's addresses, so the browser keeps no copy.
func (s *server) leadsCSV(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	q := r.URL.Query()
	f := leads.Filter{Segment: q.Get("segment"), Country: q.Get("country"), Query: q.Get("q"), Limit: exportBatch}
	if st := leads.Stage(q.Get("stage")); st != "" {
		f.Stages = []leads.Stage{st}
	}
	// Written in full first, so a failure still answers a clean 500.
	var b bytes.Buffer
	if err := writeLeadsCSV(r.Context(), svc, f, &b); err != nil {
		internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="leads.csv"`)
	if _, err := w.Write(b.Bytes()); err != nil {
		slog.ErrorContext(r.Context(), "writing the leads file", "err", err)
	}
}

// writeLeadsCSV writes the header, then a row for each lead matching f,
// reading them exportBatch at a time.
func writeLeadsCSV(ctx context.Context, svc app.Services, f leads.Filter, out io.Writer) error {
	w := csv.NewWriter(out)
	if err := w.Write(exportHeader); err != nil {
		return fmt.Errorf("writing the leads file: %w", err)
	}
	for {
		list, err := svc.Leads.List(ctx, f)
		if err != nil {
			return err
		}
		for _, l := range list {
			row, err := exportRow(ctx, svc, l)
			if err != nil {
				return err
			}
			if err := w.Write(row); err != nil {
				return fmt.Errorf("writing the leads file: %w", err)
			}
		}
		if len(list) < exportBatch {
			break
		}
		f.Offset += exportBatch
	}
	w.Flush()
	return w.Error()
}

// exportRow is lead l's row, in exportHeader's order.
func exportRow(ctx context.Context, svc app.Services, l leads.Lead) ([]string, error) {
	ids, err := svc.Leads.Identities(ctx, l.ID)
	if err != nil {
		return nil, err
	}
	var emails []string
	for _, id := range ids {
		if id.Kind == "email" {
			emails = append(emails, id.Value)
		}
	}
	v, verified, err := svc.Verify.Latest(ctx, l.ID)
	if err != nil {
		return nil, err
	}
	verdict := ""
	if verified {
		verdict = v.Verdict
	}
	var sentMs int64
	if err := svc.DB.QueryRowContext(ctx, `SELECT coalesce(max(sent_at), 0) FROM messages
		WHERE lead_id = ? AND direction = 'out' AND status = 'sent'`, l.ID).Scan(&sentMs); err != nil {
		return nil, fmt.Errorf("reading lead %d's last sent message: %w", l.ID, err)
	}
	last := ""
	if sentMs != 0 {
		last = store.FromMs(sentMs).Format(time.RFC3339)
	}
	sc := ""
	if p := score(l); p != nil {
		sc = strconv.Itoa(*p)
	}
	row := []string{l.Name, l.Domain, strings.Join(emails, "; "), l.City, l.Country, string(l.Stage), sc, verdict, last}
	for i, cell := range row {
		row[i] = exportText(cell)
	}
	return row, nil
}

// exportText keeps a spreadsheet from running a cell written by someone else
// as a formula, by starting it with an apostrophe.
func exportText(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
