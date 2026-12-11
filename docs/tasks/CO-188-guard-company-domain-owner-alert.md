---
id: CO-188
title: The guard: the company domain never sends, and the owner alert is its own action
milestone: R9
wave: 55
priority: P0
size: L
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-181]
owns: [internal/config/**, cmd/outreach/serve*.go, internal/app/build*.go, internal/safety/guard*.go, internal/safety/ledger*.go, internal/safety/mailbox*.go, internal/safety/fleetserver*.go, internal/safety/companydomain*.go, internal/safety/owneralert*.go, internal/safety/fixture_test.go, internal/mailcheck/sender*.go, internal/pool/preflight*.go, internal/pool/ready*.go, internal/api/connections.go, internal/api/connections_test.go, internal/api/connections_mailbox*.go, web/src/routes/connections/Connections.tsx, web/src/routes/connections/Mailboxes.tsx, web/src/routes/connections/parts.tsx, web/src/routes/connections/types.ts, install.sh, deploy/install_test.go, internal/actionlog/types.go, internal/actionlog/types_test.go, internal/app/services.go, internal/app/services_test.go, internal/api/channels_fixture_test.go]
---

## Context
The owner decided (2026-12-11) that one mail server carries both the company's own mail and a separate outreach domain, and that cold outreach never comes from the company domain. Both domains now live on the server Outreach is pointed at, so a company mailbox would pass the preflight, and adding one to an agent is a single form. Nothing in the code stops it.

Two smaller gaps sit in the same files. The guard knows one owner-only action, `preflight_test`; CO-192 needs a second, for alert emails. And a Gmail-style mailbox on a custom domain gets no DNS check at all (`pool/ready.go`).

## Target
The guard refuses every send from the company domain, knows the action `owner_alert`, and Connections warns about a custom domain without SPF or DMARC (architecture-r9 §8.1, §9.4).

## Change
1. **The company domain.**
   - `config.Load` reads `OUTREACH_COMPANY_DOMAIN` into `config.Config.CompanyDomain`, normalised with `leads.NormalizeDomain`. `serve.go` hands it to every agent through `app.Options.CompanyDomain`, and `wire.go` passes it to the guard with `safety.WithCompanyDomain`. `app.Build` still reads nothing from the environment.
   - `(*safety.Guard).IsCompanyDomain(address string) bool`: true when the address's domain is the company domain or a subdomain of it. False when no company domain is set.
   - `Guard.Authorize` refuses, with the new reason `company_domain`, checked right after `mailbox_not_ready`, any send whose mailbox address is at the company domain. This holds for every action: `first_contact`, `follow_up`, `reply`, `preflight_test` and `owner_alert`. There is no retry time.
   - Adding such a mailbox answers 422 with a field error on `address`: "This is your company's domain. Outreach never sends from it. Use a mailbox on a separate outreach domain."
   - The Connections screen shows the company domain, read-only, with one sentence saying what it does.
   - `sh install.sh --company-domain <name>` writes it to `.env`. Passing it through in `docker-compose.yml` belongs to CO-193.
   - Only a mailbox's address is checked. The mail server's own name may be under the company domain.
2. **The action `owner_alert`.** It follows `preflight_test` everywhere that action is special today (`guard.go`, `ledger.go`, `mailbox.go`, `fleetserver.go`, `mailboxpreflight.go`), with these rules:
   - only to an address that belongs to no lead and is not on the do-not-contact list (refused as `preflight_to_lead` is today);
   - outside the caps, the ramps, the gap, the working hours and the country rule, and not named to the registry, so it is not counted in the day's 20;
   - at most one an hour for the agent;
   - no `send_ledger` row. `Begin` records the new action type `alert.emailed`, and `Confirm` and `Fail` record the outcome;
   - unlike a preflight test, it needs a mailbox that is Ready, and a paused mailbox still sends nothing.
   This task builds the guard's side and its tests. CO-192 builds the job and the sender.
3. **A custom domain without SPF or DMARC.** `mailcheck.Checker.Sender(ctx, domain) (spf, dmarc bool, err error)` reads whether the two records exist. For a `gmail` or `other` mailbox whose domain is not a free-mail provider, the check runs when the mailbox is added and when the owner presses the existing check button; its result is kept in `mail_domains.result_json`. Connections shows a warning naming the missing record. It is a warning: `Ready` does not change.

## Interfaces
- **Produces:** `config.Config.CompanyDomain`, `app.Options.CompanyDomain`, `safety.WithCompanyDomain`, `(*safety.Guard).IsCompanyDomain`, the guard reason `company_domain`, the email action `owner_alert`, the action type `alert.emailed`, `mailcheck.Checker.Sender`.
- **Consumes:** `leads.NormalizeDomain`, `mailcheck.Resolver`, `pool.Service`.
- CO-190 owns `internal/safety/caps*.go` and `internal/safety/fleet.go`. Don't change the server's limit here.

## Constraints
- No invariant is weakened. Every send, the owner alert included, goes through `Authorize` → `Begin` → `Send` → `Confirm` or `Fail` (invariant 1).
- The company domain is fixed at install. No route, screen or setting changes it, and no response shows more than the domain itself.
- Unset, nothing changes: every existing guard test passes untouched.
- A paused mailbox sends nothing, an owner alert included (invariant 16).
- `internal/safety/fixture_test.go` is yours; later tasks add helpers in their own test files.
- Screens: screenshots at 1440 px (light and dark) and 390 px of Connections with the company domain shown, the refusal, and the DNS warning.
- No migration: `mail_domains` already has `result_json`.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestGuardRefusesEverySendFromTheCompanyDomain`: a table over the five actions, for the domain and for a subdomain.
- [ ] `TestGuardAllowsTheOutreachDomainWithACompanyDomainSet`.
- [ ] `TestGuardWithNoCompanyDomainRefusesNothingNew`.
- [ ] `TestAMailServerNamedUnderTheCompanyDomainIsAllowed`.
- [ ] `TestAddingAMailboxAtTheCompanyDomainAnswers422`, and a cross-agent test for the route.
- [ ] `TestOwnerAlertIsRefusedToALeadsAddress` and `TestOwnerAlertIsRefusedToASuppressedAddress`.
- [ ] `TestOwnerAlertIsOutsideTheCapsAndWritesNoLedgerRow`.
- [ ] `TestOwnerAlertIsAtMostOneAnHour`.
- [ ] `TestOwnerAlertFromAPausedOrUnreadyMailboxIsRefused`.
- [ ] `TestSenderReportsMissingSPFAndDMARC`, and `TestTheDNSWarningDoesNotBlockTheMailbox`.
- [ ] `TestInstallWritesTheCompanyDomain` in `deploy/install_test.go`.
- [ ] `make verify` is green.

## References
architecture-r9 §2 (decisions 2 and 9), §4, §8.1, §9.4, §12 (R9-3) · architecture §9 (invariant 1) · architecture-fleet §13.3 (preflight)
