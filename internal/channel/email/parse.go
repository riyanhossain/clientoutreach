package email

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"net/netip"
	"net/textproto"
	"slices"
	"strings"
	"unicode"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decodes the legacy charsets replies still arrive in
	"github.com/emersion/go-message/mail"

	"github.com/riyanhossain/clientoutreach/internal/channel"
)

// maxBodyChars caps an inbound body; a reply worth classifying is far
// shorter.
const maxBodyChars = 20000

// parseInbound reads a whole inbound message. notFailed reports a delivery
// report whose every action is other than failed (RFC 3464): a delay or a
// success is neither a bounce nor a reply.
func parseInbound(raw []byte) (in channel.Inbound, notFailed bool, err error) {
	e, err := message.Read(bytes.NewReader(raw))
	if e == nil { // Read still returns a readable entity for an unknown charset or encoding
		return channel.Inbound{}, false, fmt.Errorf("read message: %w", err)
	}
	h := mail.Header{Header: e.Header}
	in = headerFields(h)
	c := readContent(e)
	body := c.plain
	if strings.TrimSpace(body) == "" {
		body = stripTags(c.html)
	}
	in.Body = cut(strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")), maxBodyChars)
	// A report that names no action is read as before: a bounce.
	in.Bounce = c.failed || (!c.notFailed && (c.report || isMailSystem(in.From)))
	in.Refused, in.RefusedIPs = c.refused, c.refusedIPs
	if in.Bounce && c.reportedID != "" {
		in.InReplyTo = c.reportedID
	}
	in.AutoReply = isAutoReply(h)
	return in, c.notFailed && !c.failed, nil
}

// parseHeader reads a message's header lines alone.
func parseHeader(raw []byte) (channel.Inbound, error) {
	e, err := message.Read(bytes.NewReader(raw))
	if e == nil {
		return channel.Inbound{}, fmt.Errorf("read header: %w", err)
	}
	return headerFields(mail.Header{Header: e.Header}), nil
}

func headerFields(h mail.Header) channel.Inbound {
	subject, _ := h.Subject() // on an unknown charset this is the undecoded text, which is good enough
	return channel.Inbound{
		ExternalID: firstID(h.Get("Message-Id")),
		From:       firstAddress(h, "From"),
		To:         firstAddress(h, "To"),
		Subject:    subject,
		InReplyTo:  firstID(h.Get("In-Reply-To")),
		References: msgIDs(h.Get("References")),
	}
}

// content is what the parts of an inbound message hold.
type content struct {
	plain, html string
	report      bool   // a delivery-status report is attached
	failed      bool   // the report names a recipient whose action is failed
	notFailed   bool   // the report names a recipient whose action is another
	reportedID  string // the Message-ID of the message the report is about
	refused     bool   // the report says a recipient refused it as spam, by policy or for a blocklist
	refusedIPs  []string
}

// readContent walks every part. A malformed part ends the walk and what was
// read before it is kept, so one broken message cannot block the inbox.
func readContent(e *message.Entity) content {
	var c content
	var plainText, htmlText strings.Builder
	_ = e.Walk(func(_ []int, part *message.Entity, _ error) error {
		// The error passed in only reports an unknown charset or encoding;
		// the part is still readable as it is.
		t, _, _ := part.Header.ContentType()
		switch t {
		case "text/plain":
			appendPart(&plainText, part.Body)
		case "text/html":
			appendPart(&htmlText, part.Body)
		case "message/delivery-status":
			c.report = true
			r := readReport(part.Body)
			c.failed, c.notFailed = c.failed || r.failed, c.notFailed || r.notFailed
			c.refused = c.refused || r.refused
			c.refusedIPs = append(c.refusedIPs, r.refusedIPs...)
		case "message/rfc822", "text/rfc822-headers":
			c.reportedID = reportedID(part.Body)
		}
		return nil
	})
	c.plain, c.html = plainText.String(), htmlText.String()
	return c
}

// appendPart adds a part's text on a new line, keeping whatever could be
// read of a broken part.
func appendPart(b *strings.Builder, r io.Reader) {
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	_, _ = io.Copy(b, r)
}

// reportedID returns the Message-ID in the header a delivery report quotes.
func reportedID(r io.Reader) string {
	e, _ := message.Read(r) // an unreadable quote leaves the bounce's own In-Reply-To
	if e == nil {
		return ""
	}
	return firstID(e.Header.Get("Message-Id"))
}

// refusalWords are what a 5.7.x diagnostic says when the message was turned
// away for being spam or for the sender's standing, as Gmail, Microsoft and
// Yahoo word it.
var refusalWords = []string{"spam", "unsolicited", "policy", "reputation", "blocked", "block list", "blocklist", "blacklist", "listed"}

// blocklistNames are public blocklists a diagnostic may name whatever its
// status code.
var blocklistNames = []string{"spamhaus", "spamcop", "barracuda", "sorbs", "abuseat", "uceprotect", "mailspike", "psbl"}

// readReport reads a delivery-status part (RFC 3464): a per-message group,
// then one group per recipient, separated by blank lines. It reports the
// recipients' actions, whether any recipient was refused and the IPv4
// addresses those refusals name. What can't be read is not a refusal,
// because a false one can pause a server.
func readReport(r io.Reader) content {
	// A real report is a few kilobytes; the cap keeps a crafted one cheap.
	tp := textproto.NewReader(bufio.NewReader(io.LimitReader(r, 64<<10)))
	var c content
	for {
		group, err := tp.ReadMIMEHeader()
		if err != nil && !errors.Is(err, io.EOF) {
			return c
		}
		switch strings.ToLower(strings.TrimSpace(group.Get("Action"))) {
		case "":
		case "failed":
			c.failed = true
		default:
			c.notFailed = true
		}
		if diagnostic := group.Get("Diagnostic-Code"); isRefusal(group.Get("Status"), diagnostic) {
			c.refused = true
			c.refusedIPs = appendIPv4s(c.refusedIPs, diagnostic)
		}
		if err != nil {
			return c
		}
	}
}

// isRefusal applies the conservative rule: a permanent failure (5.x.x) that
// is not about the address (5.1.x) or the mailbox (5.2.x), and that either is
// a 5.7.x security or policy failure in refusal words or names a blocklist.
func isRefusal(status, diagnostic string) bool {
	class, rest, _ := strings.Cut(strings.TrimSpace(status), ".")
	subject, _, ok := strings.Cut(rest, ".")
	if !ok || class != "5" || subject == "1" || subject == "2" {
		return false
	}
	text := strings.ToLower(diagnostic)
	says := func(words []string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(text, w) })
	}
	return (subject == "7" && says(refusalWords)) || says(blocklistNames)
}

