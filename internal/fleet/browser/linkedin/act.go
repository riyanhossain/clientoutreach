package linkedin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// LinkedIn's limits, from its help pages read on 2026-12-01: an invitation's
// note is up to 200 characters (answer a563153) and a comment up to 1,250
// (answer a544801). No help page gives one for messages.
const (
	commentLimit = 1250
	noteLimit    = 200
)

var errNoNotesLeft = errors.New("linkedin: the account has no notes on invitations left this month")

// Act comments on the post at a.Target, or connects with or messages the
// person whose handle is a.Target, with a.Text. It returns the post's urn
// for a comment, which a reply to the comment names as InReplyTo; the sent
// message's urn for a message, which a later inbox read gives it too; and
// nothing for a connection request.
//
// An error before the final click wraps browser.ErrNotSent, and a
// *browser.StopError when the page stops the account. After the final
// click an error wraps neither: the outcome is unknown.
func (n *Network) Act(ctx context.Context, p browser.Page, a fleetclient.Act) (string, error) {
	switch a.Action {
	case "comment":
		return n.comment(ctx, p, a.Target, a.Handle, a.Text)
	case "connect":
		return "", n.connect(ctx, p, a.Target, a.Text)
	case "message":
		return n.message(ctx, p, a.Target, a.Text)
	}
	return "", notSent(errors.New("linkedin: unknown action"))
}

// comment comments on the post at target, which must be by h, the person
// the fleet checked.
func (n *Network) comment(ctx context.Context, p browser.Page, target, h, text string) (string, error) {
	urn, ok := postOf(target)
	if !ok {
		return "", notSent(errors.New("linkedin: the target is not a post on LinkedIn"))
	}
	err := fits(text, commentLimit)
	if err == nil {
		err = p.Go(ctx, postURL(urn))
	}
	if err == nil {
		err = n.postBy(ctx, p, urn, h)
	}
	if err == nil {
		err = n.typeInto(ctx, p, commentBox, text)
	}
	if err != nil {
		return "", notSent(err)
	}
	if err := n.send(ctx, p, commentSubmit); err != nil {
		return "", err
	}
	return urn, nil
}

// postBy refuses the post urn unless its author is h in the form the fleet
// checks a handle: lower case, without "@" (architecture-fleet §16.5). The
// post's own author comes before that of any post it quotes.
func (n *Network) postBy(ctx context.Context, p browser.Page, urn, h string) error {
	authors, err := n.need(ctx, p, post+"["+postID+`="`+urn+`"] `+postAuthorLink)
	if err != nil {
		return err
	}
	got, ok := handleOf(authors[0].Attrs["href"])
	if !ok || got != strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), "@") {
		return errors.New("linkedin: the post is not by the person checked")
	}
	return nil
}

// connect sends an invitation with text as its note. A free account may add
// a note to only three invitations a month (answer a563153); with none
// left, LinkedIn offers Premium instead of the note box.
func (n *Network) connect(ctx context.Context, p browser.Page, h, text string) error {
	err := person(h, text, noteLimit)
	if err == nil {
		err = p.Go(ctx, profileURL(h))
	}
	if err == nil {
		err = n.click(ctx, p, connectButton)
	}
	if err == nil {
		err = n.click(ctx, p, addNoteButton)
	}
	if err == nil {
		err = n.typeInto(ctx, p, noteBox, text)
	}
	if isChanged(err) {
		if upsell, ferr := p.Find(ctx, noNotesLeft); ferr == nil && len(upsell) > 0 {
			err = errNoNotesLeft
		}
	}
	if err != nil {
		return notSent(err)
	}
	return n.send(ctx, p, sendInvitation)
}

