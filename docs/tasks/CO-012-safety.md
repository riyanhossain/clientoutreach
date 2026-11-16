---
id: CO-012
title: Safety guard
milestone: R1
wave: 4
priority: P0
size: L
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-004, CO-007, CO-011]
owns: [internal/safety/**]
---

## Context
Every outbound message passes through this one guard. It is what keeps the bot from contacting someone who opted out, sending twice, exceeding the daily caps, or emailing a country where it is not allowed ([PRD §6.5](../PRD.md#65-safety-rules-enforced-in-code)). A bug here reaches real people and cannot be recalled. Read [architecture §9](../architecture.md#9-invariants) (invariants 1 to 3), [§3.1 `safety`](../architecture.md#31-exported-interfaces), and review focus 1 and 2 in the [tasks README](./README.md#review-focus).

## Target
`internal/safety/guard.go`, `internal/safety/suppress.go`, `internal/safety/caps.go`, `internal/safety/ledger.go`, `internal/safety/pacing.go`, `internal/safety/channelstate.go`.

## Change
1. **`Authorize`** checks in this order and returns the first failure as `Decision{Allowed: false, Reason: …}`. Every refusal records `send.blocked` with the reason.

   | # | Check | Reason | `RetryAt` |
   |---|---|---|---|
   | 1 | `paused` setting is true | `paused` | — |
   | 2 | the channel's state is `stopped` or `disabled` | `channel_stopped` | — |
   | 3 | `Suppressed` returns `exact` | `suppressed` | — |
   | 4 | `Suppressed` returns `possible`; also raise a `needs_review` alert | `suppressed_possible` | — |
   | 5 | email only: the lead's country is empty or not in `countries` | `country_unknown` | — |
   | 6 | email only: the country's mode forbids it (rule 2 below) | `country_mode` | — |
   | 7 | today's count for channel/action has reached the cap (rule 3) | `cap_reached` | start of the next working window |
   | 8 | now is outside working hours | `outside_hours` | start of the next working window |

2. **Country modes for email.** `off` blocks. `on` allows. `published_only` allows only when the identity for `To` has `published = 1`. `companies_only` allows only when the lead's kind is `business`, the address is at the business's own domain (not free-mail), and its local part is a role address: `info`, `contact`, `hello`, `office`, `sales`, `admin`, `support`, `enquiries`, `inquiries`, `mail`, `team`. (This last rule is the plan author's conservative reading; CO-025 may refine it.)
3. **Caps.** Today's count is the number of `send_ledger` rows for the channel and action whose `intent_at` falls in the owner's local day and that are not failed. The cap is `settings.CapFor`, except `email/first_contact`, which follows the ramp: before `ramp_started_at` is set, `StartPerDay`; after, a straight line from `StartPerDay` to `EndPerDay` across `Days` days, then `EndPerDay`. (Amended 2026-11-16, CO-029: `email/first_contact` is the lower of that ramp value and `settings.CapFor`, so a cap the owner sets always binds.)
4. **Ledger.**
   - `Begin` inserts the intent row and records `send.attempted`. If a row for the message exists and is confirmed or unresolved, return `ErrAlreadySent`. If it exists and is failed, reuse it: clear `failed_at`, set a new `intent_at`.
   - `Confirm` sets `confirmed_at` and `external_id`, records `send.succeeded`, updates the channel's `last_success_at`, and sets `ramp_started_at` if it is unset.
   - `Fail` sets `failed_at` and the reason, records `send.failed`.
   - `Unresolved` returns intent rows older than 2 minutes with neither `confirmed_at` nor `failed_at`.
5. **Suppression.**
   - `Suppress` normalises the value, is idempotent, and records `suppression.added`. Kind `domain` with a free-mail domain returns `ErrFreeMailDomain`.
   - `Suppressed(leadID, to)` returns `exact` when: the lead's stage is `do_not_contact`; a `lead` suppression names it; an `email` suppression equals `to`; or a `domain` suppression equals the domain of `to`. It returns `possible` when: the lead's own website domain is suppressed but `to` is at another domain; or another lead with the same name (case-insensitive) and country is suppressed. Otherwise `none`.
6. **Pacing.** `NextSlot` returns when the next send for this channel and action may go: no earlier than the last send plus a gap. The gap is the remaining working time today divided by the remaining cap, multiplied by a random factor between 0.6 and 1.4, and never under 90 seconds. Outside working hours, or with no cap left, it returns a time in the next working window. The random source is injectable (`WithRand`).
7. **Channel state.** `StopChannel` sets the state to `stopped` with the reason, records `channel.stopped` and raises a `channel_stopped` alert. `ResumeChannel` sets `ok` and records `channel.resumed`. `ChannelState` returns the row, or `disabled` when there is none.

## Interfaces
- **Consumes:** `settings.Store`, `leads` (read-only SQL on `leads` and `lead_identities`, `leads.IsFreeMail`, `leads.NormalizeEmail`), `notify.Notifier`, `actionlog.Log`, `clock.Clock`; the `suppressions`, `send_ledger` and `channel_state` tables.
- **Produces:** everything under `// safety` in architecture §3.1, plus `safety.LedgerEntry`, `safety.State`, `safety.ErrFreeMailDomain`, `safety.WithRand`.

## Constraints
- There is no method to delete a suppression or to bypass a check. Do not add one.
- "Today" and working hours use the `working_hours` timezone and must behave across a daylight-saving change.
- Every branch in this package is tested; an untested branch is a blocker.

## Ownership
May edit `internal/safety/**`.

## Acceptance
- [ ] `TestAuthorizeOrderOfChecks`: one table test, one row per reason in the table above, each asserting the reason and a `send.blocked` action.
- [ ] `TestSuppressedEmailBlocksEveryChannel`.
- [ ] `TestSuppressedDomainBlocksOtherAddressesAtThatDomain`.
- [ ] `TestFreeMailDomainCannotBeSuppressed` (review focus 2).
- [ ] `TestPossibleMatchBlocksAndAlerts`.
- [ ] `TestCountryModes`: `off`, `on`, `published_only` with a published and an unpublished identity, `companies_only` with `info@` at the own domain, a personal address, and a free-mail address; unknown country.
- [ ] `TestRampCap`: day 0 → 5, day 10 → between 5 and 20, day 21 and later → 20; unset ramp start → 5.
- [ ] `TestCapCountsUnresolvedButNotFailed`.
- [ ] `TestBeginTwiceReturnsErrAlreadySent`; `TestBeginAfterFailReusesRow`; `TestConfirmSetsRampStartOnce`.
- [ ] `TestUnresolvedListsOnlyOldOpenIntents` (review focus 1).
- [ ] `TestNextSlotSpreadsAndNeverUnderNinetySeconds` with a seeded random source; `TestNextSlotOutsideHoursIsNextWindow`.
- [ ] `TestLocalDayAcrossDaylightSavingChange`.
- [ ] `TestStopChannelBlocksAndAlerts`.

## References
[PRD §6.5, §5.8](../PRD.md#65-safety-rules-enforced-in-code) · [architecture §9](../architecture.md#9-invariants)
