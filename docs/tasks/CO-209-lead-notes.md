---
id: CO-209
title: A note on a lead
milestone: R10
wave: 62
priority: P1
size: S
area: leads
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-203]
owns: [internal/leads/note.go, internal/leads/note_test.go, internal/api/leads_notes.go, internal/api/leads_notes_test.go, internal/api/leads_timeline.go, internal/actionlog/types.go, internal/actionlog/types_test.go, web/src/routes/leads/Lead.tsx, web/src/routes/leads/LeadNote.tsx, web/src/routes/leads/LeadNote.test.tsx, web/src/routes/leads/LeadEvidence.tsx]
---

## Context
Once people answer, the owner talks to them outside the app: a call, a meeting, a price they quoted. Today the only place to write that down is the optional "Why" of a stage change, which is stored as the cause of `lead.stage_changed`. There is no way to keep a note without moving the lead.

How the action log treats text today (`internal/actionlog/actionlog.go`):
- an action's `Detail` is stored as JSON in `actions.detail_json`, and the package writes no log line;
- its rule is that a Detail holds no message body, no secret and no lead's address;
- the lead's timeline is the only reader that lists a lead's actions with their details (`internal/api/leads_detail.go`).

## Target
A free-text note on a lead, kept as a new action type and shown on the lead's timeline, with no table and no stage change (architecture-r10 §9.2).

## Change
1. **The action type.** `LeadNoted = "lead.noted"` in `internal/actionlog/types.go` (a shared registry): its own constant block for R10, with a comment that its Detail carries `text`, the owner's own words, and a case in `knownType`. `types_test.go` gains `TestEveryR10TypeHasAConstant`, with the name as a literal.
2. **`(*leads.Service).AddNote(ctx, leadID int64, text string) error`,** in `internal/leads/note.go`. It checks the lead exists (`sql.ErrNoRows` when it does not) and records `lead.noted` for the lead with `Detail{"text": text}`, in one transaction. It changes no stage and no other row.
3. **The route.** `POST /api/agents/{id}/leads/{lid}/notes` with `{"text": "…"}`, in `internal/api/leads_notes.go`, registered in `routes.go`. The text is trimmed, and a browser's `\r\n` becomes `\n`. Empty, or over 2,000 characters, answers 422 with a field error on `text`. No such lead answers 404. Success answers 201.
4. **The timeline.** `describeAction` (`internal/api/leads_timeline.go`) gains a case for `lead.noted`: the title "You noted", the note's text as the entry's note, and the owner's mark (`markYou`).
5. **The screen.** A new component, `LeadNote.tsx`, on the lead page beside the Stage panel: a labelled textarea, "Add a note", a count of the characters left, and a "Save note" button. Under it: "A note is kept for good. It can't be changed or removed." After a save the box clears and the note is at the top of "Everything that happened". The server's field error is shown.

## Interfaces
- **Produces:** the action type `lead.noted`; `(*leads.Service).AddNote`; `POST /api/agents/{id}/leads/{lid}/notes`.
- **Consumes:** `actionlog.Log.RecordTx`, the lead detail's timeline.
- CO-203 edited the Stage panel in `Lead.tsx` in the wave before. Mount the new component and change nothing else there.
- CO-211 adds a note through this route and reads it on the timeline.

## Constraints
- **The note text is logged nowhere.** It appears in no `slog` line at any level, no error string, no alert and no event. The handler logs an error without the request's body.
- **The text is data** (coding-standards §7, §10). The screen shows it as text, with its line breaks, and never as HTML.
- A note is permanent: the action log has no way to change or remove a row. This task adds none, and no edit or delete route.
- The limit counts characters, not bytes: 2,000 runes.
- The lead's stage, its enrolments and its messages are untouched by a note.
- `internal/api/leads_test.go` and `internal/api/leads_fixture_test.go` are not in `owns`. A new test helper has `note` in its name, so it cannot clash with another task's in the same package.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the box, a refusal, and the note on the timeline.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestEveryR10TypeHasAConstant`.
- [ ] `TestAddNoteRecordsLeadNotedWithItsText`: one `lead.noted` row for the lead, and the lead's stage and `updated_at` are unchanged.
- [ ] `TestAddNoteForNoSuchLeadRecordsNothing`.
- [ ] `TestANoteAppearsOnTheLeadsTimeline`: the lead's JSON holds an entry titled "You noted" with the text and the owner's mark.
- [ ] `TestANoteIsRefusedWhenEmptyOrOver2000Characters`: 422 for each; exactly 2,000 characters, some of them not ASCII, are accepted.
- [ ] `TestANoteForNoSuchLeadAnswers404`, and `TestNotesStayInTheirAgent`: a note through another agent's path does not reach this agent's lead.
- [ ] `TestTheNoteTextIsNeverLogged`: the captured log of a save, and of a refused save, holds none of the text.
- [ ] Vitest: the count of characters left, the permanence line, and the box clearing after a save.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 7), §9.2 · architecture §6.1 (action types) · coding-standards §4, §7, §10
