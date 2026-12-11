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
	// CO-156: Overview, Needs you and Agents.
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("GET /api/needs", s.listNeeds)
	mux.HandleFunc("GET /api/agents", s.listAgents)
	mux.HandleFunc("POST /api/agents", s.createAgent)
	mux.HandleFunc("PATCH /api/agents/{id}", s.renameAgent)
	mux.HandleFunc("DELETE /api/agents/{id}", s.deleteAgent)
	mux.Handle("POST /api/agents/{id}/pause", s.agent(s.pauseAgent))
	mux.Handle("POST /api/agents/{id}/resume", s.agent(s.resumeAgent))
	mux.HandleFunc("POST /api/pause-all", s.pauseAll)
	mux.HandleFunc("POST /api/resume-all", s.resumeAll)
	mux.Handle("GET /api/agents/{id}/overview", s.agent(s.agentOverview))
	// CO-158 Inbox, Leads and a lead
	mux.Handle("GET /api/agents/{id}/inbox", s.agent(s.inbox))
	mux.Handle("GET /api/agents/{id}/leads", s.agent(s.listLeads))
	mux.Handle("POST /api/agents/{id}/leads", s.agent(s.addLead))
	mux.Handle("POST /api/agents/{id}/leads/import", s.agent(s.importLeads))
	mux.Handle("GET /api/agents/{id}/leads/{lid}", s.agent(s.lead))
	mux.Handle("POST /api/agents/{id}/leads/{lid}/stage", s.agent(s.setStage))
	mux.HandleFunc("GET /api/agents/{id}/campaigns", s.agent(s.getCampaigns))
	mux.HandleFunc("POST /api/agents/{id}/campaigns", s.agent(s.createCampaign))
	mux.HandleFunc("GET /api/agents/{id}/campaigns/{cid}", s.agent(s.getCampaign))
	mux.HandleFunc("PATCH /api/agents/{id}/campaigns/{cid}", s.agent(s.patchCampaign))
	mux.Handle("GET /api/agents/{id}/posts", s.agent(s.postsWeek))
	mux.Handle("POST /api/agents/{id}/posts/week/{week}/approve", s.agent(s.approvePostWeek))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/edit", s.agent(s.editPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/reject", s.agent(s.rejectPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/cancel", s.agent(s.cancelPost))
}
