package emailtest

import (
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/textproto"
	"strings"
)

// smtpSession is one client connection to the fake SMTP server. It speaks
// the commands a submission client uses, with Gmail-like replies.
type smtpSession struct {
	s       *Servers
	conn    net.Conn
	tp      *textproto.Conn
	tls     bool
	login   string   // set once signed in
	account *account // the login's, once signed in
	hello   string   // the client's name, from EHLO or HELO
	from    string
	to      []string
}

func (s *Servers) serveSMTP(conn net.Conn) {
	defer conn.Close()
	ss := &smtpSession{s: s, conn: conn, tp: textproto.NewConn(conn)}
	ss.reply(220, "localhost ESMTP emailtest")
	for {
		line, err := ss.tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		if !ss.handle(strings.ToUpper(verb), arg) {
			return
		}
	}
}

// handle runs one command and reports whether the connection stays open.
func (ss *smtpSession) handle(verb, arg string) bool {
	switch verb {
	case "EHLO", "HELO":
		ss.hello = arg
		ss.ehlo()
	case "STARTTLS":
		return ss.startTLS()
	case "AUTH":
		ss.auth(arg)
	case "MAIL":
		ss.mail(arg)
	case "RCPT":
		ss.rcpt(arg)
	case "DATA":
		return ss.data()
	case "RSET":
		ss.from, ss.to = "", nil
		ss.reply(250, "2.1.5 OK")
	case "NOOP":
		ss.reply(250, "2.0.0 OK")
	case "QUIT":
		ss.reply(221, "2.0.0 closing connection")
		return false
	default:
		ss.reply(502, "5.5.1 unrecognized command")
	}
	return true
}

func (ss *smtpSession) reply(code int, msg string) {
	_ = ss.tp.PrintfLine("%d %s", code, msg) // a broken connection ends at the next read
}

// plainAllowed reports whether a login and mail may travel without TLS,
// which only a NoTLS server allows.
func (ss *smtpSession) plainAllowed() bool { return ss.tls || ss.s.isSet(&ss.s.noTLS) }

func (ss *smtpSession) ehlo() {
	exts := []string{"localhost"}
	if !ss.tls && !ss.s.isSet(&ss.s.noTLS) {
		exts = append(exts, "STARTTLS")
	}
	if ss.plainAllowed() {
		exts = append(exts, "AUTH PLAIN")
	}
	for i, ext := range exts {
		sep := "-"
		if i == len(exts)-1 {
			sep = " "
		}
		_ = ss.tp.PrintfLine("250%s%s", sep, ext)
	}
}

func (ss *smtpSession) startTLS() bool {
	if ss.tls || ss.s.isSet(&ss.s.noTLS) {
		ss.reply(502, "5.5.1 STARTTLS not available")
		return true
	}
	ss.reply(220, "2.0.0 Ready to start TLS")
	tc := tls.Server(ss.conn, ss.s.tlsConfig)
	if err := tc.Handshake(); err != nil {
		return false
	}
	// RFC 3207: everything learned before the upgrade is forgotten.
	ss.conn, ss.tp, ss.tls = tc, textproto.NewConn(tc), true
	ss.login, ss.account, ss.hello, ss.from, ss.to = "", nil, "", "", nil
	return true
}

func (ss *smtpSession) auth(arg string) {
	if !ss.plainAllowed() {
		ss.reply(530, "5.7.0 Must issue a STARTTLS command first")
		return
	}
	mech, initial, _ := strings.Cut(arg, " ")
	raw, err := base64.StdEncoding.DecodeString(initial)
	creds := strings.Split(string(raw), "\x00")
	if !strings.EqualFold(mech, "PLAIN") || err != nil || len(creds) != 3 {
		ss.reply(535, "5.7.8 Username and Password not accepted")
		return
	}
	a, ok := ss.s.signIn(creds[1], creds[2])
	if !ok {
		ss.reply(535, "5.7.8 Username and Password not accepted")
		return
	}
	ss.login, ss.account = creds[1], a
	ss.reply(235, "2.7.0 Accepted")
}

func (ss *smtpSession) mail(arg string) {
	from := envelopeAddress(arg)
	switch {
	case ss.account == nil:
		ss.reply(530, "5.7.0 Authentication Required")
	case !ss.s.sendsAs(ss.account, from):
		ss.reply(553, "5.7.1 sender address not allowed")
	case ss.s.take(&ss.s.refuseSender):
		ss.reply(550, "5.4.5 Daily user sending limit exceeded")
	case ss.s.take(&ss.s.deferSender):
		ss.reply(451, "4.7.1 try again later")
	default:
		ss.from = from
		ss.reply(250, "2.1.0 OK")
	}
}

func (ss *smtpSession) rcpt(arg string) {
	switch {
	case ss.from == "":
		ss.reply(503, "5.5.1 MAIL first")
	case ss.s.take(&ss.s.rejectRecipient):
		ss.reply(550, "5.1.1 recipient address rejected")
	case ss.s.take(&ss.s.deferRecipient):
		ss.reply(450, "4.2.1 mailbox busy, try again later")
	default:
		ss.to = append(ss.to, envelopeAddress(arg))
		ss.reply(250, "2.1.5 OK")
	}
}

func (ss *smtpSession) data() bool {
	if len(ss.to) == 0 {
		ss.reply(503, "5.5.1 RCPT first")
		return true
	}
	ss.reply(354, "Go ahead")
	b, err := ss.tp.ReadDotBytes()
	if err != nil {
		return false
	}
	ss.s.record(RawMessage{Login: ss.login, From: ss.from, To: ss.to, Data: string(b), Hello: ss.hello})
	ss.from, ss.to = "", nil
	if ss.s.take(&ss.s.dropAfterData) {
		return false // close without the final reply
	}
	ss.reply(250, "2.0.0 OK queued")
	return true
}

// envelopeAddress takes the address out of "FROM:<a@example.com> ...".
func envelopeAddress(arg string) string {
	_, rest, _ := strings.Cut(arg, ":")
	addr, _, _ := strings.Cut(rest, ">")
	return strings.TrimPrefix(strings.TrimSpace(addr), "<")
}
