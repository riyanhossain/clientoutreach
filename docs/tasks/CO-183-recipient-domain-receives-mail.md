---
id: CO-183
title: A first email goes only to a domain that receives mail
milestone: R9
wave: 56
priority: P0
size: L
area: campaign
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-182, CO-187]
owns: [internal/store/migrations/0008_recipient_domains.sql, internal/store/schema_test.go, internal/mailcheck/receives*.go, internal/campaign/**, internal/drafting/drafting*.go, internal/e2e/harness_test.go, internal/e2e/fleet_harness_test.go, internal/e2e/webapp_harness_test.go, internal/e2e/strategy_harness_test.go, internal/e2e/improve_harness_test.go, internal/e2e/pool_harness_test.go]
---

## Context
Nothing checks that a recipient's domain can receive mail. `campaign.eligible` (`internal/campaign/jobs.go`) asks only whether the lead has an email identity that is not on the do-not-contact list. A lead whose domain has lapsed is a certain bounce, and bounces are what get a new sending address listed.

## Target
A DNS check at enrolment, cached per domain, and one function, `campaign.Service.Contactable`, that says which of a lead's addresses a first email may go to and, when there are none, why (architecture-r9 §6.2).

## Change
1. **Migration `0008`:** the table `recipient_domains` (`domain` TEXT PRIMARY KEY, `receives_mail` INTEGER, `checked_at` INTEGER), `STRICT`. Update `schema_test.go`. This is R9's first migration; CO-187's copy-before-migration lands a wave earlier.
2. **`mailcheck.Checker.Receives(ctx, domain) (bool, error)`,** from DNS alone, through the existing `Resolver`:
   - true when the domain has at least one usable MX record;
   - with no MX record at all, true when it has an address record, which is the fallback SMTP itself uses;
   - false for a null MX (a single record naming `.`) and for a domain that does not exist;
   - an error for a timeout or a server failure, which means "not known yet".
   First confirm, from Go's current `net` documentation, how `LookupMX` returns a null MX and a missing domain, and say so in the PR.
3. **The cache.** A yes is kept 30 days and a no 7 days. A lookup that failed stores nothing. Free-mail domains are not looked up: they receive mail.
4. **`campaign.Service.Contactable(ctx, leadID) (addresses []string, reason string, err error)`.** The addresses are the lead's email identities that are attended (`leads.IsUnattended`, also for rows stored before R9), at a domain that receives mail, and not on the do-not-contact list. With none, `reason` is the first that applies of `do_not_contact`, `no_address`, `unattended_address`, `no_mail_server`, `not_checked`. It reads the database and never the network.
5. **The enrol job** (`campaign.enroll`, hourly) looks up the domains of its candidates that have no fresh answer, at most 50 a run, then enrols only contactable leads. A lead whose lookup failed waits for the next run.
6. **Drafting** writes only to an address `Contactable` returned (`drafting.recipient`). With none left, it stops as it does today for a lead with no address.
7. **Wiring:** `campaign.WithRecipientCheck(c *mailcheck.Checker)`, set in `wire.go` from the resolver `app.Options` already carries.
8. **The end-to-end harnesses** build their agents without a resolver today (only the pool harness sets one), so this change would send their lead domains to real DNS. Give each harness in `owns` a fake resolver that answers for its fixture domains. Change nothing else in them.

## Interfaces
- **Consumes:** `leads.IsUnattended` (CO-182), `mailcheck.Resolver`, `safety.Guard.Suppressed`.
- **Produces:** `campaign.Service.Contactable` and its five reasons, which CO-191 and CO-198 show; `mailcheck.Checker.Receives`; `campaign.WithRecipientCheck`.

## Constraints
- No connection is ever opened to a recipient's mail server. This is a DNS read only: no SMTP probing and no catch-all probing (anti-goal).
- The safety guard does no DNS. Follow-ups and replies are not checked again.
- `internal/store/schema_test.go` and the harness files pass to CO-197 after this task merges. Keep your changes to them small.
- A merged migration is never edited.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestReceivesWithAnMXRecord`, `TestReceivesFallsBackToAnAddressRecord`, `TestNullMXReceivesNothing`, `TestMissingDomainReceivesNothing`, `TestLookupTimeoutIsNotAnAnswer`.
- [ ] `TestContactableGivesTheFirstReasonThatApplies`: a table over the five reasons.
- [ ] `TestEnrolSkipsALeadWhoseDomainHasNoMailServer`.
- [ ] `TestALeadWhoseLookupTimedOutIsEnrolledByALaterRun`: nothing is stored for the failed lookup.
- [ ] `TestEnrolLooksUpAtMostFiftyDomainsARun`.
- [ ] `TestADomainsAnswerIsReusedForThirtyDaysOrSeven`.
- [ ] `TestFreeMailDomainsAreNotLookedUp`.
- [ ] `TestDraftingNeverWritesToARefusedAddress`.
- [ ] `TestSchemaMatchesArchitecture` passes with `recipient_domains`.
- [ ] The existing end-to-end tests pass with no real DNS lookup.
- [ ] `make verify` is green.

## References
architecture-r9 §6.2, §10, §12 (R9-1) · audit P0-1 · RFC 5321 §5.1 (the address fallback) · RFC 7505 (null MX)
