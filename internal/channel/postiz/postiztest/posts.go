package postiztest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// createRequest is the part of Postiz's create-post body the fake checks.
type createRequest struct {
	Type  string    `json:"type"`
	Date  time.Time `json:"date"`
	Posts []struct {
		Integration struct {
			ID string `json:"id"`
		} `json:"integration"`
		Value []struct {
			Content string `json:"content"`
		} `json:"value"`
		Settings struct {
			Type string `json:"__type"`
		} `json:"settings"`
	} `json:"posts"`
}

// createPost answers like Postiz's POST /posts, except that a post's publish
// date is the request's date rather than the fake's own clock, so tests that
// pin the caller's clock can find it again.
func (s *Server) createPost(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	key := s.workspace(w, r)
	if key == "" {
		s.mu.Unlock()
		return
	}
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Posts) != 1 ||
		len(req.Posts[0].Value) != 1 {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"msg": "malformed post"})
		return
	}
	p := req.Posts[0]
	s.created = append(s.created, Created{
		Key: key, Type: req.Type, IntegrationID: p.Integration.ID,
		SettingsType: p.Settings.Type, Content: p.Value[0].Content,
	})
	refuse, stall := s.refuse, s.stall
	acc := s.find(key, p.Integration.ID)
	if stall {
		s.mu.Unlock()
		<-r.Context().Done()
		return
	}
	defer s.mu.Unlock()
	switch {
	case refuse != 0:
		writeJSON(w, refuse, map[string]string{"msg": http.StatusText(refuse)})
	case acc == nil || acc.network != p.Settings.Type || p.Value[0].Content == "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"msg": "invalid post"})
	default:
		id := fmt.Sprintf("post-%d", len(s.posts)+1)
		s.posts = append(s.posts, &post{id: id, integrationID: acc.id, state: "QUEUE", publishDate: req.Date})
		writeJSON(w, http.StatusCreated, []map[string]string{{"postId": id, "integration": acc.id}})
	}
}

func (s *Server) find(key, accountID string) *account {
	for _, a := range s.accounts {
		if a.key == key && a.id == accountID {
			return a
		}
	}
	return nil
}

// listPosts answers like Postiz's GET /posts: both dates are required and
// only the workspace's posts published between them are listed.
func (s *Server) listPosts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.workspace(w, r)
	if key == "" {
		return
	}
	start, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("startDate"))
	end, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("endDate"))
	if err1 != nil || err2 != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"msg": "startDate and endDate are required"})
		return
	}
	out := []map[string]any{}
	for _, p := range s.posts {
		acc := s.find(key, p.integrationID)
		if acc == nil || p.publishDate.Before(start) || p.publishDate.After(end) {
			continue
		}
		var errText any
		if p.errText != "" {
			errText = p.errText
		}
		out = append(out, map[string]any{
			"id": p.id, "content": "", "publishDate": p.publishDate, "releaseURL": p.url,
			"state": p.state, "error": errText,
			"integration": map[string]string{"id": acc.id, "providerIdentifier": acc.network, "name": acc.name},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"posts": out})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
