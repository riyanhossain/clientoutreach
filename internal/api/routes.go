// routes.go is the JSON API's one route table, shared and append-only: each
// slice (CO-156 to CO-168) appends its own lines and never reorders or removes
// another's. Agent routes are /api/agents/{id}/... wrapped in s.agent.

package api

import "net/http"

func (s *server) routes(mux *http.ServeMux) {
	mux.Handle("GET /api/agents/{id}/posts", s.agent(s.postsWeek))
	mux.Handle("POST /api/agents/{id}/posts/week/{week}/approve", s.agent(s.approvePostWeek))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/edit", s.agent(s.editPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/reject", s.agent(s.rejectPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/cancel", s.agent(s.cancelPost))
}
