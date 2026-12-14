package emailtest

import (
	"strings"
	"time"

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
	account  *account // nil until login
	selected string
}

func (sess *imapSession) Login(username, password string) error {
	a, ok := sess.s.signIn(username, password)
	if !ok {
		return imapserver.ErrAuthFailed
	}
	sess.UserSession = imapmemserver.NewUserSession(a.user)
	sess.account = a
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
// headers may be read. It counts the messages whose text it returns.
func (sess *imapSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	if !readsText(options) {
		return sess.UserSession.Fetch(w, numSet, options)
	}
	if sess.selected == sess.s.sentFolderName() {
		return refused("emailtest: the bot may read only the headers of sent mail")
	}
	if uids, ok := numSet.(imap.UIDSet); ok {
		n, _ := uids.Nums()
		sess.s.mu.Lock()
		sess.s.readInFull += len(n)
		sess.s.mu.Unlock()
	}
	return sess.UserSession.Fetch(w, numSet, options)
}

// Search also finds the inbox messages DeliverUnreadable put there: the
// in-memory server cannot read their header, where a real server's index
// still finds them.
func (sess *imapSession) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	data, err := sess.UserSession.Search(kind, criteria, options)
	if err != nil || kind != imapserver.NumKindUID || sess.selected != "INBOX" {
		return data, err
	}
	sess.s.mu.Lock()
	extra := sess.account.unreadable
	sess.s.mu.Unlock()
	if len(extra) > 0 {
		data.All = imap.UIDSetNum(append(data.AllUIDs(), extra...)...)
	}
	return data, nil
}

// List reports the special-use attributes in every response, as Gmail does.
func (sess *imapSession) List(w *imapserver.ListWriter, ref string, patterns []string, _ *imap.ListOptions) error {
	junk := []imap.MailboxAttr{imap.MailboxAttrJunk}
	if sess.s.isSet(&sess.s.noJunkFolder) {
		junk = nil
	}
	sent := []imap.MailboxAttr{imap.MailboxAttrSent}
	if sess.s.isSet(&sess.s.sentUnmarked) {
		sent = nil
	}
	boxes := []imap.ListData{
		{Mailbox: "INBOX", Delim: '/'},
		{Mailbox: sess.s.sentFolderName(), Delim: '/', Attrs: sent},
		{Mailbox: junkMailbox, Delim: '/', Attrs: junk},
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

// junkMailbox carries Gmail's English name; the channel finds it by its
// \Junk attribute.
const junkMailbox = "[Gmail]/Spam"

// DeliverToJunk puts raw in the first mailbox's junk folder, as if the
// server had filed it as spam.
func (s *Servers) DeliverToJunk(raw string) {
	s.t.Helper()
	s.appendTo(s.first, junkMailbox, raw)
}

// NoJunkFolder makes LIST mark no folder \Junk, as a server without
// SPECIAL-USE does.
func (s *Servers) NoJunkFolder() { s.set(&s.noJunkFolder) }

// ReadInFull returns how many messages the IMAP server has sent the text of.
func (s *Servers) ReadInFull() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readInFull
}

// DeliverUnreadable puts in the first mailbox's inbox, received at date, a
// message to its address that no parser reads: its header is longer than
// the 1 MB go-message accepts.
func (s *Servers) DeliverUnreadable(date time.Time) {
	s.t.Helper()
	raw := "To: " + s.Config.Address + "\r\nMessage-ID: <unreadable@example.com>\r\nX-Padding: " +
		strings.Repeat("x", 1<<20) + "\r\n\r\nUnreadable.\r\n"
	data, err := s.first.user.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: date})
	if err != nil {
		s.t.Fatalf("emailtest: append to INBOX: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.first.unreadable = append(s.first.unreadable, data.UID)
}