// appendIPv4s adds each IPv4 address named in text that ips lacks.
func appendIPv4s(ips []string, text string) []string {
	notInAddress := func(r rune) bool { return r != '.' && (r < '0' || r > '9') }
	for _, word := range strings.FieldsFunc(text, notInAddress) {
		a, err := netip.ParseAddr(strings.Trim(word, "."))
		if err == nil && a.Is4() && !slices.Contains(ips, a.String()) {
			ips = append(ips, a.String())
		}
	}
	return ips
}

// isMailSystem reports whether from is a mail server's own address, which
// writes only to report a delivery failure.
func isMailSystem(from string) bool {
	local, _, _ := strings.Cut(strings.ToLower(from), "@")
	return local == "mailer-daemon" || local == "postmaster"
}

func isAutoReply(h mail.Header) bool {
	submitted := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted")))
	precedence := strings.ToLower(strings.TrimSpace(h.Get("Precedence")))
	return (submitted != "" && submitted != "no") || precedence == "auto_reply" || precedence == "bulk" || h.Has("X-Autoreply")
}

// stripTags turns HTML into its text: tags are dropped and character
// references decoded.
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

// cut keeps the first n characters of s.
func cut(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// firstAddress returns the first address in the field, or "" when it is
// missing or malformed.
func firstAddress(h mail.Header, key string) string {
	addrs, err := h.AddressList(key)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address
}

// msgIDs splits a Message-ID, In-Reply-To or References value into bare ids.
func msgIDs(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == '<' || r == '>' || r == ',' || unicode.IsSpace(r) })
}

func firstID(v string) string {
	if ids := msgIDs(v); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// threadIDs lists the ids that tie a message to its thread.
func threadIDs(in channel.Inbound) []string {
	return slices.DeleteFunc(append([]string{in.InReplyTo}, in.References...), func(id string) bool { return id == "" })
}
