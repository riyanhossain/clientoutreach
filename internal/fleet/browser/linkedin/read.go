package linkedin

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// maxPosts is the most posts one search returns (architecture-fleet §16.5).
const maxPosts = 20

// Read runs a search for r.Query, returning up to 20 posts by people, or
// reads the inbox for what came after r.Since: replies to the account's
// comments, accepted invitations, and messages, oldest first. A stop the
// page shows is its *browser.StopError.
func (n *Network) Read(ctx context.Context, p browser.Page, r fleetclient.Read) ([]fleetclient.ReadItem, error) {
	switch r.Kind {
	case "search":
		return n.search(ctx, p, r.Query)
	case "inbox":
		return n.inbox(ctx, p, r.Since)
	}
	return nil, errors.New("linkedin: unknown read")
}

func (n *Network) search(ctx context.Context, p browser.Page, phrase string) ([]fleetclient.ReadItem, error) {
	if err := p.Go(ctx, searchURL+"?"+url.Values{"keywords": {phrase}}.Encode()); err != nil {
		return nil, err
	}
	if _, err := n.need(ctx, p, searchList); err != nil {
		return nil, err
	}
	posts, err := p.Find(ctx, post)
	if err != nil {
		return nil, err
	}
	var items []fleetclient.ReadItem
	for _, node := range posts {
		if len(items) == maxPosts {
			break
		}
		item, ok, err := readPost(ctx, p, node)
		if err != nil {
			return nil, err
		}
		if ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// readPost reads one result. It is false for one that isn't a post written
// by a person, such as a company's.
func readPost(ctx context.Context, p browser.Page, node browser.Node) (fleetclient.ReadItem, bool, error) {
	it, err := itemOf(p, post, postID, node)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	if _, ok := postOf(postURL(it.id)); !ok {
		return fleetclient.ReadItem{}, false, nil
	}
	link, err := it.must(ctx, postAuthorLink)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	h, ok := handleOf(link.Attrs["href"])
	if !ok {
		return fleetclient.ReadItem{}, false, nil
	}
	name, err := it.must(ctx, postAuthor)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	at, err := it.at(ctx)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	text, _, err := it.part(ctx, postText)
	return fleetclient.ReadItem{
		Kind: "post", URL: postURL(it.id), AuthorName: name.Text, AuthorHandle: h,
		Text: text.Text, ExternalID: it.id, At: at,
	}, true, err
}

func (n *Network) inbox(ctx context.Context, p browser.Page, since time.Time) ([]fleetclient.ReadItem, error) {
	items, err := n.notifications(ctx, p, since)
	if err != nil {
		return nil, err
	}
	threads, err := n.conversations(ctx, p, since)
	if err != nil {
		return nil, err
	}
	for _, addr := range threads {
		got, err := n.thread(ctx, p, addr, since)
		if err != nil {
			return nil, err
		}
		items = append(items, got...)
	}
	slices.SortStableFunc(items, func(a, b fleetclient.ReadItem) int { return a.At.Compare(b.At) })
	return items, nil
}

// notifications reads the replies to the account's comments and the
// accepted invitations that came after since.
func (n *Network) notifications(ctx context.Context, p browser.Page, since time.Time) ([]fleetclient.ReadItem, error) {
	if err := p.Go(ctx, notificationsURL); err != nil {
		return nil, err
	}
	if _, err := n.need(ctx, p, notificationList); err != nil {
		return nil, err
	}
	var items []fleetclient.ReadItem
	for _, k := range []struct{ kind, list string }{{"comment_reply", replyCard}, {"connection_accepted", acceptedCard}} {
		cards, err := p.Find(ctx, k.list)
		if err != nil {
			return nil, err
		}
		for _, c := range cards {
			item, ok, err := readCard(ctx, p, k.kind, k.list, c, since)
			if err != nil {
				return nil, err
			}
			if ok {
				items = append(items, item)
			}
		}
	}
	return items, nil
}

// readCard reads one card. It is false for one from before since, or not
// from a person.
func readCard(ctx context.Context, p browser.Page, kind, list string, c browser.Node, since time.Time) (fleetclient.ReadItem, bool, error) {
	it, err := itemOf(p, list, cardID, c)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	at, err := it.at(ctx)
	if err != nil || !at.After(since) {
		return fleetclient.ReadItem{}, false, err
	}
	actor, err := it.must(ctx, cardActor)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	h, ok := handleOf(actor.Attrs["href"])
	if !ok {
		return fleetclient.ReadItem{}, false, nil
	}
	item := fleetclient.ReadItem{Kind: kind, URL: profileURL(h), AuthorName: actor.Text, AuthorHandle: h, ExternalID: it.id, At: at}
	if kind != "comment_reply" {
		return item, true, nil
	}
	link, err := it.must(ctx, cardPost)
	if err != nil {
		return fleetclient.ReadItem{}, false, err
	}
	urn, ok := postOf(abs(link.Attrs["href"]))
	if !ok {
		return fleetclient.ReadItem{}, false, changed()
	}
	text, _, err := it.part(ctx, cardText)
	item.URL, item.InReplyTo, item.Text = postURL(urn), urn, text.Text
	return item, true, err
}

// conversations returns the addresses of the conversations with a message
// after since.
func (n *Network) conversations(ctx context.Context, p browser.Page, since time.Time) ([]string, error) {
	if err := p.Go(ctx, messagingURL); err != nil {
		return nil, err
	}
	if _, err := n.need(ctx, p, conversationList); err != nil {
		return nil, err
	}
	links, err := p.Find(ctx, conversationLink)
	if err != nil {
		return nil, err
	}
	times, err := p.Find(ctx, conversationTime)
	if err != nil {
		return nil, err
	}
	if len(links) != len(times) {
		return nil, changed()
	}
	var addrs []string
	for i, l := range links {
		at, err := timeOf(times[i])
		if err != nil {
			return nil, err
		}
		if !at.After(since) {
			continue
		}
		addr := abs(l.Attrs["href"])
		if !strings.HasPrefix(addr, "https://"+host+threadPath) {
			return nil, changed()
		}
		addrs = append(addrs, addr)
	}
	return addrs, nil
}

// thread reads the messages after since in the conversation at addr, each
// with the other person's name and handle; FromSelf marks the account's own.
func (n *Network) thread(ctx context.Context, p browser.Page, addr string, since time.Time) ([]fleetclient.ReadItem, error) {
	if err := p.Go(ctx, addr); err != nil {
		return nil, err
	}
	people, err := n.need(ctx, p, threadPerson)
	if err != nil {
		return nil, err
	}
	h, ok := handleOf(people[0].Attrs["href"])
	if !ok {
		return nil, nil // a company's conversation, not a person's
	}
	names, err := n.need(ctx, p, threadName)
	if err != nil {
		return nil, err
	}
	events, err := n.need(ctx, p, messageEvent)
	if err != nil {
		return nil, err
	}
	var items []fleetclient.ReadItem
	for _, e := range events {
		it, err := itemOf(p, messageEvent, messageID, e)
		if err != nil {
			return nil, err
		}
		at, err := it.at(ctx)
		if err != nil {
			return nil, err
		}
		if !at.After(since) {
			continue
		}
		body, _, err := it.part(ctx, messageBody)
		if err != nil {
			return nil, err
		}
		items = append(items, fleetclient.ReadItem{
			Kind: "message", URL: addr, AuthorName: names[0].Text, AuthorHandle: h,
			Text: body.Text, ExternalID: it.id, At: at, FromSelf: !fromOther(e),
		})
	}
	return items, nil
}
