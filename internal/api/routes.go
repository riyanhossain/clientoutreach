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
	mux.Handle("GET /api/agents/{id}/leads.csv", s.agent(s.leadsCSV))
	mux.Handle("POST /api/agents/{id}/leads", s.agent(s.addLead))
	mux.Handle("POST /api/agents/{id}/leads/import", s.agent(s.importLeads))
	mux.Handle("GET /api/agents/{id}/leads/{lid}", s.agent(s.lead))
	mux.Handle("POST /api/agents/{id}/leads/{lid}/stage", s.agent(s.setStage))
	mux.Handle("POST /api/agents/{id}/leads/{lid}/notes", s.agent(s.addNote))
	mux.HandleFunc("GET /api/agents/{id}/campaigns", s.agent(s.getCampaigns))
	mux.HandleFunc("POST /api/agents/{id}/campaigns", s.agent(s.createCampaign))
	mux.HandleFunc("GET /api/agents/{id}/campaigns/{cid}", s.agent(s.getCampaign))
	mux.HandleFunc("PATCH /api/agents/{id}/campaigns/{cid}", s.agent(s.patchCampaign))
	mux.HandleFunc("POST /api/agents/{id}/places/find", s.agent(s.findPlace))
	mux.Handle("GET /api/agents/{id}/posts", s.agent(s.postsWeek))
	mux.Handle("POST /api/agents/{id}/posts/week/{week}/approve", s.agent(s.approvePostWeek))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/edit", s.agent(s.editPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/reject", s.agent(s.rejectPost))
	mux.Handle("POST /api/agents/{id}/posts/{pid}/cancel", s.agent(s.cancelPost))
	// CO-159 Channels and connections
	mux.Handle("GET /api/agents/{id}/channels", s.agent(getChannels))
	mux.Handle("POST /api/agents/{id}/channels/email/test", s.agent(testEmail))
	mux.Handle("POST /api/agents/{id}/channels/{name}/resume", s.agent(resumeChannel))
	mux.Handle("POST /api/agents/{id}/channels/unresolved/{uid}/sent", s.agent(resolveSent))
	mux.Handle("POST /api/agents/{id}/channels/unresolved/{uid}/not-sent", s.agent(resolveNotSent))
	mux.Handle("GET /api/agents/{id}/connections", s.agent(getConnections))
	mux.Handle("POST /api/agents/{id}/connections/model", s.agent(saveModel))
	mux.Handle("POST /api/agents/{id}/connections/model/test", s.agent(testModel))
	mux.Handle("POST /api/agents/{id}/connections/mailboxes", s.agent(saveMailbox))
	mux.Handle("POST /api/agents/{id}/connections/mailboxes/{mid}/test", s.agent(testMailbox))
	mux.Handle("POST /api/agents/{id}/connections/mailboxes/{mid}/remove", s.agent(removeMailbox))
	mux.Handle("POST /api/agents/{id}/connections/mailboxes/{mid}/resume", s.agent(resumeMailbox))
	mux.Handle("POST /api/agents/{id}/connections/server", s.agent(saveMailServer))
	mux.Handle("POST /api/agents/{id}/connections/domains/{domain}/check", s.agent(checkDomain))
	mux.Handle("POST /api/agents/{id}/connections/domains/{domain}/test", s.agent(sendDomainTest))
	mux.Handle("POST /api/agents/{id}/connections/domains/{domain}/arrived", s.agent(confirmDomainTest))
	mux.Handle("POST /api/agents/{id}/connections/publishing", s.agent(savePublishing))
	mux.Handle("POST /api/agents/{id}/connections/publishing/test", s.agent(testPublishing))
	// CO-163 Brief and Strategy
	mux.HandleFunc("GET /api/agents/{id}/brief", s.agent(s.getBrief))
	mux.HandleFunc("PUT /api/agents/{id}/brief", s.agent(s.putBrief))
	mux.HandleFunc("GET /api/agents/{id}/strategy", s.agent(s.getStrategy))
	mux.HandleFunc("GET /api/agents/{id}/strategy/{sid}", s.agent(s.getStrategyVersion))
	mux.HandleFunc("POST /api/agents/{id}/strategy/propose", s.agent(s.proposeStrategy))
	mux.HandleFunc("POST /api/agents/{id}/strategy/dictate", s.agent(s.dictateStrategy))
	mux.HandleFunc("POST /api/agents/{id}/strategy/{sid}/edit", s.agent(s.editStrategy))
	mux.HandleFunc("POST /api/agents/{id}/strategy/{sid}/approve", s.agent(s.approveStrategy))
	mux.HandleFunc("POST /api/agents/{id}/strategy/{sid}/discard", s.agent(s.discardStrategy))
	// CO-166: Browsers, one browser and its remote view.
	mux.HandleFunc("GET /api/environments", s.listEnvironments)
	mux.HandleFunc("POST /api/environments", s.createEnvironment)
	mux.HandleFunc("GET /api/environments/{slot}", s.getEnvironment)
	mux.HandleFunc("POST /api/environments/{slot}/archive", s.archiveEnvironment)
	mux.HandleFunc("POST /api/environments/{slot}/accounts", s.addAccount)
	mux.HandleFunc("POST /api/environments/{slot}/accounts/{network}/check", s.checkSignIn)
	mux.HandleFunc("POST /api/environments/{slot}/accounts/{network}/live", s.goLive)
	mux.HandleFunc("GET /api/environments/{slot}/view/websockify", s.passView)
	mux.Handle("PUT /api/agents/{id}/environment", s.agent(s.useEnvironment))
	// CO-165 Experiments, Quality and Suggestions
	mux.HandleFunc("GET /api/agents/{id}/experiments", s.agent(s.getExperiments))
	mux.HandleFunc("GET /api/agents/{id}/quality", s.agent(s.getQuality))
	mux.HandleFunc("GET /api/agents/{id}/suggestions", s.agent(s.getSuggestions))
	mux.HandleFunc("POST /api/agents/{id}/suggestions/{sid}/apply", s.agent(s.applySuggestion))
	mux.HandleFunc("POST /api/agents/{id}/suggestions/{sid}/dismiss", s.agent(s.dismissSuggestion))
	// CO-167 Publishing and Resources.
	mux.HandleFunc("GET /api/publishing", s.getPublishing)
	mux.HandleFunc("POST /api/publishing/on", s.publishingOn)
	mux.HandleFunc("POST /api/publishing/off", s.publishingOff)
	mux.HandleFunc("POST /api/publishing/networks/{network}", s.setPublishingNetwork)
	mux.HandleFunc("GET /api/resources", s.resources)

	// CO-164 Costs, System and Settings
	mux.Handle("GET /api/agents/{id}/costs", s.agent(s.costs))
	mux.Handle("GET /api/agents/{id}/system", s.agent(s.system))
	mux.Handle("GET /api/agents/{id}/settings", s.agent(s.getSettings))
	mux.Handle("PATCH /api/agents/{id}/settings", s.agent(s.patchSettings))
	mux.Handle("GET /api/agents/{id}/settings/profile", s.agent(s.getProfile))
	mux.Handle("PATCH /api/agents/{id}/settings/profile", s.agent(s.patchProfile))
	mux.Handle("GET /api/agents/{id}/settings/countries", s.agent(s.getCountries))
	mux.Handle("PATCH /api/agents/{id}/settings/countries/{code}", s.agent(s.patchCountry))
	// CO-160 the publisher hand-off
	mux.HandleFunc("GET /api/publishing/open", s.openPublishing)
	// CO-168 First run and a new agent
	mux.HandleFunc("GET /api/starts", s.listStarts)
	mux.HandleFunc("GET /api/welcome/{step}", s.getWelcome)
	mux.HandleFunc("POST /api/welcome/{step}", s.postWelcome)
	// CO-180 Stop contact and the owner's own answer on a lead
	mux.Handle("POST /api/agents/{id}/leads/{lid}/stop", s.agent(s.stopContact))
	mux.Handle("POST /api/agents/{id}/leads/{lid}/reply", s.agent(s.writeReply))
	// CO-187 the do-not-contact list as a file
	mux.HandleFunc("GET /api/suppressions.csv", s.suppressionsCSV)
	// CO-192 alerts reach the owner by email
	mux.Handle("GET /api/agents/{id}/system/alerts", s.agent(s.systemAlerts))
	mux.Handle("PUT /api/agents/{id}/system/alerts", s.agent(s.saveSystemAlerts))
	mux.Handle("POST /api/agents/{id}/system/alerts/test", s.agent(s.testSystemAlert))
	// CO-198 the owner decides a lead verification was unsure about
	mux.Handle("POST /api/agents/{id}/leads/{lid}/verdict", s.agent(s.decideLead))
	// CO-204 the owner adds to the do-not-contact list
	mux.HandleFunc("POST /api/suppressions", s.importSuppressions)
	// CO-212 the owner reads alerts
	mux.Handle("GET /api/agents/{id}/alerts", s.agent(s.listAlerts))
	mux.Handle("POST /api/agents/{id}/alerts/{aid}/read", s.agent(s.readAlert))
}
