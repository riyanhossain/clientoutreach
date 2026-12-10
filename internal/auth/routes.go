package auth

import (
	"encoding/json"
	"errors"
	"net/http"
)

// passwordRule is the field message for a password of the wrong length.
const passwordRule = "Use 12 to 256 characters."

// Routes mounts /api/auth/* on mux. They sit outside the gate, since a
// signed-out browser needs them, but keep its headers and its origin rule for
// changes.
func (s *Service) Routes(mux *http.ServeMux) {
	route := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !s.refused(w, r, changes(r.Method)) {
				h(w, r)
			}
		}))
	}
	route("POST /api/auth/setup", s.setup)
	route("POST /api/auth/sign-in", s.signIn)
	route("POST /api/auth/sign-out", s.signOut)
	route("GET /api/auth/me", s.me)
	route("GET /api/auth/check", s.check)
	route("POST /api/auth/password", s.password)
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Email, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	token, err := s.CreateOwner(r.Context(), in.Code, in.Email, in.Password)
	switch {
	case errors.Is(err, ErrOwnerExists):
		writeError(w, http.StatusConflict, "owner_exists")
	case errors.Is(err, ErrBadCode):
		writeError(w, http.StatusForbidden, "bad_code")
	case errors.Is(err, errBadEmail):
		invalid(w, "email", "Enter an email address.")
	case errors.Is(err, ErrWeakPassword):
		invalid(w, "password", passwordRule)
	case err != nil:
		fail(w, r, err)
	default:
		http.SetCookie(w, s.cookie(token))
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *Service) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	token, err := s.SignIn(r.Context(), in.Email, in.Password, ClientAddr(r, s.cfg))
	switch {
	case errors.Is(err, ErrBadCredentials):
		writeError(w, http.StatusUnauthorized, "bad_credentials")
	case errors.Is(err, ErrThrottled):
		writeError(w, http.StatusTooManyRequests, "throttled")
	case err != nil:
		fail(w, r, err)
	default:
		http.SetCookie(w, s.cookie(token))
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) signOut(w http.ResponseWriter, r *http.Request) {
	for _, c := range r.CookiesNamed(CookieName) {
		if err := s.SignOut(r.Context(), c.Value); err != nil {
			fail(w, r, err)
			return
		}
	}
	http.SetCookie(w, s.cookie(""))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	token, err := s.sessionToken(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	o, found, err := s.loadOwner(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": map[string]string{"code": "signed_out"}, "setup_needed": !found})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": o.email})
}

// check answers a proxy's forward auth, in front of Postiz on a server (§8).
func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	token, err := s.sessionToken(r)
	switch {
	case err != nil:
		fail(w, r, err)
	case token == "":
		writeError(w, http.StatusUnauthorized, "signed_out")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) password(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, New string }
	if !readJSON(w, r, &in) {
		return
	}
	token, err := s.sessionToken(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	err = s.ChangePassword(r.Context(), token, in.Old, in.New)
	switch {
	case errors.Is(err, errSignedOut):
		writeError(w, http.StatusUnauthorized, "signed_out")
	// Not 401, which the app takes to mean "go to the sign-in screen".
	case errors.Is(err, ErrBadCredentials):
		invalid(w, "old", "That is not your current password.")
	case errors.Is(err, ErrWeakPassword):
		invalid(w, "new", passwordRule)
	case errors.Is(err, ErrThrottled):
		writeError(w, http.StatusTooManyRequests, "throttled")
	case err != nil:
		fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// readJSON reads r's body into v, answering 400 when it is not the JSON
// object expected.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

// invalid answers 422 with one field's message (architecture-web §9).
func invalid(w http.ResponseWriter, field, message string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error": map[string]any{"code": "invalid", "fields": map[string]string{field: message}}})
}
