---
id: CO-194
title: The go-live runbook for R8, and company mail beside outreach mail
milestone: R9
wave: 59
priority: P0
size: M
area: docs
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-187, CO-188, CO-190, CO-192, CO-193, CO-196, CO-198, CO-199]
owns: [docs/runbooks/go-live-email.md, docs/runbooks/mail-server.md, docs/guide/install.md]
---

## Context
`docs/runbooks/go-live-email.md` still describes version 1: `secrets.env`, launchd and `http://127.0.0.1:7878`. The owner has not sent a real email yet and will follow this runbook to do it. `docs/runbooks/mail-server.md` describes a server used only for outreach, with a ramp to 300 a day; the owner decided on one server for company mail and outreach mail, with a ceiling of 20 a day.

## Target
The two runbooks and the install guide, true for R9 (architecture-r9 §5, §11).

## Change
1. **Rewrite `go-live-email.md` for R8 and R9.** Every step is done in the web app or in a provider's own web page. In order:
   1. The time zone: working hours default to "Local", which on a server is the container's zone. Set the zone by name and check the hours.
   2. The company domain is set on the install, and Connections shows it.
   3. DNS for each sending domain, checked by the preflight.
   4. The mail server's own limit of 3 messages a minute (below).
   5. Sign-ups, all free: Google Postmaster Tools, Microsoft SNDS, Yahoo's complaint feedback loop. Say what each shows, and that at 20 a day a chart may stay empty.
   6. A manual lookup of the server's address at Spamhaus, weekly for the first month.
   7. A backup exists, and how to copy one off the server and restore it.
   8. The cost field: after the first model call, Costs shows a cost, not "cost unknown".
   9. The alert address is set, and a test alert arrives.
   10. "Send without my review" is off. Say what it does, and advise leaving it off for the first weeks.
   11. Verification: what "verified", "unsure" and "rejected" mean, and what the owner does with an unsure lead.
   12. The dry run to the owner's own addresses, then the first real campaign: one city, one category, US only, daily cap 5.
   Keep the daily routine and the "if something looks wrong" parts, rewritten for today's screens and pause reasons.
2. **`mail-server.md`:**
   - a new section, "Company mail and outreach mail on one server": what runs where (architecture-r9 §5.1), why the domains are separate, the risk the owner accepted, what to watch, and when and how to move outreach to its own server (§5.3);
   - how to set one outbound rate limit in Stalwart with no key, 3 messages a minute, and what happens to a message over it;
   - "The first six weeks" rewritten for the ceiling of 20 a day, every message counted;
   - the server keeps one name and one reverse name, under the company domain.
3. **`docs/guide/install.md`:** `--company-domain`, the Dokploy environment value, and that the search service needs no step and about 512 MB of memory.

## Interfaces
- **Consumes:** the screens and names of CO-187, CO-188, CO-190, CO-192, CO-193, CO-196, CO-198 and CO-199, as merged.
- **Produces:** the runbook the owner follows for the by-hand exit check (architecture-r9 §15).

## Constraints
- **Every outside fact is read on its current official page that day and cited,** as `mail-server.md` does today: Stalwart's outbound rate limits, Postmaster Tools, SNDS, Yahoo's feedback loop, Spamhaus's lookup. Use a source the owner can open.
- The owner's domain, the server's address and the provider's name appear nowhere. Use `example.com`, `example.net`, `mail.example.com` and `192.0.2.10`.
- No step names a file in the Outreach folder, a command on the Outreach server, launchd or a loopback address, except the install line itself.
- Nobody but the owner logs in to the mail server. Say so.
- Documents only. No code, and no request that contacts a person or an account.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Every step was followed on a local install with the fakes, and the PR says which screens were checked.
- [ ] A search of the three files finds no `secrets.env`, `launchd`, `service install` or `127.0.0.1:7878` outside the install guide's own computer section.
- [ ] Each outside fact has a source and the date it was read.
- [ ] The rate-limit steps name Stalwart's current screen and field names.
- [ ] The docs gate passes.
- [ ] `make verify` is green.

## References
architecture-r9 §5, §11, §15 · audit P0-5 · `docs/runbooks/mail-server.md` (its sources table is the model)
