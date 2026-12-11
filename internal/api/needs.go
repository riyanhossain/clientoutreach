package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// needJSON is one thing waiting on the owner across agents. Like the fleet
// screens before R8 it carries counts only; the items themselves are one
// click away, at Href, in the agent's own screens or the browser's. Leads to
// check also link each lead.
type needJSON struct {
	What    string     `json:"what"`
	Count   int        `json:"count"`
	AgentID string     `json:"agent_id,omitempty"` // empty for a browser several agents share
	Where   string     `json:"where"`
	Note    string     `json:"note"`
	Action  string     `json:"action"`
	Href    string     `json:"href"`
	Stopped bool       `json:"stopped,omitempty"`
	Leads   []needLead `json:"leads,omitempty"`
	rank    int        // lower is more urgent
}

// listNeeds answers every waiting item across agents, most urgent first.
func (s *server) listNeeds(w http.ResponseWriter, r *http.Request) {
	agents, err := s.agentsNow(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	needs, err := s.needsOf(r.Context(), agents)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Needs []needJSON `json:"needs"`
	}{needs})
}

// needsOf lists every waiting item, most urgent first: a stopped browser
// account or agent, replies, sends to check and paused mailboxes, spot
// checks, sequences and leads to check, posts, strategies, alerts, then
// suggestions. Items of equal urgency keep the agents' order.
func (s *server) needsOf(ctx context.Context, agents []agentNow) ([]needJSON, error) {
	items, err := s.browserNeeds(ctx, agents)
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		check, err := leadsToCheck(ctx, a)
		if err != nil {
			return nil, err
		}
		items = append(append(items, agentNeeds(a)...), check...)
	}
	slices.SortStableFunc(items, func(a, b needJSON) int { return cmp.Compare(a.rank, b.rank) })
	return items, nil
}

// browserNeeds is one item per stopped account in an environment an agent
// uses. Every agent using it waits, so the item names them all.
func (s *server) browserNeeds(ctx context.Context, agents []agentNow) ([]needJSON, error) {
	envs, err := s.Registry.Environments(ctx)
	if err != nil {
		return nil, err
	}
	items := []needJSON{} // never nil, so the answer is "needs": [] and not null
	for _, e := range envs {
		var users []string
		for _, a := range agents {
			if a.agent.EnvSlot == e.Slot {
				users = append(users, a.agent.Name)
			}
		}
		if len(users) == 0 {
			continue
		}
		accounts, err := s.Registry.Accounts(ctx, e.Slot)
		if err != nil {
			return nil, err
		}
		for _, acc := range accounts {
			if acc.State != "stopped" {
				continue
			}
			items = append(items, needJSON{What: networkLabel(acc.Network) + " " + stopReason(acc),
				Count: 1, Where: e.Name + " · " + strings.Join(users, ", "),
				Note:   `Sign in through the browser view, then press "I've signed in".`,
				Action: "Sign in", Href: fmt.Sprintf("/browsers/%d", e.Slot), Stopped: true})
		}
	}
	return items, nil
}

// agentNeeds is what one agent waits on, from its summary's counts.
func agentNeeds(a agentNow) []needJSON {
	id, name := a.agent.ID, a.agent.Name
	href := func(to string) string { return "/agents/" + id + "/" + to }
	if !a.up {
		return []needJSON{{What: name + " is not running", Count: 1, AgentID: id, Where: name,
			Note: "It did not start. The service's log says why.", Action: "Open", Href: "/agents", Stopped: true}}
	}
	n, sum := a.sum.NeedsYou, a.sum
	sequences := n.Approvals - n.Replies - n.SpotChecks
	sequenceNote := "Waiting for your decision"
	if n.Urgent > 0 {
		sequenceNote = fmt.Sprintf("%d urgent in the queue", n.Urgent)
	}
	strategyNote := "Nothing runs until you approve one"
	if sum.Strategy.Approved {
		strategyNote = "Waiting for your decision"
	}
	all := []struct {
		count                    int
		one, many, note, act, to string
		rank                     int
	}{
		{n.Replies, "reply to answer", "replies to answer", "Waiting in its approvals", "Answer", "approvals", 1},
		{n.UnresolvedSends, "send to check", "sends to check", "It may or may not have gone out", "Check", "channels", 2},
		{sum.Senders.Paused, "mailbox paused", "mailboxes paused", "Each sends nothing until you resume it", "Open", "connections", 2},
		{n.SpotChecks, "spot check", "spot checks", "Sent without waiting; 1 in 10 shown to you", "Check", "approvals", 3},
		{sequences, "sequence to approve", "sequences to approve", sequenceNote, "Review", "approvals", 4},
		{n.Posts, "post to approve", "posts to approve", "Posts always wait for you", "Review", "posts", 5},
		{sum.Strategy.Waiting, "strategy to approve", "strategies to approve", strategyNote, "Read", "strategy", 6},
		{n.Alerts, "alert unread", "alerts unread", "Hot leads, stopped channels and budget warnings", "Open", "inbox", 7},
		{n.Suggestions, "suggestion", "suggestions", "From the weekly review", "Review", "suggestions", 8},
	}
	items := []needJSON{}
	for _, it := range all {
		if it.count > 0 {
			items = append(items, needJSON{What: countOf(it.count, it.one, it.many), Count: it.count, AgentID: id,
				Where: name, Note: it.note, Action: it.act, Href: href(it.to), rank: it.rank})
		}
	}
	return items
}

// stopReason is why a browser account stopped, in a few words.
func stopReason(acc fleet.Account) string {
	switch acc.StopReason {
	case "login":
		return "asked to sign in again"
	case "verification":
		return "asked for a verification step"
	case "warning":
		return "showed an unusual-activity warning"
	case "page_changed":
		return "changed its page layout"
	}
	return "stopped"
}

// countOf is n with the singular or plural noun.
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
