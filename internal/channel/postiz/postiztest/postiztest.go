// Package postiztest is an in-process fake of Postiz's public API: the
// calls channel/postiz makes, answered the way Postiz answers them. It keeps
// workspaces by API key, each with accounts per network, and records every
// create call. It never contacts a network.
package postiztest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Created is one create-post call the fake received, refused or not.
type Created struct {
	Key, Type, IntegrationID, SettingsType, Content string
}

type account struct {
	id, key, network, name string
	disabled               bool
}

type post struct {
	id, integrationID, state, url, errText string
	publishDate                            time.Time
}

// Server is the fake. URL is the public API's base, as OUTREACH_POSTIZ_API
// would name it.
type Server struct {
	URL string

	mu       sync.Mutex
	keys     map[string]bool
	accounts []*account
	posts    []*post
	created  []Created
	refuse   int
	stall    bool
}

// New starts a fake with no workspaces and closes it when the test ends.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{keys: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/public/v1/integrations", s.integrations)
	mux.HandleFunc("GET /api/public/v1/posts", s.listPosts)
	mux.HandleFunc("POST /api/public/v1/posts", s.createPost)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s.URL = srv.URL + "/api/public/v1"
	return s
}

// AddWorkspace creates a workspace with no accounts, opened by key.
func (s *Server) AddWorkspace(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[key] = true
}

// AddAccount connects an account on network in key's workspace, creating the
// workspace if needed, and returns the account's id.
func (s *Server) AddAccount(key, network, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[key] = true
	id := fmt.Sprintf("acc-%d", len(s.accounts)+1)
	s.accounts = append(s.accounts, &account{id: id, key: key, network: network, name: name})
	return id
}

// Disable marks an account disabled, as Postiz shows one the owner turned off
// or that can no longer post.
func (s *Server) Disable(accountID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts {
		if a.id == accountID {
			a.disabled = true
		}
	}
}

// Refuse makes every create-post call answer status (400, 429, 500, …)
// without creating anything; 0 restores normal answers.
func (s *Server) Refuse(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = status
}

// Stall makes every create-post call hang until the caller gives up.
func (s *Server) Stall() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stall = true
}

// SetOutcome sets a post's state: "QUEUE", "PUBLISHED" (with url) or "ERROR"
// (with errText).
func (s *Server) SetOutcome(postID, state, url, errText string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.posts {
		if p.id == postID {
			p.state, p.url, p.errText = state, url, errText
		}
	}
}

// Created returns every create-post call so far, in order.
func (s *Server) Created() []Created {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Created(nil), s.created...)
}

// workspace checks the Authorization header the way Postiz does and returns
// its key, or answers 401 and returns "".
func (s *Server) workspace(w http.ResponseWriter, r *http.Request) string {
	key := r.Header.Get("Authorization")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"msg": "No API Key found"})
		return ""
	}
	if s.keys[key] {
		return key
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"msg": "Invalid API key"})
	return ""
}

func (s *Server) integrations(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.workspace(w, r)
	if key == "" {
		return
	}
	out := []map[string]any{}
	for _, a := range s.accounts {
		if a.key == key {
			out = append(out, map[string]any{
				"id": a.id, "name": a.name, "identifier": a.network,
				"picture": "", "disabled": a.disabled, "profile": a.name,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
