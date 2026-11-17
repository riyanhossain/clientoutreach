---
id: CO-117
title: The shared lists take handles, and the fleet's check knows accounts
milestone: R6
wave: 37
priority: P0
size: M
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-111, CO-112]
owns: [internal/fleet/contacts.go, internal/fleet/contacts_test.go, internal/fleet/suppress.go, internal/fleet/suppress_test.go, internal/fleet/accountcheck*.go]
---

## Context
A stop request to one bot stops every bot, and the first bot to contact a person holds them (PRD-v2 §6.3). On LinkedIn a person is a handle, not an address. Bots that share an account also share its state and its caps (R6-7). The fleet answers for all of this before every send (invariant 9), and again at the moment of each action (CO-121). Names and rules: architecture-fleet §6 and §16.5.

## Change
1. **`Suppress`** accepts kind `handle`, normalised to lower case without a leading `@`.
2. **`Check`**, when `CheckRequest.Channel` names a browser network, takes `To` as the person's handle and answers, in order:
   1. `suppressed` by handle;
   2. `held` by handle for another slot, with §6's 30-day and replied rules;
   3. `account_stopped`, `account_not_live` and `account_cap`, from the calling bot's environment (`EnvironmentOf`), its account for the network, `AccountCap`, and today's acts.

   Email's check is unchanged, and the mail-server rules (§13.4) are skipped for browser networks.
3. **`Claim`** with `Channel` and `Handle` claims kind `handle`, with the same holder rules. `Email` may then be empty.
4. The internal API passes these through. If a handler checks kinds itself, `ask` the coordinator before changing it.

## Interfaces
- **Consumes:** CO-111's `accounts` and `browser_acts` tables, `EnvironmentOf`, `Accounts`, `AccountCap` and the `handle` kind; `CheckRequest.Channel`, `Claim.Channel`, `Claim.Handle` and the new reasons (CO-112).
- **Produces:** the fleet's answers `account_stopped`, `account_not_live` and `account_cap`, and suppressions and holds by `handle`.

## Constraints
- Email behaves exactly as before; every existing fleet test passes unchanged.
- Shared lists only grow (invariant 10). No event detail holds a handle.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestHandleSuppressionBlocksEveryBot`
- [ ] `TestFirstBotHoldsAHandle`, with the 30-day and replied rules.
- [ ] `TestCheckRefusesAStoppedAccount`
- [ ] `TestCheckRefusesAnAccountNotLive` (table: no environment, no account, signed out, read only)
- [ ] `TestCheckRefusesAtTheSharedCap`, for two bots on one environment.
- [ ] `TestEmailCheckUnchanged`
- [ ] `make verify` is green.

## References
PRD-v2 §6.3 and §11.3 · architecture-fleet §6, §9, §10 and §16.5
