---
id: CO-125
title: Environments on the fleet's screens
milestone: R6
wave: 39
priority: P0
size: L
area: web
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-113, CO-120, CO-121]
owns: [internal/fleet/web/**, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go, internal/fleet/app/poller.go, internal/fleet/app/poller_test.go]
---

## Context
The owner creates environments, chooses which bots use each, adds networks, and moves each account from signed out to live, all on the fleet's screens, since the fleet holds environments (PRD-v2 §11.3 and §13). **Platform terms (an owner decision):** adding a network records the owner's acceptance that its terms forbid automated use and the account may be restricted or banned (R6-10). The screen must say so plainly and refuse without it. Names and rules: architecture-fleet §11, §13.2 and §16.3 to §16.9.

## Change
1. **The routes in §16.9**, except the remote view (CO-128), built to `environments.html`, `environment.html` and `fleet-bot.html`. `fleetweb.App` gains the CO-121 methods these screens use.
2. **The browser a bot uses** (`POST /bots/{slot}/environment`): its own, which creates an environment named after the bot; another bot's; or none.
3. **Adding a network:** the terms statement as designed, and the "I accept" box required on the server, not only in the page.
4. **Per account:** "Sign in" links to `/environments/{slot}/view`; "I've signed in" runs `CheckSignIn`; "Go live" is offered only from reading only. A stopped account shows its reason in plain words and the steps back.
5. **Resources and work:** each bot's row and page show its own container plus its environment's container, and a shared environment once, marked shared (PRD-v2 §13.2). Today's work shows `Summary.SocialToday`.
6. **Needs you** lists every stopped account in an environment that a bot uses.
7. **Register LinkedIn:** `cmd/outreach/fleet.go` passes `linkedin.New()` in `Config.Networks`.

## Interfaces
- **Consumes:** `(*fleetapp.App)`'s `Environments`, `CreateEnvironment`, `ArchiveEnvironment`, `UseEnvironment`, `AddAccount`, `CheckSignIn`, `GoLive` and `Networks`, and `EnvironmentState` (CO-121); `linkedin.New` (CO-120); `Summary.SocialToday` (CO-112); the designs (CO-113); `Snapshot`, the sampler's samples, `web.Gate`.
- **Produces:** the fleet's environment screens and routes, and the LinkedIn registration.

## Constraints
- Plain words: no container names, ports, handles or file paths on screen.
- Every `POST` passes the origin check, and every screen passes `web.Gate` (invariant 14).
- Screens are proved by screenshots in light and dark.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestEnvironmentsScreenShowsStatesAndTurns`
- [ ] `TestAddAccountRefusedWithoutTheBox`
- [ ] `TestSignInCheckAndGoLiveButtons`, Go live absent unless reading only.
- [ ] `TestBotChoosesItsBrowser` (own, shared, none)
- [ ] `TestSharedEnvironmentResourcesShownOnce`
- [ ] `TestNeedsYouListsAStoppedAccount`
- [ ] `TestFleetRegistersLinkedIn`
- [ ] Screenshots in light and dark, beside the design.
- [ ] `make verify` is green.

## References
PRD-v2 §11.3 and §13 · architecture-fleet §11 and §16.3–§16.10
