// routes.go is the JSON API's one route table, shared and append-only: each
// slice (CO-156 to CO-168) appends its own lines and never reorders or removes
// another's. Agent routes are /api/agents/{id}/... wrapped in s.agent.

package api

import "net/http"

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agents/{id}/campaigns", s.agent(s.getCampaigns))
	mux.HandleFunc("POST /api/agents/{id}/campaigns", s.agent(s.createCampaign))
	mux.HandleFunc("GET /api/agents/{id}/campaigns/{cid}", s.agent(s.getCampaign))
	mux.HandleFunc("PATCH /api/agents/{id}/campaigns/{cid}", s.agent(s.patchCampaign))
}
