package emailtest

import (
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// imapSession serves one IMAP connection from the in-memory mailbox. Besides
// imitating Gmail, it refuses what the bot must never do, so any test that
// uses these servers catches a regression of invariant 8.
type imapSession struct {
	*imapmemserver.UserSession // nil until login

	s        *Servers
	selected string
}

func (sess *imapSession) Login(username, password string) error {
	if sess.s.isSet(&sess.s.rejectLogin) {
		return imapserver.ErrAuthFailed
	}
	if err := sess.s.user.Login(username, password); err != nil {
		return err
	}
	sess.UserSession = imapmemserver.NewUserSession(sess.s.user)
	return nil
}

// Select refuses a read-write SELECT: the bot may only EXAMINE.
func (sess *imapSession) Select(name string, options *imap.SelectOptions) (*imap.SelectData, error) {
	if !options.ReadOnly {
		return nil, refused("emailtest: the bot must open mailboxes read-only (EXAMINE)")
	}
	data, err := sess.UserSession.Select(name, options)
	if err == nil {
		sess.selected = name
	}
	return data, err
}

// Fetch refuses to return the text of the owner's sent mail; only its
// headers may be read.
func (sess *imapSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	if sess.selected == sentMailbox && readsText(options) {
		return refused("emailtest: the bot may read only the headers of sent mail")
	}
	return sess.UserSession.Fetch(w, numSet, options)
}

// List reports the special-use attributes in every response, as Gmail does.
func (sess *imapSession) List(w *imapserver.ListWriter, ref string, patterns []string, _ *imap.ListOptions) error {
	boxes := []imap.ListData{
		{Mailbox: "INBOX", Delim: '/'},
		{Mailbox: sentMailbox, Delim: '/', Attrs: []imap.MailboxAttr{imap.MailboxAttrSent}},
	}
	for i := range boxes {
		for _, pattern := range patterns {
			if imapserver.MatchList(boxes[i].Mailbox, '/', ref, pattern) {
				if err := w.WriteList(&boxes[i]); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func readsText(options *imap.FetchOptions) bool {
	if len(options.BinarySection) > 0 {
		return true
	}
	for _, bs := range options.BodySection {
		if bs.Specifier != imap.PartSpecifierHeader {
			return true
		}
	}
	return false
}

func refused(text string) error {
	return &imap.Error{Type: imap.StatusResponseTypeNo, Text: text}
}
