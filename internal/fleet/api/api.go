// Package api serves the fleet's internal API, which every bot calls before
// and after it sends (architecture-fleet §6).
package api

import (
	"context"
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
	store   *fleet.Store
	tokens  [5]string // tokens[n-1] is bot n's own
	browser Browser
}

// slotKey carries the slot whose token a request bears.
type slotKey struct{}

// New returns the internal API over st, with the browser calls under
// /api/v1/browser/ run by b. tokens[n-1] is bot n's own token. Every request
// must carry "Authorization: Bearer <a bot's token>", which says which bot is
// calling; any other is 401. A body whose Slot is another bot's is 403 and
// writes nothing.
func New(st *fleet.Store, tokens [5]string, b Browser) http.Handler {
	h := &handler{store: st, tokens: tokens, browser: b}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/check", h.check)
	mux.HandleFunc("POST /api/v1/suppressions", h.suppress)
	mux.HandleFunc("POST /api/v1/contacts", h.claim)
	mux.HandleFunc("POST /api/v1/server-pauses", serverReport(st.PauseServer))
	mux.HandleFunc("POST /api/v1/server-resumes", serverReport(st.ResumeServer))
	mux.HandleFunc("POST /api/v1/browser/lease", h.lease)
	mux.HandleFunc("POST /api/v1/browser/release", h.release)
	mux.HandleFunc("POST /api/v1/browser/act", h.act)
	mux.HandleFunc("POST /api/v1/browser/read", h.read)
	mux.HandleFunc("GET /api/v1/browser/accounts", h.accounts)
	return h.requireToken(mux)
}

func (h *handler) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slot := h.slotOf(r.Header.Get("Authorization"))
		if slot == 0 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), slotKey{}, slot)))
	})
}

// slotOf returns the slot whose token auth bears, or 0. Every token is
// compared in constant time, so how long the answer takes does not tell a
// caller which bot's token it came close to.
func (h *handler) slotOf(auth string) int {
	got, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok {
		return 0
	}
	slot := 0
	for i, tok := range h.tokens {
		// An empty token would let every caller in, so it lets none in.
		if tok != "" && subtle.ConstantTimeCompare([]byte(got), []byte(tok)) == 1 {
			slot = i + 1
		}
	}
	return slot
}

// ownSlot reports whether slot is the one the request's token names, and
// answers 403 when it is not: a bot may speak only for itself.
func ownSlot(w http.ResponseWriter, r *http.Request, slot int) bool {
	if slot != r.Context().Value(slotKey{}).(int) {
		http.Error(w, "this token is another slot's", http.StatusForbidden)
		return false
	}
	return true
}

func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var req fleetclient.CheckRequest
	if !decode(w, r, &req) || !ownSlot(w, r, req.Slot) {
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
	if !decode(w, r, &e) || !ownSlot(w, r, e.Slot) {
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
	if !decode(w, r, &c) || !ownSlot(w, r, c.Slot) {
		return
	}
	res, err := h.store.Claim(r.Context(), c)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer(w, r, res)
}

// serverReport returns the handler for a bot's report about the owner's mail
// server, which record applies: 204, or 400 for a report it cannot act on.
func serverReport(record func(context.Context, fleetclient.ServerPause) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p fleetclient.ServerPause
		if !decode(w, r, &p) || !ownSlot(w, r, p.Slot) {
			return
		}
		if err := record(r.Context(), p); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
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
