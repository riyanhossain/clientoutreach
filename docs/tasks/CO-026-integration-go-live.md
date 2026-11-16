---
id: CO-026
title: Integration pass and go-live runbook
milestone: R1
wave: 8
priority: P0
size: L
area: integration
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-010, CO-014, CO-015, CO-018, CO-020, CO-021, CO-022, CO-023, CO-024, CO-025]
owns: [internal/e2e/**, internal/app/**, docs/runbooks/go-live-email.md]
---

## Context
Every package has its own tests; nothing yet proves they work together. This task runs the whole email motion end to end against fakes, fixes any wiring gaps, and writes the runbook the owner follows for the first live send. It is the **R1 exit**: a lead goes from found to replied with every step visible ([PRD §9](../PRD.md#9-releases)). Read [architecture §1](../architecture.md#1-shape), [§9](../architecture.md#9-invariants) and every line of the review focus in the [tasks README](./README.md#review-focus).

## Target
`internal/e2e/`, `docs/runbooks/go-live-email.md`, and wiring fixes in `internal/app/wire.go`.

## Change
1. **Harness.** `internal/e2e` builds the real application through `internal/app` with: a temp data directory, `clock.Fake`, `llmtest.NewFake`, `emailtest.NewServers`, a fake Overpass and Nominatim server, and an `httptest` business website. Add only the smallest test seams `app` needs (for example an options struct for the clock, model client and base URLs); say what you added in the PR.
2. **Scenario 1, the main path.** Driving the queue with `RunOnce` and advancing the clock:
   1. a campaign for one area and category is saved and activated;
   2. the source job finds one business; the site check records `not_mobile` and finds a published address;
   3. scoring qualifies it; it is enrolled; the sequence is drafted; one approval item is pending;
   4. the item is approved through `approval.Service`;
   5. step 1 arrives at the fake SMTP server inside working hours, from the alias, in plain text, ending with the footer;
   6. a reply is delivered to the fake inbox; the next poll stops the sequence and classifies it `interested`;
   7. the lead is `positive`, a `hot_lead` alert exists, an urgent reply item is pending, and advancing the clock 14 days sends **no** follow-up.

   Assert the action log contains, in order: `lead.found`, `sitecheck.done`, `lead.scored`, `enrollment.created`, `draft.created`, `approval.submitted`, `approval.approved`, `send.attempted`, `send.succeeded`, `enrollment.stopped`, `reply.received`, `reply.classified`. (Amended 2026-11-16: the inbox stops the sequence before recording the reply, so a slow model can never let a follow-up go out.)
3. **Scenario 2, stop.** As above, but the reply says "please remove me". The address, lead and domain are suppressed; the lead is `do_not_contact`; a second business found later at the same domain is merged or blocked and never emailed.
4. **Scenario 3, sleep.** Ten sequences approved; the clock jumps three days with no ticks; the following ticks send at most one message each, inside working hours, within the day's cap.
5. **Scenario 4, unknown outcome.** The fake SMTP server drops the connection after the message data. The message stays `sending`, is not resent across further ticks, an alert is raised once, and it appears in `guard.Unresolved`.
6. **Scenario 5, country off.** A lead in a country whose mode is `off` is never enrolled and nothing is sent to it.
7. **Scenario 6, restart.** Stop the application between approval and sending, start it again on the same data directory, and the send happens exactly once.
8. **Fix what the scenarios expose** in `wire.go` (missing handler registrations, the inbox not passed as the `Refresher`, `IsBotThread` not wired into the email channel). A defect inside another package is not yours to fix: report it to the PM as a follow-up with the failing scenario.
9. **`docs/runbooks/go-live-email.md`,** written for the owner, in order:
   1. **Before you start:** create the Gmail alias and confirm you can send from it by hand; turn on 2-Step Verification; create an app password; put the key names from [architecture §2](../architecture.md#2-runtime) in `secrets.env` with mode `600`.
   2. **In the dashboard:** complete the owner profile; set a model for each task; set the daily budget; check working hours; use Test connection on the Channels screen, then **Turn on email** (sending can't start until the owner does; follow-up #90).
   3. **Dry run to yourself:** add one lead by hand whose email is a second address you control, in a campaign of its own; approve its sequence; confirm the email arrives from the alias, is plain text, ends with your name, business, address and the opt-out line; reply "interested" and confirm the alert and the drafted reply; reply "stop" from another test lead and confirm it is suppressed.
   4. **First real campaign:** one city, one category, US only, daily cap 5. Read every draft before approving for the first two weeks.
   5. **Every day:** the Overview's "Needs you" line; bounces and stop requests; anything under unresolved sends.
   6. **If something looks wrong:** the Pause button stops all sending at once; how to resume; where the logs are.

## Interfaces
- **Consumes:** every R0 and R1 package through `internal/app`.
- **Produces:** the end-to-end suite and the go-live runbook.

## Constraints
- **No real email, mailbox, model or map API is contacted.** The suite must pass on CI with no secrets and no network.
- The suite runs in under two minutes; it drives time with the fake clock and never sleeps.
- The runbook contains no real addresses, keys or passwords.

## Ownership
May edit `internal/e2e/**`, `internal/app/**` (only the minimal test seams described in step 1; state them in the PR), `docs/runbooks/go-live-email.md` and the shared registry files.

## Acceptance
- [ ] `TestMainPathFoundToReplied` with the ordered action-log assertion.
- [ ] `TestStopRequestSuppressesAndBlocksFutureContact`.
- [ ] `TestNoBurstAfterSleep` (review focus 1).
- [ ] `TestUnknownSendOutcomeIsNeverRetried` (review focus 1).
- [ ] `TestCountryOffIsNeverEmailed`.
- [ ] `TestRestartBetweenApprovalAndSendSendsOnce`.
- [ ] `TestNoSendBypassesTheGuard`: every message the fake SMTP server received has a confirmed `send_ledger` row.
- [ ] `go test -race ./internal/e2e/...` passes on CI in under two minutes.
- [ ] `docs/runbooks/go-live-email.md` covers the six parts above.
- [ ] The PR lists every wiring fix made and every defect reported as a follow-up.

## References
[PRD §9](../PRD.md#9-releases) · [architecture §9](../architecture.md#9-invariants) · [tasks README review focus](./README.md#review-focus)
