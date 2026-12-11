package api

import (
	"context"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// needLead is one lead to check, linked to its page.
type needLead struct {
	Name string `json:"name"`
	Href string `json:"href"`
}

// leadsToCheck is the agent's leads that verification was unsure about and
// that still wait at found for the owner's decision (architecture-r9 §6.4),
// as one need with a link to each lead, oldest verdict first.
func leadsToCheck(ctx context.Context, a agentNow) ([]needJSON, error) {
	if !a.up {
		return nil, nil
	}
	rows, err := a.svc.DB.QueryContext(ctx, `SELECT l.id, l.name FROM leads l
		JOIN verifications v ON v.id = (SELECT id FROM verifications WHERE lead_id = l.id
			ORDER BY checked_at DESC, id DESC LIMIT 1)
		WHERE l.stage = ? AND v.verdict = 'unsure' ORDER BY v.checked_at, l.id`, leads.StageFound)
	if err != nil {
		return nil, fmt.Errorf("listing the leads to check: %w", err)
	}
	defer rows.Close()
	var list []needLead
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("listing the leads to check: %w", err)
		}
		list = append(list, needLead{Name: name, Href: fmt.Sprintf("/agents/%s/leads/%d", a.agent.ID, id)})
	}
	if err := rows.Err(); err != nil || len(list) == 0 {
		return nil, err
	}
	return []needJSON{{What: countOf(len(list), "lead to check", "leads to check"), Count: len(list),
		AgentID: a.agent.ID, Where: a.agent.Name, Note: "Not sure they are real; nothing is drafted until you decide",
		Action: "Check", Href: list[0].Href, Leads: list, rank: 4}}, nil
}