func (n *Network) message(ctx context.Context, p browser.Page, h, text string) (string, error) {
	err := person(h, text, math.MaxInt)
	if err == nil {
		err = p.Go(ctx, profileURL(h))
	}
	if err == nil {
		err = n.click(ctx, p, messageButton)
	}
	var before []browser.Node
	if err == nil {
		before, err = n.conversationWith(ctx, p, h)
	}
	if err == nil {
		err = n.typeInto(ctx, p, messageBox, text)
	}
	if err != nil {
		return "", notSent(err)
	}
	if err := n.send(ctx, p, messageSend); err != nil {
		return "", err
	}
	return n.sentID(ctx, p, before)
}

// conversationWith checks that the page shows one conversation box, and that
// it is with h, since LinkedIn keeps other conversations open across visits.
// It returns the messages already there.
func (n *Network) conversationWith(ctx context.Context, p browser.Page, h string) ([]browser.Node, error) {
	boxes, err := n.need(ctx, p, messageBox)
	if err != nil {
		return nil, err
	}
	heads, err := p.Find(ctx, messageRecipient)
	if err != nil {
		return nil, err
	}
	if len(boxes) != 1 || len(heads) != 1 {
		return nil, changed()
	}
	if got, ok := handleOf(heads[0].Attrs["href"]); !ok || got != h {
		return nil, changed()
	}
	return p.Find(ctx, messageEvent)
}

// sentID waits for the account's new message, one not in before, and
// returns its urn. It runs after the final click, so its error keeps neither
// a stop nor the context's error: the outcome is unknown.
func (n *Network) sentID(ctx context.Context, p browser.Page, before []browser.Node) (string, error) {
	var id string
	err := n.poll(ctx, func() (bool, error) {
		events, err := p.Find(ctx, messageEvent)
		for _, e := range events {
			urn := e.Attrs[messageID]
			old := slices.ContainsFunc(before, func(b browser.Node) bool { return b.Attrs[messageID] == urn })
			if urn != "" && !old && !fromOther(e) {
				id = urn
			}
		}
		return id != "", err
	})
	if err != nil {
		return "", fmt.Errorf("linkedin: reading the sent message's id: %v", err)
	}
	return id, nil
}

func fromOther(e browser.Node) bool {
	return slices.Contains(strings.Fields(e.Attrs["class"]), messageFromOther)
}

// click waits for css, then clicks it; a step before the final click.
func (n *Network) click(ctx context.Context, p browser.Page, css string) error {
	if _, err := n.need(ctx, p, css); err != nil {
		return err
	}
	return p.Click(ctx, css)
}

// typeInto waits for css, then types text into it.
func (n *Network) typeInto(ctx context.Context, p browser.Page, css, text string) error {
	if _, err := n.need(ctx, p, css); err != nil {
		return err
	}
	return p.Type(ctx, css, text)
}

// send waits for the final button and clicks it once. An error before the
// click wraps browser.ErrNotSent; the click's own error is an unknown
// outcome.
func (n *Network) send(ctx context.Context, p browser.Page, css string) error {
	if _, err := n.need(ctx, p, css); err != nil {
		return notSent(err)
	}
	return p.Click(ctx, css)
}

// person refuses a target that isn't a person's handle, or text that doesn't
// fit within limit.
func person(h, text string, limit int) error {
	if !handlePattern.MatchString(h) {
		return errors.New("linkedin: the target is not a person's handle")
	}
	return fits(text, limit)
}

// fits refuses text that is empty, over limit, or holds a control
// character. The driver types each character as a key: a line break would
// be Enter, which can send a half-written draft, and a tab would move to
// another field. Length is counted in UTF-16 units, as a browser's maxlength
// counts, which is never fewer than characters.
func fits(text string, limit int) error {
	switch {
	case text == "":
		return errors.New("linkedin: the text is empty")
	case strings.ContainsFunc(text, unicode.IsControl):
		return errors.New("linkedin: the text holds a line break or another control character")
	case len(utf16.Encode([]rune(text))) > limit:
		return errors.New("linkedin: the text is over LinkedIn's limit")
	}
	return nil
}

func notSent(err error) error { return fmt.Errorf("%w: %w", browser.ErrNotSent, err) }
