---
id: CO-144
title: A comment goes only on a post by the checked person (micro-task)
milestone: R6
wave: 40
priority: P0
size: S
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-120, CO-121]
owns: [internal/fleet/browser/linkedin/**, internal/fleet/app/browser.go, internal/fleet/app/browser_test.go]
---

## Context
CO-121 (#389) left a shortcut, marked in `internal/fleet/app/browser.go`: for a `comment`, the fleet trusts the bot's claim that the post belongs to `Act.Handle`. The fleet's check against the do-not-contact list and the holds is on `Handle`. A buggy or compromised bot could therefore pair the post of someone on the do-not-contact list with an unrelated handle, and the comment would reach them. That breaks invariants 10 and 11 and R6-1. A connection request or message already goes only to its exact checked `Handle` (CO-121).

The comment action already loads the post before typing, so it can read the author there. It runs on Claude because it guards who is contacted. Names: architecture-fleet §16.5.

## Target
`internal/fleet/browser/linkedin` (the comment action, its selector and fixtures), and the shortcut comment in `internal/fleet/app/browser.go`.

## Change
1. **`linkedin.comment` checks the author before typing.**
   - After loading the post, it reads the post author's profile handle through the same bounded wait every step uses (CO-120).
   - **The author isn't `Act.Handle`** (exact match after the same normalisation the fleet's check uses): the act is refused as not sent, before anything is typed or clicked. It doesn't stop the account.
   - **The author can't be found** after the wait: `page_changed`, as for any other element.
2. **`Act` passes `Handle` to the comment action,** and the `shortcut:` comment in `internal/fleet/app/browser.go` is removed.

## Interfaces
- **Consumes:** `browser.Page`, CO-120's bounded wait, `fleetclient.Act.Handle`.
- **Produces:** nothing new.

## Constraints
- Nothing is typed or clicked unless the author matches.
- Invariants 10 and 11, and R6-1; existing tests pass unchanged except where they now need the author on the fixture page.
- Never contact a real person or a live account; tests use the saved-HTML fakes (`browsertest`).

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestCommentRefusedWhenPostIsNotTheCheckedPersons` (nothing typed or clicked; not sent; the account isn't stopped)
- [ ] `TestCommentOnTheCheckedPersonsPostGoesOut`
- [ ] `TestCommentWithoutAuthorIsPageChanged`
- [ ] `make verify` is green.

## References
architecture-fleet §16.5 · invariants 10 and 11 · R6-1 · CO-120, CO-121
