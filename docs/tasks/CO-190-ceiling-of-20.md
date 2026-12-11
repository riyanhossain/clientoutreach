---
id: CO-190
title: The ceiling of 20: every message counts and is held, replies included
milestone: R9
wave: 56
priority: P0
size: L
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-186, CO-188]
owns: [internal/safety/caps*.go, internal/safety/fleet.go, internal/safety/fleet_test.go, internal/safety/fleetsync_test.go, internal/fleet/servers*.go, internal/fleetclient/**, internal/sequence/jobs*.go, internal/api/connections_server*.go, web/src/routes/connections/MailServer.tsx, internal/safety/mailbox.go, internal/safety/guard.go, internal/safety/ledger.go, internal/safety/fleetserver.go, internal/sequence/send.go, web/src/routes/connections/types.ts, internal/safety/capat.go, internal/fleet/contacts.go]
---

## Context
The owner decided (2026-12-11): "We will send less than 20, and even a human doesn't send over 20." Today the server-wide ramp counts first contacts only (`safety/capsserver.go`, `fleet/servers.go`), so follow-ups and replies go out on top of it, and it climbs from 20 to 300 a day by itself. The mail server's address is shared with the owner's company mail, and the VPS provider limits sending to 5 messages a minute, while every mailbox with a message due is dispatched at the same tick.

## Target
One constant, 20 messages a day for each mail server, that holds every message to a lead, in each agent and across agents (architecture-r9 §8.2, §5.4).

## Change
1. **One constant replaces the ramp.** In `safety` and in the registry, the server's limit is 20 a day and does not climb. Remove the ramp to 300.
2. **Every message to a lead counts and is held:** `first_contact`, `follow_up` and `reply`. When the day is full, the guard answers `server_cap` (or `fleet_server_cap` from the registry) with a retry time at the first working window of the next local day, as today. A reply is held like the rest: it was approved, and it goes tomorrow.
3. **Never 21.**
   - Inside one agent, `recheckLimits` already runs in the transaction that records the intent; `serverFull` now counts every action.
   - Across agents, the registry takes the place when `Begin` asks, not when the send is confirmed. `fleetclient.CheckRequest` gains `MessageID` and `Reserve`. A check with `Reserve` set, when allowed, counts the message once (`server_claims`' key makes a repeat harmless) and the later claim does not count it again. A check without `Reserve`, as `Authorize` makes, counts nothing.
   - A send that then fails keeps its place. A day may end below 20 and never above.
4. **Outside the count:** `preflight_test` and `owner_alert`, which reach only the owner. CO-188 already keeps them from being named to the registry.
5. **Order within a day.** The tick takes due messages replies first, then follow-ups, then first contacts, each oldest first.
6. **Spacing.** The `message.send` jobs one tick creates for own-server mailboxes are enqueued to run 30 seconds apart, so one agent hands the server at most 2 messages a minute.
7. **A message left `sending`** whose ledger row is confirmed is marked sent by the next tick. Today it stays `sending` for good when the write after `Confirm` fails.
8. **On screen.** The mail-server panel on Connections shows how many of today's 20 are used.

## Interfaces
- **Produces:** `fleetclient.CheckRequest.MessageID` and `.Reserve`; the limit of 20 in both places.
- **Consumes:** the guard's `owner_alert` handling (CO-188); `notSent` and the pause reasons (CO-186).
- The per-mailbox caps and ramp are unchanged. The lower limit always wins.

## Constraints
- The ceiling is a constant. No setting, flag, file or screen changes it (invariant 15, R9-4).
- It is per mail server (`mail_server.IPv4`). A mailbox that is not own-server names no server and keeps its own caps.
- A paused server still stops everything, replies included (architecture-fleet §13.3).
- Replies still wait for the owner's approval first (invariant 17). The ceiling only delays an approved one.
- `internal/safety/guard*.go`, `ledger*.go`, `mailbox*.go` and `fleetserver*.go` belong to CO-188. If one must change, `ask`.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the mail-server panel.
- No migration: `server_sends` and `server_claims` already hold what is needed.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestTheTwentiethMessageGoesAndTheTwentyFirstWaits`: a table over `first_contact`, `follow_up` and `reply`, with the retry time on the next local day.
- [ ] `TestTheLimitIsStillTwentyOnDayFortyThree`.
- [ ] `TestThreeMailboxesWithRoomOfTheirOwnCannotPassTwenty`.
- [ ] `TestTwoAgentsRacingForTheTwentiethPlaceSendExactlyOne`, against the registry.
- [ ] `TestAReservedPlaceIsCountedOnce`: the reserving check and the claim for one message count one.
- [ ] `TestAFailedSendNeverLetsATwentyFirstOut`.
- [ ] `TestPreflightTestAndOwnerAlertAreNotCounted`.
- [ ] `TestTheTickTakesRepliesThenFollowUpsThenFirstContacts`.
- [ ] `TestOwnServerSendJobsOfOneTickRunThirtySecondsApart`.
- [ ] `TestAConfirmedMessageLeftSendingIsMarkedSent`.
- [ ] `TestMailServerPanelShowsTodaysCount`.
- [ ] `make verify` is green.

## References
architecture-r9 §2 (decision 3), §5.4, §8.2, §12 (R9-4) · audit P1-8 · architecture-fleet §13.3, §13.4
