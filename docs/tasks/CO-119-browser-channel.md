---
id: CO-119
title: A bot's browser channel
milestone: R6
wave: 37
priority: P0
size: M
area: browser
difficulty: D4
profile: agy-neon-xhigh
reviewers: []
depends_on: [CO-112]
owns: [internal/channel/browser/**, internal/fleetclient/client.go, internal/fleetclient/client_test.go]
---

## Context
A bot reaches its environment only through the fleet (R6-1). Its browser channel is a `channel.Sender` and `channel.Fetcher` like email's, but each send is a lease, one action and a release, all calls to the fleet. Whether a failure means "not sent" or "outcome unknown" decides between a safe retry and a duplicate message to a person (invariant 2), so it must be exact. Names and rules: architecture-fleet §16.4, §16.5, §16.7 and §16.8.

## Change
1. **`fleetclient` methods** (§16.8), on the paths in §16.5:
   - `Lease`, `Release`, `Act`, `Read` and `Accounts`;
   - a 409 body decodes into `*Refusal`, and a 404 is `ErrNoEnvironment`;
   - `ErrUnauthorized` and `ErrUnreachable` keep their meaning;
   - the client fills `Slot` itself, and logs no handle, target or text.
2. **Package `channel/browser`**, built with `New(network, fleet)`:
   - **`Name`** is the network.
   - **`Health`** reads `Accounts`: `ok` while the account is live, `stopped` with a plain reason when it is stopped, and `disabled` otherwise. When the fleet can't be reached it is `stopped`.
   - **`Send`** leases, acts (`Action`, `Handle`, `Target` from `Outbound.To`, `Text` from `Outbound.Body`, `MessageID`) and releases. A `lease_held` refusal is `ErrBusy`, which wraps `channel.ErrNotSent` and keeps the `*Refusal` with its `RetryAt`. Any other 409 wraps `channel.ErrNotSent`. A 502, a timeout or no answer is an unknown outcome and never `channel.ErrNotSent`.
   - **`Fetch(since)`** leases, reads `inbox` and releases, mapping each item to `channel.Inbound`: `From` is the handle, `Signal` comes from the item's kind, and `FromSelf` becomes `FromOwner`.
   - **`Search(phrase)`** leases, reads `search` and releases.
3. **Release follows every outcome,** errors included. A release that fails is logged at Warn with no content and doesn't change the result: the lease ends on its own.

## Interfaces
- **Consumes:** `fleetclient.Lease`, `Act`, `ActResult`, `Read`, `ReadItem`, `Account` and `Refusal` (CO-112); `channel.Outbound.Action` and `Handle`, `channel.Inbound.Signal`, `channel.ErrNotSent` (CO-112); the existing `fleetclient.Client`.
- **Produces:** `fleetclient.(*Client)`'s `Lease`, `Release`, `Act`, `Read` and `Accounts`, and `fleetclient.ErrNoEnvironment`; package `channel/browser` (`Fleet`, `New`, `Channel` with `Name`, `Health`, `Send`, `Fetch` and `Search`, and `ErrBusy`).

## Constraints
- Tests use an `httptest` fake fleet; untested branches in `channel/...` are blockers.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSendLeasesActsAndReleases`
- [ ] `TestBusyEnvironmentIsNotSentWithRetryAt`
- [ ] `TestRefusalIsNotSent` (every 409 reason)
- [ ] `TestNoAnswerIsAnUnknownOutcome` (502, timeout, connection refused)
- [ ] `TestReleaseFollowsEveryOutcome`
- [ ] `TestFetchMapsInboxItems` (message, comment reply, accepted request, the account's own message)
- [ ] `TestHealthFollowsTheAccount`
- [ ] `TestNoEnvironmentIsDisabled`
- [ ] `make verify` is green.

## References
architecture §3.1 and §9 · architecture-fleet §6 and §16.4–§16.8
