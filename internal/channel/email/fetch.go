package email

import (
	"context"
	"crypto/tls"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/riyanhossain/clientoutreach/internal/channel"
)

// Fetch returns the mail of version 1's mailbox received at or after since:
// from the inbox, messages addressed to the alias; from sent mail, when
// IsBotThread is set, the owner's own messages in threads the bot started,
// without their text. Mailboxes are opened read-only, so nothing is marked,
// moved or deleted.
func (c *Channel) Fetch(ctx context.Context, since time.Time) ([]channel.Inbound, error) {
	cur, err := c.current(ctx)
	if err != nil {
		return nil, fmt.Errorf("email fetch: %w", err)
	}
	return cur.fetch(ctx, since)
}

// FetchMailbox is Fetch for mailbox id of the pool: it signs in with that
// mailbox's login only, keeps only mail addressed to its address, and marks
// every message with id.
func (c *Channel) FetchMailbox(ctx context.Context, id int64, since time.Time) ([]channel.Inbound, error) {
	cur, err := c.mailbox(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("email fetch: %w", err)
	}
	got, err := cur.fetch(ctx, since)
	if err != nil {
		return nil, err
	}
	for i := range got {
		got[i].MailboxID = id
	}
	return got, nil
}

// fetch reads c's mailbox as Fetch describes.
func (c *Channel) fetch(ctx context.Context, since time.Time) ([]channel.Inbound, error) {
	if !c.configured() {
		return nil, fmt.Errorf("email fetch: %w", errNotConfigured)
	}
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	cl, err := c.dialIMAP(ctx)
	if err != nil {
		return nil, err
	}
	got, err := c.fetchInbox(cl, since)
	if err != nil {
		return nil, err
	}
	if c.cfg.IsBotThread == nil {
		return got, nil
	}
	owner, err := c.fetchOwnerReplies(ctx, cl, since)
	if err != nil {
		return nil, err
	}
	return append(got, owner...), nil
}

// dialIMAP connects with implicit TLS and logs in. The connection is closed
// when ctx ends.
func (c *Channel) dialIMAP(ctx context.Context) (*imapclient.Client, error) {
	d := tls.Dialer{Config: &tls.Config{RootCAs: c.cfg.RootCAs}}
	conn, err := d.DialContext(ctx, "tcp", c.cfg.IMAPAddr)
	if err != nil {
		return nil, fmt.Errorf("imap connect: %w", err)
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	cl := imapclient.New(conn, nil)
	if err := cl.Login(c.cfg.Login, c.cfg.AppPassword).Wait(); err != nil {
		return nil, fmt.Errorf("imap login: %w: %w", err, ErrAuth)
	}
	return cl, nil
}

// fetchInbox reads the inbox in two steps because IMAP SEARCH matches
// substrings: first only the address headers of the candidates, then the
// whole of each message that is addressed to the alias exactly.
func (c *Channel) fetchInbox(cl *imapclient.Client, since time.Time) ([]channel.Inbound, error) {
	uids, err := examineAndSearch(cl, "INBOX", since, aliasCriteria(c.cfg.Address))
	if err != nil || len(uids) == 0 {
		return nil, err
	}
	fields := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"To", "Cc", "Delivered-To"}, Peek: true}
	heads, err := cl.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{fields}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap fetch inbox addresses: %w", err)
	}
	var ours []imap.UID
	for _, m := range heads {
		if !m.InternalDate.Before(since) && addressedTo(m.FindBodySection(fields), c.cfg.Address) {
			ours = append(ours, m.UID)
		}
	}
	if len(ours) == 0 {
		return nil, nil
	}
	whole := &imap.FetchItemBodySection{Peek: true}
	msgs, err := cl.Fetch(imap.UIDSetNum(ours...), &imap.FetchOptions{UID: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{whole}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap fetch inbox: %w", err)
	}
	var out []channel.Inbound
	for _, m := range msgs {
		in, err := parseInbound(m.FindBodySection(whole))
		if err != nil {
			return nil, fmt.Errorf("inbox message %d: %w", m.UID, err)
		}
		if c.isOwnSend(in.ExternalID) {
			continue
		}
		in.ReceivedAt = m.InternalDate
		out = append(out, in)
	}
	return out, nil
}

// fetchOwnerReplies reads the headers, and only the headers, of every
// mailbox marked \Sent, so the owner's own text is never seen.
func (c *Channel) fetchOwnerReplies(ctx context.Context, cl *imapclient.Client, since time.Time) ([]channel.Inbound, error) {
	boxes, err := cl.List("", "*", nil).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap list: %w", err)
	}
	var out []channel.Inbound
	for _, box := range boxes {
		if !slices.Contains(box.Attrs, imap.MailboxAttrSent) {
			continue
		}
		got, err := c.fetchSentHeaders(ctx, cl, box.Mailbox, since)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

func (c *Channel) fetchSentHeaders(ctx context.Context, cl *imapclient.Client, mailbox string, since time.Time) ([]channel.Inbound, error) {
	uids, err := examineAndSearch(cl, mailbox, since, imap.SearchCriteria{})
	if err != nil || len(uids) == 0 {
		return nil, err
	}
	header := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, Peek: true}
	msgs, err := cl.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{header}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap fetch %s headers: %w", mailbox, err)
	}
	var out []channel.Inbound
	for _, m := range msgs {
		in, err := parseHeader(m.FindBodySection(header))
		if err != nil {
			return nil, fmt.Errorf("%s message %d: %w", mailbox, m.UID, err)
		}
		if c.isOwnSend(in.ExternalID) || m.InternalDate.Before(since) || !c.cfg.IsBotThread(ctx, threadIDs(in)) {
			continue
		}
		in.ReceivedAt = m.InternalDate
		in.FromOwner = true
		out = append(out, in)
	}
	return out, nil
}

// examineAndSearch opens mailbox read-only and returns the UIDs matching
// criteria. IMAP compares whole dates in the server's time zone, so the
// search starts a day early and callers compare exact received times.
func examineAndSearch(cl *imapclient.Client, mailbox string, since time.Time, criteria imap.SearchCriteria) ([]imap.UID, error) {
	if _, err := cl.Select(mailbox, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return nil, fmt.Errorf("imap examine %s: %w", mailbox, err)
	}
	criteria.Since = since.AddDate(0, 0, -1)
	data, err := cl.UIDSearch(&criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("imap search %s: %w", mailbox, err)
	}
	return data.AllUIDs(), nil
}

// aliasCriteria matches mail with the alias in To, Cc or Delivered-To.
func aliasCriteria(address string) imap.SearchCriteria {
	field := func(key string) imap.SearchCriteria {
		return imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: key, Value: address}}}
	}
	ccOrDelivered := imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{field("Cc"), field("Delivered-To")}}}
	return imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{field("To"), ccOrDelivered}}}
}

// addressedTo reports whether address appears as a whole address, in any
// letter case, in the header lines.
func addressedTo(header []byte, address string) bool {
	tokens := strings.FieldsFunc(strings.ToLower(string(header)), func(r rune) bool {
		return strings.ContainsRune(" \t\r\n,;:<>\"()", r)
	})
	return slices.Contains(tokens, strings.ToLower(address))
}

// isOwnSend reports whether id is a Message-ID the bot generated.
func (c *Channel) isOwnSend(id string) bool {
	return strings.HasPrefix(id, botIDPrefix) && strings.HasSuffix(strings.ToLower(id), "@"+strings.ToLower(c.domain()))
}
