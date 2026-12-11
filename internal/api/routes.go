// routes.go is the JSON API's one route table, shared and append-only: each
// slice (CO-156 to CO-168) appends its own lines and never reorders or removes
// another's. Agent routes are /api/agents/{id}/... wrapped in s.agent.

package api

import "net/http"

func (s *server) routes(mux *http.ServeMux) {
	// CO-157 Approvals
	mux.HandleFunc("GET /api/agents/{id}/approvals", s.agent(s.getApprovals))
	mux.HandleFunc("GET /api/agents/{id}/approvals/{aid}", s.agent(s.getApproval))
	mux.HandleFunc("POST /api/agents/{id}/approvals/{aid}/approve", s.agent(s.approveItem))
	mux.HandleFunc("POST /api/agents/{id}/approvals/{aid}/reject", s.agent(s.rejectItem))
	mux.HandleFunc("POST /api/agents/{id}/approvals/{aid}/snooze", s.agent(s.snoozeItem))
	mux.HandleFunc("POST /api/agents/{id}/messages/{mid}", s.agent(s.editMessage))
}
