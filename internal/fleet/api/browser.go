package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// Browser runs a bot's browser calls (architecture-fleet §16.5); *app.App is
// the one. A refusal is a *fleetclient.Refusal, and a bot that uses no
// environment gets fleetclient.ErrNoEnvironment.
type Browser interface {
	Lease(ctx context.Context, slot int) (fleetclient.Lease, error)
	Release(ctx context.Context, slot int, id string) error
	Act(ctx context.Context, a fleetclient.Act) (fleetclient.ActResult, error)
	Read(ctx context.Context, r fleetclient.Read) ([]fleetclient.ReadItem, error)
	Accounts(ctx context.Context, slot int) ([]fleetclient.Account, error)
}

func (h *handler) lease(w http.ResponseWriter, r *http.Request) {
	var l fleetclient.Lease
	if !decode(w, r, &l) || !ownSlot(w, r, l.Slot) {
		return
	}
	got, err := h.browser.Lease(r.Context(), l.Slot)
	if err != nil {
		browserFail(w, r, err, http.StatusInternalServerError)
		return
	}
	answer(w, r, got)
}

func (h *handler) release(w http.ResponseWriter, r *http.Request) {
	var l fleetclient.Lease
	if !decode(w, r, &l) || !ownSlot(w, r, l.Slot) {
		return
	}
	if err := h.browser.Release(r.Context(), l.Slot, l.ID); err != nil {
		browserFail(w, r, err, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// act answers 502 for any error but a refusal: the bot can't tell whether
// the network acted, so it shows the send to the owner (invariant 2).
func (h *handler) act(w http.ResponseWriter, r *http.Request) {
	var a fleetclient.Act
	if !decode(w, r, &a) || !ownSlot(w, r, a.Slot) {
		return
	}
	res, err := h.browser.Act(r.Context(), a)
	if err != nil {
		browserFail(w, r, err, http.StatusBadGateway)
		return
	}
	answer(w, r, res)
}

func (h *handler) read(w http.ResponseWriter, r *http.Request) {
	var rd fleetclient.Read
	if !decode(w, r, &rd) || !ownSlot(w, r, rd.Slot) {
		return
	}
	items, err := h.browser.Read(r.Context(), rd)
	if err != nil {
		browserFail(w, r, err, http.StatusInternalServerError)
		return
	}
	answer(w, r, items)
}

func (h *handler) accounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.browser.Accounts(r.Context(), r.Context().Value(slotKey{}).(int))
	if err != nil {
		browserFail(w, r, err, http.StatusInternalServerError)
		return
	}
	answer(w, r, accounts)
}

// browserFail answers err: 409 with a refusal, 404 when the bot uses no
// environment, 400 for an invalid request, and otherwise status, logged.
// Errors here never carry a handle, a target, text or a page.
func browserFail(w http.ResponseWriter, r *http.Request, err error, status int) {
	var ref *fleetclient.Refusal
	switch {
	case errors.As(err, &ref):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		if err := json.NewEncoder(w).Encode(ref); err != nil {
			slog.ErrorContext(r.Context(), "fleet api answer failed", "path", r.URL.Path, "err", err)
		}
	case errors.Is(err, fleetclient.ErrNoEnvironment):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, fleet.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		slog.ErrorContext(r.Context(), "fleet browser request failed", "path", r.URL.Path, "err", err)
		http.Error(w, http.StatusText(status), status)
	}
}
