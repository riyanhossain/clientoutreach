package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// unresolvedRow is a send whose outcome is unknown, which the owner resolves.
// Kind is "email", "post" or "browser".
type unresolvedRow struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Network string `json:"network,omitempty"`
	Action  string `json:"action,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	Lead    string `json:"lead,omitempty"`
	Subject string `json:"subject,omitempty"`
	StepNo  int    `json:"step_no,omitempty"`
	At      string `json:"at"`
}

func addUnresolved(ctx context.Context, svc app.Services, v *channelsView, oc ownerClock) error {
	entries, err := svc.Guard.Unresolved(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		row, err := readUnresolved(ctx, svc, e, oc)
		if err != nil {
			return err
		}
		v.Unresolved = append(v.Unresolved, row)
	}
	return nil
}

func readUnresolved(ctx context.Context, svc app.Services, e safety.LedgerEntry, oc ownerClock) (unresolvedRow, error) {
	row := unresolvedRow{ID: e.ID, At: oc.when(e.IntentAt)}
	if e.PostTargetID != 0 {
		var postID int64
		var network string
		if err := svc.DB.QueryRowContext(ctx, `SELECT post_id, network FROM post_targets WHERE id = ?`, e.PostTargetID).
			Scan(&postID, &network); err != nil {
			return unresolvedRow{}, fmt.Errorf("reading post target %d: %w", e.PostTargetID, err)
		}
		p, _, err := svc.Posts.Get(ctx, postID)
		if err != nil {
			return unresolvedRow{}, err
		}
		row.Kind, row.Network, row.Excerpt = "post", networkLabel(network), clipLine(p.Body, 90)
		return row, nil
	}
	m, err := svc.Messages.Get(ctx, e.MessageID)
	if err != nil {
		return unresolvedRow{}, err
	}
	if err := svc.DB.QueryRowContext(ctx, `SELECT name FROM leads WHERE id = ?`, m.LeadID).Scan(&row.Lead); err != nil {
		return unresolvedRow{}, fmt.Errorf("reading the name of lead %d: %w", m.LeadID, err)
	}
	if e.Channel != "" && e.Channel != "email" {
		row.Kind, row.Network, row.Action = "browser", networkLabel(e.Channel), browserActionWords(e.Action)
		row.Excerpt = clipLine(m.Body, 90)
		return row, nil
	}
	row.Kind, row.Subject, row.StepNo = "email", m.Subject, m.StepNo
	return row, nil
}

func browserActionWords(action string) string {
	switch action {
	case "comment", "message":
		return action
	case "connect":
		return "connection request"
	default:
		return "action"
	}
}

// clipLine is s on a single line, cut to at most limit runes.
func clipLine(s string, limit int) string {
	clean := strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(clean) <= limit {
		return clean
	}
	return string([]rune(clean)[:limit-1]) + "…"
}

// resolveSent records the owner's answer that an unresolved send did go
// out: a post is marked handed over, a message sent.
func resolveSent(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	e, ok := unresolvedEntry(w, r, svc)
	if !ok {
		return
	}
	err := svc.Guard.Confirm(ctx, e.ID, "")
	switch {
	case err != nil:
	case e.PostTargetID != 0:
		err = svc.Posts.MarkHandedOver(ctx, e.PostTargetID, "")
	default:
		err = updateMessage(ctx, svc, e.MessageID, func(m *message.Message) error {
			m.Status, m.SentAt = message.StatusSent, e.IntentAt
			return nil
		})
	}
	answerDone(w, r, err)
}

// resolveNotSent records that an unresolved send did not go out and puts it
// back in line to send or publish.
func resolveNotSent(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	e, ok := unresolvedEntry(w, r, svc)
	if !ok {
		return
	}
	err := svc.Guard.Fail(ctx, e.ID, "the owner found it was not sent")
	switch {
	case err != nil:
	case e.PostTargetID != 0:
		err = svc.Posts.Requeue(ctx, e.PostTargetID)
	default:
		err = updateMessage(ctx, svc, e.MessageID, func(m *message.Message) error {
			slot, err := svc.Guard.NextSlot(ctx, e.Channel, e.Action)
			m.Status, m.ScheduledAt = message.StatusScheduled, slot
			return err
		})
	}
	answerDone(w, r, err)
}

func updateMessage(ctx context.Context, svc app.Services, id int64, change func(*message.Message) error) error {
	m, err := svc.Messages.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := change(&m); err != nil {
		return err
	}
	return svc.Messages.Update(ctx, m)
}

// unresolvedEntry returns the unresolved ledger entry {uid}, or answers 404
// itself and reports false.
func unresolvedEntry(w http.ResponseWriter, r *http.Request, svc app.Services) (safety.LedgerEntry, bool) {
	id, ok := pathInt64(w, r, "uid")
	if !ok {
		return safety.LedgerEntry{}, false
	}
	entries, err := svc.Guard.Unresolved(r.Context())
	if err != nil {
		internalError(w, r, err)
		return safety.LedgerEntry{}, false
	}
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	notFound(w, "no_such_send", "There is no unresolved send with this ID.")
	return safety.LedgerEntry{}, false
}

// answerDone answers an action that has nothing to say: 204, or 500 when it
// failed.
func answerDone(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
