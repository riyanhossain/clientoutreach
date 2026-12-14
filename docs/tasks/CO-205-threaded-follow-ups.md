---
id: CO-205
title: Follow-ups are replies in email 1's thread
milestone: R10
wave: 61
priority: P0
size: M
area: sequence
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-202]
owns: [internal/sequence/send.go, internal/sequence/thread.go, internal/sequence/*_test.go, internal/message/reply_subject.go, internal/message/reply_subject_test.go, internal/drafting/prompt.go, internal/drafting/*_test.go, internal/drafting/testdata/**, internal/api/approvals_item.go, internal/api/messages.go, internal/api/approvals_test.go, internal/api/approvals_thread_test.go, web/src/routes/approvals/Email.tsx, web/src/routes/approvals/items.ts, web/src/routes/approvals/items.test.ts, internal/e2e/strategy_test.go]
---

## Context
Today every step of a sequence is sent with its own subject and no thread headers. Email 2 on day 4 arrives as a new conversation from a stranger, not as "following up on my note". A person following up by hand replies in the thread.

The plumbing exists. `channel.Outbound` carries `InReplyTo` and `References`, and the email channel writes both headers (`internal/channel/email/send.go`, `compose`). Only replies to inbound mail use them: `(*sequence.Runner).outbound` sets them from `m.InReplyTo`.

Three existing tests pin today's behaviour and change with it: `internal/sequence/runner_test.go` expects each step to arrive with its own subject, `internal/api/approvals_test.go` expects step 2's own subject and saves an edit of it, and `internal/drafting/brief_test.go` pins prompt versions 1 and 2 and the golden request.

## Target
An email step numbered 2 or more goes out as a reply in step 1's thread, decided when it is sent (architecture-r10 §6).

## Change
1. **`message.ReplySubject(first string) string`:** "Re: " plus `first`, or `first` unchanged when it already starts with "Re:" in any letter case. One small function in `internal/message/reply_subject.go`, used by `sequence` and by the approvals API.
2. **At send time** (`outbound` in `internal/sequence/send.go`; put the lookup in `thread.go`). For an email message with an enrolment and `StepNo >= 2`, find step 1 of the same enrolment (`message.Store.ListByEnrollment`). When step 1 is an email whose status is `sent` and whose `ExternalID` is not empty:
   - `InReplyTo` is step 1's `ExternalID`, and `References` holds that one ID;
   - `Subject` is `message.ReplySubject` of the subject step 1 has now.
3. **Otherwise** the step goes out unthreaded with its own stored subject: step 1 was cancelled, is still a draft, has no Message-ID, or went out on another channel. A reply to inbound mail (no enrolment) is built exactly as today.
4. **The row tells the truth.** A threaded step's stored subject becomes the subject it went out with, so the lead page and the timeline show what the lead received. The simplest place is the statement in `deliver` that marks the message `sending`. Do not write `in_reply_to` for a step: that column means "the inbound message this answers" and `internal/api/inbox.go` joins on it.
5. **Approvals** (`internal/api/approvals_item.go`). For an email step numbered 2 or more that is still to come, whose step 1 in the same item is an email that is not cancelled or rejected, `subject` is `message.ReplySubject(step 1's current subject)` and a new field `threaded` is true. A step that was already sent shows its stored subject.
6. **Editing** (`internal/api/messages.go`). Saving an edit of a threaded step keeps its stored subject, whatever subject the request holds. The stored subject stays the fallback.
7. **The screen** (`Email.tsx`). A threaded email shows its subject as text with the line "Sent as a reply in email 1's thread", and no subject field while editing. Editing email 1's subject changes the subject shown on emails 2 and 3 after the save.
8. **The drafting prompt.** Both system prompts in `internal/drafting/prompt.go` gain one rule: steps after the first are sent as replies in the same email thread, under step 1's subject, so they must read as a short continuation of that conversation and must not repeat step 1 or introduce the owner again. A subject is still returned for every step. Raise both versions to numbers not used before for `draft.sequence`: `PromptVersion` to 3 and `briefPromptVersion` to 4. Regenerate the golden file and update the tests that pin 1 and 2.

## Interfaces
- **Produces:** `message.ReplySubject`; the approval message field `threaded`.
- **Consumes:** `message.Store.ListByEnrollment`, `channel.Outbound.InReplyTo` and `.References`.
- CO-208 counts replies by step and reads no header. CO-211 checks the headers of email 2 on the fake SMTP server.

## Constraints
- Step 1 is never threaded and never gets "Re:". No email gets "Re:" unless it carries `In-Reply-To` to a message the agent really sent to that person.
- Threading changes two headers and the subject. The recipient, the body, the footer and the opt-out line are untouched, and every step still goes through `safety.Guard`, every cap and the ceiling of 20.
- Do not change `internal/channel/email`: it already writes the headers and refuses a line break in any of them.
- The fact-check prompt and its versions do not change.
- Untested branches in `sequence` are blockers: threaded, and unthreaded for each reason in point 3.
- New tests in `internal/api` go in `approvals_thread_test.go`; in `approvals_test.go` change only what the new rule makes untrue. `approvals_fixture_test.go` is not in `owns`. A new test helper has `thread` in its name, so it cannot clash with another task's in the same package.
- Screens: screenshots at 1440 px (light and dark) and 390 px of a three-email approval, reading and editing.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestReplySubject`: a table with a plain subject, "Re: x", "RE: x" and "re:x".
- [ ] `TestStep2GoesOutInStep1sThread`: the fake SMTP server receives `In-Reply-To` and `References` naming step 1's Message-ID in angle brackets, and the subject "Re: " plus step 1's.
- [ ] `TestStep3IsThreadedToStep1Too`.
- [ ] `TestAnEditOfStep1sSubjectIsTheSubjectStep2Carries`: step 1's subject is edited before it is sent.
- [ ] `TestAStepGoesUnthreadedWhenStep1WasNeverSent`: a table over step 1 cancelled, still a draft, and sent with no Message-ID. The step has its own subject and neither header.
- [ ] `TestStep1IsNeverThreaded`, and `TestAReplyToInboundMailIsBuiltAsBefore`.
- [ ] `TestASentFollowUpsRowHoldsTheSubjectItWentOutWith`, and its `in_reply_to` is still empty.
- [ ] `TestApprovalsShowsAFollowUpsSubjectAsAReply`: `subject` and `threaded` for steps 2 and 3, and step 1 untouched.
- [ ] `TestEditingAThreadedStepKeepsItsStoredSubject`.
- [ ] `TestBothDraftPromptsSayFollowUpsAreReplies`, with versions 3 and 4 on the request, the messages and `draft.created`.
- [ ] Vitest: a threaded email shows the line and no subject field while editing.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 3), §6 · architecture §9 (invariants 1, 5) · architecture-r9 §8.2, §8.4
