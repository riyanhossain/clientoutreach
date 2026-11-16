---
id: CO-023
title: Approvals and Inbox screens
milestone: R1
wave: 7
priority: P1
size: M
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-008, CO-017, CO-021]
owns: [internal/web/approvals*.go, internal/web/inbox*.go, internal/web/templates/approvals/**, internal/web/templates/inbox/**, internal/web/render.go, internal/web/templates/base.html, internal/web/helpers_test.go, internal/web/*_fixture_test.go]
---

## Context
These are the two screens the owner uses every day: approve, edit or reject what the bot drafted, and read what came back ([PRD §6.3](../PRD.md#63-drafting-and-approval), [§7.2](../PRD.md#72-screens)). The target is under 20 minutes a day, so one sitting must be fast. Read [architecture §8](../architecture.md#8-web).

## Target
`internal/web/approvals.go`, `internal/web/inbox.go`, `internal/web/templates/approvals/`, `internal/web/templates/inbox/`.

## Change
1. **`GET /approvals`.** Pending items, urgent first. Each item shows, side by side:
   - **context:** the lead's name, website, country, score and reason, the site findings, and for a reply item the inbound message it answers;
   - **the drafts:** every message of the item with editable subject and body, and the day each step is planned for.
2. **Actions,** each an htmx request that replaces the item in place:
   - `POST /messages/{id}/edit` saves a changed subject or body;
   - `POST /approvals/{id}/approve`;
   - `POST /approvals/{id}/reject` with a required reason (a text field, plus quick picks: "wrong tone", "wrong facts", "not a fit", "too long");
   - `POST /approvals/{id}/snooze` for 1 day, 3 days or 1 week.

   For a sequence message (one with an enrolment), the edit form shows the body without its footer: `strings.TrimSuffix(body, message.Footer(profile))`. A reply item's message has no footer (CO-021 step 6) and is edited and validated whole. Saving an edit runs `message.Validate` on the edited text, shows any problems, and stores the edited text followed by `message.Footer(profile)`, so the owner can't change or remove the footer (architecture §9, invariant 5). If the stored body doesn't end with the current footer (the profile changed after drafting), the message can't be edited; the form says "The profile changed after this was drafted. Reject it so it's redrafted." Approval is refused while a message has problems. An `ErrNotPending` response shows "already decided" and removes the item.
3. **`GET /inbox`.** Inbound messages newest first, with `interested` and `question` pinned to the top while their reply item is pending. Each row: lead (linked), class, the classifier's summary, received time, and a link to its drafted reply when one exists. A filter by class. The full body opens in place, escaped.
4. Append Approvals and Inbox to `nav.go` with their pending and unread counts, the routes to `routes.go`, and `Messages`, `Inbox` to `Deps` as needed.

## Interfaces
- **Consumes:** `approval.Service` (all of it), `message.Store`, `message.Validate`, `leads.Service.Get`, `settings.Store.Profile`, read-only SQL on `site_checks` and `messages`.
- **Produces:** the Approvals and Inbox routes in architecture §8.

## Constraints
- **Match the approved design:** `approvals.html` and `inbox.html` in `design/out/` ([design README](../../design/README.md)). Layout, wording, the sequence strip and the tokens come from there. Where the design and this task's Acceptance differ, Acceptance wins; say so in the PR.
- Message bodies, replies and summaries are untrusted and always escaped; a reply must never be able to inject markup or script into the page.
- No action here sends anything. Approving only changes status; the sequence runner sends.
- The page works without JavaScript for reading; actions may require htmx.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestApprovalsListShowsUrgentFirstWithContext`.
- [ ] `TestApproveViaPostMarksItemAndReturnsPartial`.
- [ ] `TestRejectWithoutReasonIsRefused`.
- [ ] `TestEditSavesAndKeepsOriginalBody`.
- [ ] `TestEditWithUnknownURLShowsProblemAndBlocksApproval`.
- [ ] `TestSnoozeHidesItemUntilDue`.
- [ ] `TestAlreadyDecidedItemShowsNotice`.
- [ ] `TestInboxPinsInterestedAndFiltersByClass`.
- [ ] `TestReplyBodyIsEscaped`: a reply containing `<script>` and an `onerror` attribute.
- [ ] `TestPostsRequireMatchingOrigin`.
- [ ] Screenshots of both screens, light and dark, and a short screen recording or sequence of screenshots showing one approval, in the PR.

## References
[PRD §6.3, §7.2](../PRD.md#63-drafting-and-approval) · [architecture §8](../architecture.md#8-web)
