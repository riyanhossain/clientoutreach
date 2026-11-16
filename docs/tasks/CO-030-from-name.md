---
id: CO-030
title: Emails show the owner's name as the sender
milestone: R1
wave: 7
priority: P0
size: S
area: channel
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-019, CO-020]
owns: [internal/channel/channel.go, internal/channel/email/send.go, internal/channel/email/send_test.go, internal/sequence/send.go, internal/sequence/send_test.go]
---

## Context
CO-026 found that production leaves `email.Config.OwnerName` empty, so recipients see a bare address with no display name in `From`. Cold email from a nameless address looks like spam and hurts deliverability. The name lives in the owner profile, which the owner edits in the dashboard after the app starts, so it has to be read at send time, not at startup. Read [architecture §3.1 `channel`](../architecture.md#31-exported-interfaces).

## Target
`internal/channel/channel.go`, `internal/channel/email/send.go`, `internal/sequence/send.go`.

## Change
1. **`channel.Outbound`** gains `FromName string` (additive).
2. **Email `Send`:** the `From` header is `FromName <Address>` when `FromName` is set, else `Config.OwnerName <Address>` when that's set, else the bare address. Encode the display name per RFC 5322 and RFC 2047 (for example with `net/mail.Address`), so non-ASCII names and quotes are safe.
3. **Sequence `message.send`:** set `FromName` from `settings.Store.Profile(ctx).Name` on every send. If the profile has no name, leave it empty.

## Interfaces
- **Consumes:** `settings.Store.Profile`.
- **Produces:** `channel.Outbound.FromName`.

## Constraints
- No other change to the send path's order or checks (architecture §9, invariants 1 and 2).
- No real mail server; `emailtest` fakes only.

## Ownership
May edit the five files in `owns`.

## Acceptance
- [ ] `TestSendUsesFromName` and `TestSendEncodesNonASCIIFromName` (the fake SMTP server receives `From: "Zoë Example" <outreach@example.com>` correctly encoded).
- [ ] `TestSendFallsBackToConfigOwnerNameThenBareAddress`.
- [ ] `TestMessageSendUsesProfileNameAtSendTime`: change the profile name between two sends; each uses the name current at its send.
- [ ] `make verify` passes, including `internal/e2e`.

## References
CO-026 #93 · CO-019 · CO-020
