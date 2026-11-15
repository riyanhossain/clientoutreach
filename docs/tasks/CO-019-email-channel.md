---
id: CO-019
title: Channel interfaces and email channel
milestone: R1
wave: 1
priority: P0
size: L
area: channel
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-001]
owns: [internal/channel/**]
---

## Context
Channels are how the bot reaches people. This task defines the small interfaces every channel implements and builds the first one: email through the owner's Gmail mailbox, sending from a dedicated alias over SMTP and reading over IMAP ([PRD §6.4](../PRD.md#64-channels)). The bot must read only its own mail ([architecture §9](../architecture.md#9-invariants), invariant 8). Read [architecture §3.1 `channel`](../architecture.md#31-exported-interfaces) and review focus 5 in the [tasks README](./README.md#review-focus).

## Target
`internal/channel/channel.go`, `internal/channel/email/email.go`, `internal/channel/email/send.go`, `internal/channel/email/fetch.go`, `internal/channel/email/parse.go`, `internal/channel/email/emailtest/`.

## Change
1. **`channel.go`.** The types and interfaces under `// channel` in architecture §3.1, exactly.
2. **Read current documentation first** for the IMAP and SMTP libraries you choose and for Gmail's IMAP and SMTP settings (ports, TLS, app passwords, the name of the sent-mail folder). Name what you read, and the date, in the PR.
3. **`email.New(cfg Config) *Channel`** with `Config{Address, Login, AppPassword, IMAPAddr, SMTPAddr, OwnerName string; IsBotThread func(ctx context.Context, messageIDs []string) bool; RootCAs *x509.CertPool; Clock clock.Clock}`. `Clock` nil means `clock.Real{}`; it stamps the `Date` header and `Health.LastSuccess` (coding standards §2). `RootCAs` nil means the system roots; only tests set it, to trust `emailtest`'s loopback certificate (PM decision, 2026-11-16; never `InsecureSkipVerify`). `Name()` is `email`. With an empty `Address`, `Login` or `AppPassword`, `Health` reports `disabled` and `Send` and `Fetch` return an error without connecting.
4. **`Send`.**
   - Builds a plain-text message: `From` as `OwnerName <Address>`, one `To`, `Subject`, `Date`, a generated `Message-ID` at the address's domain, `MIME-Version`, `Content-Type: text/plain; charset=utf-8`, and `List-Unsubscribe: <mailto:Address?subject=unsubscribe>`. For a reply, `In-Reply-To` and `References`.
   - Rejects a header value containing a line break, an empty body, or more than one recipient.
   - Submits over SMTP with STARTTLS and authenticates as `Login`. If the server does not offer TLS, do not send.
   - Returns the `Message-ID` as `externalID`.
   - **Error contract:** wrap `channel.ErrNotSent` when the server definitely did not accept the message (could not connect, TLS or login failed, sender or recipient refused, error before the message data was accepted). Any failure after the data was sent, including a dropped connection before the final reply, returns an error that does **not** wrap `ErrNotSent`.
   - Export `email.ErrAuth`, wrapped (together with `ErrNotSent`) on a login failure.
5. **`Fetch(since)`.** Opens mailboxes read-only and never changes flags, moves or deletes anything.
   - **Inbox:** messages received at or after `since` that are addressed to `Address` (`To`, `Cc` or `Delivered-To`). Messages not addressed to the alias are not fetched at all.
   - **Sent mail:** for messages sent at or after `since`, fetch **headers only**. Return one only when `IsBotThread` is true for its `In-Reply-To` and `References` ids, and only with `FromOwner = true` and an empty `Body`. The owner's own message text is never read.
   - Skip messages whose `Message-ID` the bot itself generated (those are the bot's own sends).
6. **Parsing an inbound message.** `Body` is the plain-text part (falling back to the HTML part with tags removed), cut at 20,000 characters. `Bounce` is true for a delivery-status report or a sender of `mailer-daemon` or `postmaster`; when the report names the failed message id, put it in `InReplyTo`. `AutoReply` is true when `Auto-Submitted` is not `no`, or `Precedence` is `auto_reply` or `bulk`, or an `X-Autoreply` header is present.
7. **`Health`.** Connects and logs in over IMAP without sending anything: `ok`, or `stopped` with a short reason that contains no credentials.
8. **`emailtest`.** `NewServers(t) *Servers` starts in-process SMTP and IMAP servers on loopback and returns a ready `email.Config`; helpers `Sent() []RawMessage`, `Deliver(raw string)` (puts a message in the inbox), `DeliverToSent(raw string)`, `DropAfterData()` (the next send loses its connection after the data), `RejectLogin()`, `RejectRecipient()` (the next send's RCPT gets 550), `NoTLS()` (SMTP stops offering STARTTLS).

## Interfaces
- **Consumes:** nothing from other packages beyond the standard library and the mail libraries. (The caller passes secrets from `config.Secrets`.)
- **Produces:** everything under `// channel` in architecture §3.1, `email.New`, `email.Config`, `email.ErrAuth`, and the `emailtest` helpers above, used by CO-020, CO-021 and CO-026.

## Constraints
- **No real mail server is contacted by any test,** and no real address appears in fixtures (`@example.com` only).
- This package does not check caps, suppression or approval, and does not write to the database. Callers go through `safety.Guard` (invariant 1).
- Never HTML, never attachments, never tracking.
- Credentials never appear in logs or error strings.

## Ownership
May edit `internal/channel/**`.

## Acceptance
- [ ] `TestSendProducesExpectedHeadersAndPlainText`: inspect the message the fake SMTP server received, including `List-Unsubscribe` and a `Message-ID` equal to the returned id.
- [ ] `TestReplySetsInReplyToAndReferences`.
- [ ] `TestSendRejectsHeaderInjection`: a subject containing `\r\nBcc: x@example.com`.
- [ ] `TestSendWithoutTLSIsNotSent`: wraps `ErrNotSent`.
- [ ] `TestLoginFailureWrapsErrNotSentAndErrAuth`.
- [ ] `TestRecipientRefusedWrapsErrNotSent`.
- [ ] `TestConnectionDroppedAfterDataIsUnknown` (review focus 1): the error does not wrap `ErrNotSent`.
- [ ] `TestFetchReturnsOnlyMailAddressedToAlias` (invariant 8): of two delivered messages, only the one to the alias is returned.
- [ ] `TestFetchSentReturnsOwnerRepliesInBotThreadsWithoutBody` (review focus 5), and ignores owner mail in other threads.
- [ ] `TestFetchLeavesMailboxUnchanged`: flags and message counts are the same before and after.
- [ ] `TestParseBounceAndAutoReply`: one fixture each, plus an ordinary reply that is neither.
- [ ] `TestHealthOkStoppedAndDisabled`; the stopped reason contains no password.
- [ ] `TestCredentialsNeverLogged`.

## References
[PRD §6.4](../PRD.md#64-channels) · [architecture §3.1, §9](../architecture.md#31-exported-interfaces) · Gmail IMAP and SMTP documentation
