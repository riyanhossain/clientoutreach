---
id: CO-047
title: Drafts can't name an unapproved site without a link
milestone: R3
wave: 17
priority: P1
size: S
area: drafting
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-039]
owns: [internal/message/validate.go, internal/message/validate_test.go]
---

## Context
Follow-up #76, from CO-018. `message.Validate` checks links written with a scheme or a leading `www.` against the allow-list (the owner's booking URL, their portfolio, and the lead's own site). A bare domain in the text ("see example.org") isn't matched, so a draft could name a site the owner never approved. In R1 and R2 every message is approved first, so this was backlog. R3 brings trusted campaigns that send without approval, so the body rule must hold on its own.

## Target
`internal/message/validate.go`.

## Change
1. Treat a `word.tld` token as a host when its last label is a real top-level domain, and hold it to the same allow-list as a link. Typical cases: `example.org`, `shop.example.co.uk`, `example.org/pricing`.
2. Keep the list of top-level domains small and embedded in the package: the generic ones (`com`, `org`, `net`, `io`, `co`, `ai`, `app`, `dev` and the like) and the two-letter country codes. No download, no new dependency.
3. Don't flag ordinary text: `Node.js`, `e.g.`, `i.e.`, `etc.`, version numbers such as `v1.2`, decimals, file names such as `report.pdf` or `index.html`, an email address (already handled elsewhere), or a sentence that ends with a full stop before a capital letter.
4. The message `Validate` returns for a bare domain reads like the existing one for a link.

## Interfaces
- **Consumes:** `settings.OwnerProfile` (unchanged).
- **Produces:** nothing new; `Validate` finds more.

## Constraints
- No change to how links with a scheme are checked.
- Every new branch has a test.

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] `TestValidateFlagsBareDomainNotInProfile`; `TestValidateAllowsBareDomainOfLeadOrProfile`.
- [ ] `TestValidateIgnoresDotsThatAreNotDomains`, a table covering every case in Change 3.
- [ ] `make verify` is green.

## References
Follow-up #76 · CO-018 · CO-027.
