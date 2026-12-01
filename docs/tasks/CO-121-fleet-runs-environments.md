---
id: CO-121
title: The fleet runs environments and serves the browser API
milestone: R6
wave: 38
priority: P0
size: L
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-111, CO-114, CO-115, CO-116, CO-117, CO-143]
owns: [internal/fleet/app/browser*.go, internal/fleet/app/environments*.go, internal/fleet/app/app.go, internal/fleet/app/app_test.go, internal/fleet/app/export_test.go, internal/fleet/api/**, internal/fleet/accounts.go, internal/fleet/accounts_test.go, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go]
---

## Context
This task joins R6's fleet-side pieces into one service: environments and their containers, accounts and their states, the lease, the driver and the shared caps. It serves bots the browser API, so every action and read runs one at a time under its holder's lease (R6-2). It stops an account on any challenge (R6-4), and passes each bot only its own people (R6-3). Owner decision: an account exists only after the owner accepted the network's terms (R6-10). Names and rules: architecture-fleet §16.2 to §16.5 and §16.8.

## Change
1. **`Config.Networks` and `Config.Dialer`** (nil means `browser.NewDialer`), and one `lease.Manager`.
2. **Environments:**
   - `CreateEnvironment` takes the free slot, saves the environment, and starts `browser-N` through the Docker client.
   - `ArchiveEnvironment` returns `ErrInUse` while a bot uses the environment, and otherwise stops its container.
   - `UseEnvironment` checks both slots before setting the link.
   - `Environments` returns `EnvironmentState`.
   - `Prepare` also stops the browser containers of empty environment slots.
3. **Accounts:**
   - `AddAccount` accepts known networks only, and only with the terms accepted.
   - `CheckSignIn` runs under the owner's hold: a fresh tab with the network's hosts, its home page, `SignedIn`; it moves `signed_out` or `stopped` to `read_only`.
   - `GoLive` moves `read_only` to `live`.
   - `OpenView` returns the owner's hold for CO-128.
   - `Networks` lists the names of `Config.Networks`.
4. **The browser API** in `fleet/api`, on §16.5's routes, with the token and slot rules of §6: 403 for another slot's body, 404 when the bot uses no environment.
   - **Lease and release** go through the manager, and record `lease.granted` and `lease.released`.
   - **Act** runs §16.5's steps 1 to 5 in order: the lease and the account, the fleet's own `Check` for `Act.Handle`, `BeginAct` (once per message, and the shared cap), then the network's `Act` under `Do` in a fresh tab, then `EndAct`. It records `browser.acted`.
   - **Read** checks the lease and the account (`read_only` or `live`), then `CountRead`, then the network's `Read` in a fresh tab. Inbox items go to the caller only when `Holder("handle", item's handle)` is the caller's slot.
   - **A stop** sets the account `stopped` with its reason, recording `account.stopped`, before the answer goes back.
   - **Accounts** returns the bot's environment's accounts, with `Shared` set when another active bot uses it.
5. **`API()`** serves the new routes, keeping CO-115's refusal of browser addresses.

## Interfaces
- **Consumes:** CO-111's store methods, `AccountCap`, `ReadLimit` and `Holder`; `lease.Manager` (CO-114); CO-115's compose names and `IsBrowserAddr`; `browser.Dialer`, `Network`, `StopError` and `ErrNotSent` (CO-116); `Store.Check` with handles and accounts (CO-117); the `fleetclient` shapes (CO-112); `docker.Client`.
- **Produces:** `fleetapp.Config.Networks`, `Config.Dialer`; `EnvironmentState`; `(*App)`'s `Environments`, `CreateEnvironment`, `ArchiveEnvironment`, `UseEnvironment`, `AddAccount`, `CheckSignIn`, `GoLive`, `OpenView` and `Networks`; the `/api/v1/browser/` routes; the lease and act events.

## Constraints
- Nothing logs a target, text, handle, address or page. Event details carry slots, the network, the action, the reason and the outcome only.
- No browser call runs inside a store transaction.
- An operation never starts outside its lease, and a refused inbox item is dropped silently.
- Every existing fleet test passes unchanged.
- Never contact a real person or a live account; tests use in-process fakes (`browsertest`, the fake Docker engine).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestCreateEnvironmentStartsItsContainer`, `TestArchiveRefusedWhileInUse`, `TestPrepareStopsEmptyBrowserSlots`
- [ ] `TestAddAccountNeedsTheTerms`
- [ ] `TestSignInCheckMovesToReadOnly`, `TestGoLiveOnlyFromReadOnly`
- [ ] `TestActOutsideTheLeaseIsRefused`
- [ ] `TestActRefusedForASuppressedOrHeldPerson`
- [ ] `TestActIsOncePerMessage`
- [ ] `TestSharedCapRefusesTheNextAct`, for two bots on one environment.
- [ ] `TestChallengeStopsTheAccountForEveryBot`
- [ ] `TestInboxGivesEachBotOnlyItsPeople`, the owner's own conversations reaching no bot.
- [ ] `TestBotWithoutAnEnvironmentGets404`, `TestAnotherSlotsBodyIs403`
- [ ] `TestOwnerHoldRefusesBots`
- [ ] `make verify` is green.

## References
PRD-v2 §11.2, §11.3 and §16 · architecture-fleet §6, §10 and §16.2–§16.10
