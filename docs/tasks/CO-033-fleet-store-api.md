---
id: CO-033
title: Fleet store, shared lists and internal API
milestone: R2
wave: 9
priority: P0
size: L
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-026]
owns: [internal/fleet/*.go, internal/fleet/migrations/**, internal/fleet/api/**, internal/fleetclient/**]
---

## Context
Two rules must hold across every bot: someone who asked one bot to stop is never contacted by another, and one person is worked by one bot at a time ([PRD-v2 §6.3](../PRD-v2.md#63-what-belongs-to-a-bot-and-what-is-shared)). The fleet service holds both lists and answers every bot's question before it sends. A mistake here contacts someone who opted out. Read [architecture-fleet §4, §5 and §6](../architecture-fleet.md#4-packages) and invariants 9 and 10.

## Target
`internal/fleetclient/`, `internal/fleet/` (store and migrations), `internal/fleet/api/`.

## Change
1. **`fleetclient`.** The shared types in architecture-fleet §4.1 and §7, exactly, and the client: JSON over HTTP with the bearer token, a 5-second timeout. Any transport error, timeout or 5xx is wrapped as `ErrUnreachable`. A 401 is a distinct error. The client never retries; callers decide.
2. **`fleet.Open`.** Opens `fleet.db` with the same pragmas and migration runner approach as `internal/store` (copy the pattern, not the package's schema). Migration 1 creates the tables in architecture-fleet §5 with their constraints and the no-update, no-delete triggers on `suppressions`.
3. **Bot register.** `Bots`, `Bot`, `FreeSlot`, `SaveBot`, `ArchiveBot`. Slots are 1 to 5; `Container` is `bot-<slot>` and `Port` is `7800 + slot`, set by `SaveBot`, never by the caller. A sixth bot is refused. Archiving frees the slot and keeps the row's history in `events`.
4. **`Suppress`.** Normalises with `leads.NormalizeEmail` / `leads.NormalizeDomain`, refuses a free-mail domain (`leads.IsFreeMail`) with `ErrFreeMailDomain`, is idempotent, and records `suppression.added` without the value.
5. **`Check`** and **`Claim`** implement the rules in architecture-fleet §6 exactly. The 30 days are measured from `last_at` with the injected clock. `Check` writes nothing except a `send.refused` event when it refuses.
6. **`fleet/api`.** `api.New(store, token) http.Handler` serving the three calls in §6. Bodies over 64 KB are refused. Every refusal and every claim is one transaction.
7. **Samples and events.** `AddSamples`, `Samples`, `PruneSamples`, `RecordEvent`, as in §4.1.

## Interfaces
- **Consumes:** `leads.NormalizeEmail`, `leads.NormalizeDomain`, `leads.IsFreeMail`, `clock.Clock`.
- **Produces:** everything under `// fleetclient` and `// fleet` in architecture-fleet §4.1, `fleet.ErrFreeMailDomain`, `fleet.ErrNoFreeSlot`, `api.New`.

## Constraints
- No method deletes or edits a shared do-not-contact entry, and `replied` never returns to false.
- The fleet never stores a lead's name; `CheckRequest.Name` is accepted and ignored in this release.
- This package does not import any instance package that opens the instance database.
- Every branch of `Check` and `Claim` is tested; an untested branch is a blocker.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestFleetSchemaMatchesArchitecture`; `TestSuppressionsCannotBeChangedOrDeleted`.
- [ ] `TestSaveBotAssignsContainerAndPort`; `TestSixthBotIsRefused`; `TestArchiveFreesSlot`.
- [ ] `TestSuppressIsIdempotentAndNormalises`; `TestFreeMailDomainIsRefused`.
- [ ] `TestCheckRules`: one table test covering a suppressed address, a suppressed business domain, a free-mail address whose domain must not match, held by another slot within 30 days, held and replied after 90 days, held by the same slot, released after 31 days without a reply, and never seen.
- [ ] `TestClaimRules`: first claim wins; the holder refreshes `last_at`; another slot is refused within 30 days and takes over after; `replied` is permanent.
- [ ] `TestConcurrentClaimsHaveOneWinner`: 20 goroutines from two slots claim one address.
- [ ] `TestAPIRequiresToken`; `TestAPICheckSuppressClaimRoundTrip` through `fleetclient` against `httptest`.
- [ ] `TestClientWrapsTransportErrorsAsUnreachable` (refused connection, timeout, 503).
- [ ] `TestEventsNeverContainAddresses`.

## References
[architecture-fleet §4–§6, §10](../architecture-fleet.md#4-packages) · [PRD-v2 §6.3](../PRD-v2.md#63-what-belongs-to-a-bot-and-what-is-shared)
