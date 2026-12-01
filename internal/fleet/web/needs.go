package web

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"time"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

// needItem is one thing waiting on the owner. The fleet shows counts only;
// the items themselves are one click away, in the bot's own dashboard or
// environment screen.
type needItem struct {
	What, Bot, Note, Action, Href string
	rank                          int // lower is more urgent
}

type needsView struct {
	Finding finding
	Items   []needItem
}

// needsOf lists every waiting item across bots and used environments, most
// urgent first: a stopped account or bot, strategies and replies, sends to
// check, paused mailboxes, sequences and posts to approve, spot checks,
// alerts, then suggestions.
func needsOf(rows []botRow, envs []fleetapp.EnvironmentState, now time.Time) []needItem {
	var items []needItem
	for _, e := range envs {
		if len(e.Bots) == 0 {
			continue
		}
		who := e.Name + " · " + botNamesOf(e.Bots, rows)
		href := fmt.Sprintf("/environments/%d", e.Slot)
		for _, acc := range e.Accounts {
			if acc.State != "stopped" {
				continue
			}
			note := `Sign in through the browser view, then press "I've signed in"`
			if !acc.StoppedAt.IsZero() {
				note = fmt.Sprintf("Stopped at %s; sign in through the browser view, then press \"I've signed in\"",
					clockTime(acc.StoppedAt, now))
			}
			items = append(items, needItem{
				What:   fmt.Sprintf("%s stopped: %s", networkLabel(acc.Network), stopReasonShort(acc.StopReason)),
				Bot:    who,
				Note:   note,
				Action: "Sign in",
				Href:   href,
				rank:   0,
			})
		}
	}
	for _, r := range rows {
		items = append(items, botNeeds(r)...)
	}
	slices.SortStableFunc(items, func(a, b needItem) int { return cmp.Compare(a.rank, b.rank) })
	return items
}

func botNeeds(r botRow) []needItem {
	if r.Problem != "" {
		return []needItem{{What: r.Name + " " + r.Problem, Note: "Open it to see why and start it again.",
			Action: "Open", Href: r.Href, rank: 0}}
	}
	if !r.Figures {
		return nil
	}
	var items []needItem
	if w := r.Sum.Strategy.Waiting; w > 0 {
		note := plural(w, "proposal is", "proposals are") + " waiting; nothing runs until you approve one"
		if w == 1 {
			note = "1 proposal is waiting; nothing runs until you approve it"
		}
		if r.Sum.Strategy.Approved {
			note = plural(w, "proposal is", "proposals are") + " waiting for your decision"
		}
		items = append(items, needItem{What: "Strategy to approve", Bot: r.Name,
			Note: note, Action: "Review", Href: r.Strategy, rank: 1})
	}
	n := r.Sum.NeedsYou
	if n.Replies > 0 {
		items = append(items, needItem{What: plural(n.Replies, "reply", "replies") + " to answer", Bot: r.Name,
			Note: "Waiting in its inbox", Action: "Open", Href: r.Dashboard + "inbox", rank: 1})
	}
	if n.UnresolvedSends > 0 {
		items = append(items, needItem{What: plural(n.UnresolvedSends, "send", "sends") + " to check", Bot: r.Name,
			Note: "It may or may not have gone out", Action: "Check", Href: r.Dashboard + "channels", rank: 2})
	}
	if p := r.Sum.Senders.Paused; p > 0 {
		items = append(items, needItem{What: plural(p, "mailbox", "mailboxes") + " paused", Bot: r.Name,
			Note: "Each sends nothing until you resume it", Action: "Open", Href: r.Dashboard + "settings/connections",
			rank: 2})
	}
	if n.Approvals > 0 {
		note := "Waiting for your decision"
		if n.Urgent > 0 {
			note = fmt.Sprintf("%d of them urgent", n.Urgent)
		}
		items = append(items, needItem{What: plural(n.Approvals, "sequence", "sequences") + " to approve", Bot: r.Name,
			Note: note, Action: "Review", Href: r.Dashboard + "approvals", rank: 3})
	}
	if n.Posts > 0 {
		items = append(items, needItem{What: plural(n.Posts, "post", "posts") + " to approve", Bot: r.Name,
			Note: "Posts always wait for you", Action: "Review", Href: r.Dashboard + "posts", rank: 3})
	}
	if n.SpotChecks > 0 {
		items = append(items, needItem{What: plural(n.SpotChecks, "spot check", "spot checks"), Bot: r.Name,
			Note: "Sent without waiting; 1 in 10 shown to you", Action: "Check", Href: r.Dashboard + "approvals",
			rank: 3})
	}
	if n.Alerts > 0 {
		items = append(items, needItem{What: plural(n.Alerts, "alert", "alerts") + " unread", Bot: r.Name,
			Note: "On its dashboard", Action: "Open", Href: r.Dashboard, rank: 4})
	}
	if n.Suggestions > 0 {
		items = append(items, needItem{What: plural(n.Suggestions, "suggestion", "suggestions"), Bot: r.Name,
			Note: "From the weekly review", Action: "Review", Href: r.Dashboard + "suggestions", rank: 5})
	}
	return items
}

func (s *server) needsYouPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := needsView{Items: needsOf(p.rows, p.envs, p.now), Finding: finding{Bold: "Nothing is waiting on you."}}
	if len(v.Items) > 0 {
		v.Finding = finding{Bold: plural(len(v.Items), "item", "items") + ", most urgent first.",
			Rest: "Each opens in its bot's own dashboard or environment."}
	}
	s.render(w, r, p, "needs", "needs", v)
}
