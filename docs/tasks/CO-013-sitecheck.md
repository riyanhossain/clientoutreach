---
id: CO-013
title: Site check
milestone: R1
wave: 4
priority: P0
size: L
area: sitecheck
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-005, CO-011]
owns: [internal/sitecheck/**]
---

## Context
For Segment A the bot looks at a business's public website, records concrete problems, and collects the contact addresses the business itself publishes ([PRD §5.3](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation), [§6.1](../PRD.md#61-lead-hunting)). Those findings are the only thing a cold email may be built on. The sites are untrusted. Read [architecture §3.1 `sitecheck`](../architecture.md#31-exported-interfaces), [§6.3](../architecture.md#63-site-check-finding-codes) and review focus 4 in the [tasks README](./README.md#review-focus).

## Target
`internal/sitecheck/checker.go`, `internal/sitecheck/safeclient.go`, `internal/sitecheck/findings.go`, `internal/sitecheck/emails.go`, `internal/sitecheck/job.go`.

## Change
1. **Safe HTTP client.** `NewSafeClient() *http.Client`:
   - refuses, at dial time after DNS resolution, any loopback, private, link-local, unique-local or unspecified address;
   - `http` and `https` only; at most 5 redirects, each re-checked;
   - 15 seconds per request; reads at most 2 MB of body and stops;
   - sends a generic `User-Agent` naming the program, with no personal details.
2. **`Check`.** Fetches the `https://` form of the URL first, then `http://`. Honours `robots.txt`: if the path is disallowed for `*`, do not fetch it and return the single finding `unreachable` with detail `robots`. Never returns an error for a site problem; a site problem is a finding.
3. **Findings**, each with a short human-readable `Detail`:

   | Code | Rule |
   |---|---|
   | `unreachable` | DNS failure, connection failure, timeout, a refused address, or a final status of 400 or above. No other findings are reported. |
   | `no_https` | the `https://` fetch fails, or `http://` does not redirect to `https://` |
   | `not_mobile` | the HTML has no `<meta name="viewport">` |
   | `slow` | receiving the HTML took more than 4,000 ms |
   | `broken_assets` | at least one of the first 10 same-origin images, scripts or stylesheets answers 400 or above; detail names up to three |
   | `outdated_year` | the latest year in a "©" or "Copyright" notice is three or more years before the current year |
   | `outdated_platform` | any of: a `<frameset>`, `<marquee>` or `<font>` element; an embedded Flash object; a script source naming jQuery 1.x |
   A page that is not HTML (by content type) is `unreachable` with detail `not html`.
4. **Published addresses.** From the home page and from the first same-origin link whose text or address contains `contact`, `about`, `impressum` or `kontakt`: `mailto:` links and plain addresses in the text. Keep an address only if its domain is the site's own domain or a free-mail domain. Drop placeholders (`example.com`, `domain.com`, `email.com`) and anything ending in an image extension. De-duplicate; return at most 5.
5. **Job `sitecheck.run`** `{lead_id}`: run the check for the lead's website, insert a `site_checks` row, add each address as an identity (`channel` `email`, `kind` `email`, `published` true; skip one that belongs to another lead), record `sitecheck.done` with the finding codes, and enqueue `lead.score` with dedupe key `score:<lead_id>`. A lead with no website is a `Permanent` error.
6. Register the handler in `wire.go`.

## Interfaces
- **Consumes:** `jobs.Queue`, `leads.Service` (`Get`, `AddIdentity`), `actionlog.Log`, `clock.Clock`, the `site_checks` table.
- **Produces:** `sitecheck.New`, `(*Checker).Check`, `sitecheck.NewSafeClient`, `sitecheck.Result`, `sitecheck.Finding`, one constant per finding code, `func Latest(ctx, db *sql.DB, leadID int64) (Result, bool, error)`, and the `sitecheck.run` handler.

## Constraints
- No JavaScript execution and no headless browser. This is a plain fetch and an HTML parse.
- One site is fetched at a time, with at most 3 parallel asset checks.
- Text from the site is stored as findings and addresses only. Page content is never stored and never sent to the model.
- An HTML parser from the Go extended library is acceptable; justify any other dependency.

## Ownership
May edit `internal/sitecheck/**` and the shared registry files.

## Acceptance
All against `httptest` servers; the private-address tests use a dialer hook, not real hosts.
- [ ] `TestFindings`: one table test with a fixture page per code, plus a clean modern page that yields none.
- [ ] `TestUnreachableReportsOnlyThatFinding`.
- [ ] `TestRefusesPrivateAndLoopbackAddresses` (review focus 4): a host resolving to `127.0.0.1`, `10.0.0.5`, `169.254.169.254` and `::1`.
- [ ] `TestRedirectToPrivateAddressIsRefused` (review focus 4).
- [ ] `TestBodyLargerThanTwoMegabytesIsCutOff` and `TestSlowServerTimesOut` (review focus 4): the check returns within the time limit.
- [ ] `TestNonHTMLIsUnreachable` (review focus 4).
- [ ] `TestRobotsDisallowIsRespected`.
- [ ] `TestEmailsFromHomeAndContactPage`: keeps own-domain and free-mail addresses, drops other domains, placeholders and `logo@2x.png`.
- [ ] `TestJobStoresCheckAddsIdentitiesAndEnqueuesScore`.
- [ ] `TestJobSkipsIdentityOwnedByAnotherLead`.

## References
[PRD §5.3, §6.1](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation) · [architecture §6.3](../architecture.md#63-site-check-finding-codes)
