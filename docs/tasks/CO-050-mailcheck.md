---
id: CO-050
title: DNS preflight and blocklist lookups
milestone: R3
wave: 18
priority: P0
size: M
area: email
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-048]
owns: [internal/mailcheck/**]
---

## Context
A mailbox on the owner's own server may not send until its domain's DNS records are right (PRD-v2 §9.2), and the server's address is looked up on public blocklists once a day (§9.3). This task builds the read-only checks. Names and rules: architecture-fleet §13.

## Change
1. **Check the current documentation first**: for each blocklist you consider, its terms (free use for this purpose, no key, no commercial restriction), whether it still answers, and how it signals a refused or rate-limited query. Pick only lists that qualify; name them, with links, in the PR. If none qualify, `Blocklists` reports that no list is available.
2. **`mailcheck.New(r Resolver)`**: `Resolver` is the small interface over DNS the checks need, with `net.Resolver` in production and a fake in tests.
3. **`Domain(ctx, domain, selector, srv)`** reports each record separately: MX present; SPF authorising `srv.IPv4`; DKIM at `<selector>._domainkey` with a public key; DMARC at `_dmarc`; and a PTR for `srv.IPv4` whose name resolves back to it. Each failure is named in plain words.
4. **`Blocklists(ctx, ipv4)`** returns one result per list: `listed`, `clean` or `unknown`. A refused-query answer (for example `127.255.255.x`), a timeout or an error is `unknown`, never `listed`.
5. Every lookup has a short timeout, and a whole call is bounded.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Reads only: nothing is sent and nothing is registered anywhere.
- No paid list and no key.
- Tests never touch the network.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestDomainPassesWithAllRecords`
- [ ] `TestEachMissingRecordIsNamed`
- [ ] `TestPTRMustResolveBack`
- [ ] `TestListedAndClean`
- [ ] `TestRefusedOrTimedOutAnswerIsUnknown`
- [ ] `TestLookupsAreBounded`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
