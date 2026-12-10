package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

const maxBodyBytes = 1 << 20

// apiError is the body of every error the API answers with, under "error".
// Message and Fields never carry a secret, a message body or an email
// address (R8-5, coding standards §4).
type apiError struct {
	Code    string            `json:"code"`
	Message string            `json:"message,omitempty"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing a JSON response", "err", err)
	}
}

// readJSON decodes the request's body into v, refusing a body over 1 MB and
// any field v does not have. On an error the handler answers
// badRequest(w, "bad_json", err.Error()).
func readJSON(r *http.Request, v any) error {
	// No ResponseWriter: the handler writes the 400 itself.
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return errors.New("the body is over 1 MB")
		}
		return fmt.Errorf("the body is not the JSON this route takes: %w", err)
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, e apiError) {
	writeJSON(w, status, struct {
		Error apiError `json:"error"`
	}{e})
}

func badRequest(w http.ResponseWriter, code, message string) {
	writeError(w, http.StatusBadRequest, apiError{Code: code, Message: message})
}

func notFound(w http.ResponseWriter, code, message string) {
	writeError(w, http.StatusNotFound, apiError{Code: code, Message: message})
}

func conflict(w http.ResponseWriter, code, message string) {
	writeError(w, http.StatusConflict, apiError{Code: code, Message: message})
}

// invalid answers 422 with a message per field the owner must change.
func invalid(w http.ResponseWriter, fields map[string]string) {
	writeError(w, http.StatusUnprocessableEntity, apiError{Code: "invalid", Fields: fields})
}

// internalError logs err once and answers 500 without its detail.
func internalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "api request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, apiError{Code: "internal",
		Message: "Something went wrong on the server. Its log says what."})
}
