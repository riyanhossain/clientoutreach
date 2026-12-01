---
id: CO-146
title: One social-draft validator for drafting and the approval screen (follow-up #395)
milestone: R7
wave: 47
priority: P1
size: S
area: drafting
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-123, CO-127]
owns: [internal/drafting/social_validate.go, internal/drafting/social_validate_test.go, internal/web/approvals_social_validate.go, internal/web/approvals_social.go, internal/web/approvals_social_test.go]
---

## Context
Follow-up #395. CO-127 (#393) added `internal/web/approvals_social_validate.go`, a copy of CO-123's rules in `internal/drafting/social_validate.go`. The rules are:
- at most 600 characters for comments, 200 for connection notes and 1,000 for messages;
- one paragraph;
- no markup;
- in messages, no link except the booking link.

The drafting copy is unexported. The two copies have already started to drift: the web copy has its own list of top-level domains. If one changes alone, an owner's edit could pass approval and then be refused at send. Names: architecture-fleet §16.8.

## Target
`internal/drafting` and the social approval screen in `internal/web`.

## Change
1. **Export the drafting validator:** `drafting.ValidateSocial(body, action string, p settings.OwnerProfile) []string`.
   - `action` is `comment`, `connect` or `message`, as on the approval item.
   - It returns the same problems CO-123's drafting refuses on, and none for a body drafting accepts.
   - An unknown action is one problem, not a panic.
   - Drafting itself calls it, so there is one copy.
2. **The approval screen calls `drafting.ValidateSocial`** where it calls `validateSocialDraftBody` today.
3. **Delete `internal/web/approvals_social_validate.go`.** Where the two copies differ, the drafting rules win: they are what the send path enforces. Say in the PR which differences you found.

## Interfaces
- **Consumes:** CO-123's rules; `settings.OwnerProfile` (the booking link).
- **Produces:** `drafting.ValidateSocial`, recorded in architecture-fleet §16.8.

## Constraints
- `web` may import `drafting`, which is above it in architecture §3.
- No rule changes: this is one copy of the same rules, not new ones.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestValidateSocialMatchesDrafting`: one table of bodies and actions, run through both drafting and `ValidateSocial`, giving the same verdicts.
- [ ] `TestApprovalEditUsesDraftingRules`: an owner's edit over the limit, with markup, or with a non-booking link is refused on the approval screen with the drafting problem text.
- [ ] `internal/web/approvals_social_validate.go` is gone, and nothing else in `internal/web` validates social bodies.
- [ ] `make verify` is green.

## References
#395 · CO-123 · CO-127 · architecture-fleet §16.8
