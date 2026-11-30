package web

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

type briefView struct {
	Brief          string
	Saved          bool
	StartHint      string
	SpeaksAs       string
	PostalAddress  string
	BookingURL     string
	ProofAndPrices string
}

func (s *Server) briefPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	brief, err := s.d.Settings.BotBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hint, err := s.d.Settings.BotStartHint(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	profile, err := s.d.Settings.Profile(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "brief/brief", briefView{
		Brief:          brief,
		Saved:          strings.TrimSpace(brief) != "",
		StartHint:      hint,
		SpeaksAs:       joinNonEmpty(", ", profile.Name, profile.BusinessName),
		PostalAddress:  profile.BusinessAddress,
		BookingURL:     profile.BookingURL,
		ProofAndPrices: proofSummary(profile),
	})
}

func (s *Server) saveBrief(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	brief := strings.TrimSpace(r.PostForm.Get("brief"))
	err := store.InTx(ctx, s.d.DB, func(tx *sql.Tx) error {
		st := s.d.Settings.WithTx(tx)
		cur, err := st.BotBrief(ctx)
		if err != nil {
			return err
		}
		if cur == brief {
			return nil
		}
		if err := st.SetBotBrief(ctx, brief); err != nil {
			return err
		}
		_, err = s.d.Log.RecordTx(ctx, tx, actionlog.Entry{
			Type:   actionlog.SettingsChanged,
			Detail: map[string]any{"key": "bot_brief"},
		})
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/brief", http.StatusSeeOther)
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func proofSummary(p settings.OwnerProfile) string {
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
