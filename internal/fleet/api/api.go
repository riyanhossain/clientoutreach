// Package api serves the fleet's internal API, which every bot calls before
// and after it sends (architecture-fleet §6).
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// maxBodyBytes is far above any real request; it stops a stray caller from
// filling the fleet's memory.
const maxBodyBytes = 64 << 10

type handler struct {
	store *fleet.Store
	token string
}

// New returns the internal API over st. Every request must carry
// "Authorization: Bearer <token>"; any other is 401.
func New(st *fleet.Store, token string) http.Handler {
	h := &handler{store: st, token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/check", h.check)
	mux.HandleFunc("POST /api/v1/suppressions", h.suppress)
	mux.HandleFunc("POST /api/v1/contacts", h.claim)
	return h.requireToken(mux)
}

func (h *handler) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		// An empty token would let every caller in, so it lets none in.
		if !ok || h.token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var req fleetclient.CheckRequest
	if !decode(w, r, &req) {
		return
	}
	res, err := h.store.Check(r.Context(), req)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer(w, r, res)
}

func (h *handler) suppress(w http.ResponseWriter, r *http.Request) {
	var e fleetclient.Suppression
	if !decode(w, r, &e) {
		return
	}
	if _, err := h.store.Suppress(r.Context(), e); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) claim(w http.ResponseWriter, r *http.Request) {
	var c fleetclient.Claim
	if !decode(w, r, &c) {
		return
	}
	res, err := h.store.Claim(r.Context(), c)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer(w, r, res)
}

// decode reads the JSON body into v, answering 413 or 400 and returning false
// when it cannot.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(v)
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return true
	case errors.As(err, &tooLarge):
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
	default:
		http.Error(w, "invalid JSON", http.StatusBadRequest)
	}
	return false
}

// fail answers err. Store errors never carry an address, so a refusal's
// message is safe to send back and to log.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, fleet.ErrFreeMailDomain):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case errors.Is(err, fleet.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		slog.ErrorContext(r.Context(), "fleet api request failed", "path", r.URL.Path, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func answer(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.ErrorContext(r.Context(), "fleet api answer failed", "path", r.URL.Path, "err", err)
	}
}
