package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// briefView is the Brief screen: the owner's brief, the starting point, and
// who the agent speaks as, from the profile.
type briefView struct {
	Brief          string `json:"brief"`
	Saved          bool   `json:"saved"`
	StartHint      string `json:"start_hint"`
	SpeaksAs       string `json:"speaks_as"`
	PostalAddress  string `json:"postal_address"`
	BookingURL     string `json:"booking_url"`
	ProofAndPrices string `json:"proof_and_prices"`
}

func (s *server) getBrief(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	v, err := readBrief(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) putBrief(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var req struct{ Brief string }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	ctx := r.Context()
	brief := strings.TrimSpace(req.Brief)
	err := store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		st := svc.Settings.WithTx(tx)
		cur, err := st.BotBrief(ctx)
		if err != nil || cur == brief {
			return err
		}
		if err := st.SetBotBrief(ctx, brief); err != nil {
			return err
		}
		_, err = svc.Log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SettingsChanged,
			Detail: map[string]any{"key": "bot_brief"}})
		return err
	})
	if err != nil {
		internalError(w, r, err)
		return
	}
	s.getBrief(w, r, nil, svc)
}

func readBrief(ctx context.Context, svc app.Services) (briefView, error) {
	brief, err := svc.Settings.BotBrief(ctx)
	if err != nil {
		return briefView{}, err
	}
	hint, err := svc.Settings.BotStartHint(ctx)
	if err != nil {
		return briefView{}, err
	}
	p, err := svc.Settings.Profile(ctx)
	if err != nil {
		return briefView{}, err
	}
	return briefView{
		Brief:          brief,
		Saved:          strings.TrimSpace(brief) != "",
		StartHint:      hint,
		SpeaksAs:       briefJoin(", ", p.Name, p.BusinessName),
		PostalAddress:  p.BusinessAddress,
		BookingURL:     p.BookingURL,
		ProofAndPrices: briefProof(p),
	}, nil
}

func briefJoin(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

// briefProof sums up the profile's past work and prices in one line.
func briefProof(p settings.OwnerProfile) string {
	var parts []string
	switch len(p.Portfolio) {
	case 0:
	case 1:
		parts = append(parts, "1 past project linked")
	default:
		parts = append(parts, fmt.Sprintf("%d past projects linked", len(p.Portfolio)))
	}
	var prices []string
	for _, pr := range p.PriceRanges {
		unit := strings.TrimSpace(pr.Currency)
		if unit == "" || unit == "USD" {
			prices = append(prices, fmt.Sprintf("%s $%d to $%d", pr.Service, pr.From, pr.To))
		} else {
			prices = append(prices, fmt.Sprintf("%s %d to %d %s", pr.Service, pr.From, pr.To, unit))
		}
	}
	if len(prices) > 0 {
		parts = append(parts, strings.Join(prices, ", "))
	}
	return strings.Join(parts, "; ")
}
