package emailtest

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// SentMessage is one message saved to a mailbox's Sent folder over IMAP.
type SentMessage struct {
	Data string // the message as saved, with \n line endings, as RawMessage.Data
	Seen bool   // whether it was saved marked \Seen
}

// SentFolder returns the messages saved over IMAP to the Sent folder of the
// login that address belongs to, oldest first.
func (s *Servers) SentFolder(address string) []SentMessage {
	s.t.Helper()
	a := s.owner(address)
	if a == nil {
		s.t.Fatalf("emailtest: no mailbox has the address %s", address)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(a.sentFolder)
}

// RefuseAppend makes the IMAP server refuse the next APPEND.
func (s *Servers) RefuseAppend() { s.set(&s.refuseAppend) }

// UnmarkSent makes LIST mark no folder \Sent, as a server without
// SPECIAL-USE does, and names every login's sent folder name.
func (s *Servers) UnmarkSent(name string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for login, a := range s.accounts {
		if err := a.user.Rename(s.sentName, name, nil); err != nil {
			s.t.Fatalf("emailtest: rename %s's sent folder: %v", login, err)
		}
	}
	s.sentName, s.sentUnmarked = name, true
}

// sentFolderName returns the name of every login's sent folder.
func (s *Servers) sentFolderName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sentName
}

// Append accepts a message into the sent folder only: the bot's one write
// is the copy of what it sent (invariant 8).
func (sess *imapSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	if mailbox != sess.s.sentFolderName() {
		return nil, refused("emailtest: the bot may append only to the Sent folder")
	}
	if sess.s.take(&sess.s.refuseAppend) {
		return nil, refused("emailtest: append refused")
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data, err := sess.UserSession.Append(mailbox, literal{bytes.NewReader(raw)}, options)
	if err != nil {
		return nil, err
	}
	sess.s.mu.Lock()
	defer sess.s.mu.Unlock()
	sess.account.sentFolder = append(sess.account.sentFolder, SentMessage{
		Data: strings.ReplaceAll(string(raw), "\r\n", "\n"),
		Seen: slices.Contains(options.Flags, imap.FlagSeen),
	})
	return data, nil
}

// literal hands bytes already read back to the in-memory server.
type literal struct{ *bytes.Reader }
