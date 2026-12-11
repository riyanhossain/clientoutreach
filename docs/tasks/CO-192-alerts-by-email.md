---
id: CO-192
title: Alerts reach the owner by email
milestone: R9
wave: 57
priority: P1
size: M
area: notify
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-185, CO-186, CO-188, CO-189]
owns: [internal/notify/**, internal/sequence/owneralert*.go, internal/api/system*.go, web/src/routes/system/**, internal/app/build.go, cmd/outreach/serve.go]
---

## Context
On a server the desktop notification does nothing (`internal/notify/desktop_other.go`), so an alert waits until the owner opens the app. R9 raises more alerts: a dead job (CO-185), an enrolment ended as `send_failed` (CO-186), a paused mailbox, a report or unsubscribe that matched nothing (CO-184), and a skipped message (CO-189). The owner has to hear about them.

## Target
Unread alerts are emailed to the owner's own address, through the safety guard, from the agent's own mailbox (architecture-r9 §9.4).

## Change
1. **The address.** A new setting, `alert_email` (string, empty by default), set on the agent's System screen under "Email me when something needs me". `GET` and `PUT /api/agents/{id}/system/alerts`. The server refuses an address that belongs to a lead or is on the do-not-contact list, with a field error.
2. **The job `alerts.email`,** every 15 minutes. It lists the unread alerts with an id above the setting `alerts_emailed_through`. With at least one, and no alert email in the last hour, it sends one message and moves the cursor to the newest id listed. With no address set it does nothing and moves nothing.
3. **The message:** a plain-text list of the alerts' titles, how many there are, and a link to Needs you built from the public address. It holds no lead's address, no message text and no alert body. It has no opt-out footer: it goes to the owner.
4. **Through the guard.** `sequence.Runner.SendOwnerAlert(ctx, to, subject, body)` runs `Authorize` → `Begin` → `Send` → `Confirm` or `Fail` with the action `owner_alert`, from the agent's first sendable mailbox, as `SendPreflightTest` does for its action. CO-188 built the guard's side.
5. **When it cannot send.** With no sendable mailbox, the job does nothing and the cursor stays, so the alerts are emailed once a mailbox can send again. They stay unread on the screens meanwhile.
6. **A test.** `POST /api/agents/{id}/system/alerts/test` raises one alert titled "Test alert" and runs the job once. The System screen has the button.

## Interfaces
- **Consumes:** the guard action `owner_alert` and the action type `alert.emailed` (CO-188); `notify.Notifier`; the alerts the other R9 tasks raise.
- **Produces:** `sequence.Runner.SendOwnerAlert`; the job kind `alerts.email`; the settings keys `alert_email` and `alerts_emailed_through`; the routes above.

## Constraints
- The owner alert is the only new thing that sends, and it goes through `safety.Guard` (invariant 1).
- A paused mailbox sends nothing, an alert included (invariant 16). Don't add a way around it.
- The email and the log hold no lead's address and no message text.
- `internal/sequence/send*.go` and `jobs*.go` belong to CO-186 and CO-190. Put this task's code in `owneralert*.go`.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the System screen's alert section.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestTwoAlertsInAnHourMakeOneEmail`.
- [ ] `TestAnAlertIsNeverEmailedTwice`.
- [ ] `TestTheAlertEmailHoldsTitlesAndNoLeadAddress`.
- [ ] `TestWithEveryMailboxPausedNothingIsSentAndTheCursorStays`, and the alerts are emailed after a resume.
- [ ] `TestWithNoAlertAddressNothingIsSent`.
- [ ] `TestAlertAddressThatBelongsToALeadIsRefused`: 422 with a field error.
- [ ] `TestSendOwnerAlertGoesThroughTheGuard`: the fake guard path sees `owner_alert`, and no `send_ledger` row is written.
- [ ] `TestTestAlertRaisesOneAlertAndRunsTheJob`.
- [ ] A cross-agent test for the three routes.
- [ ] `make verify` is green.

## References
architecture-r9 §9.4, §12 (invariants 1 and 16) · audit P1-13
