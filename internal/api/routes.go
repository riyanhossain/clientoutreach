// routes.go is the JSON API's one route table, shared and append-only: each
// slice (CO-156 to CO-168) appends its own lines and never reorders or removes
// another's. Agent routes are /api/agents/{id}/... wrapped in s.agent.

package api

import "net/http"

func (s *server) routes(mux *http.ServeMux) {
}
