# R10 — Ready for real replies

Date: 2026-12-15
Status: **Approved by the owner on 2026-12-15.** §11 lists the calls made while writing this. Tasks CO-203 to CO-211.

This document changes [architecture.md](./architecture.md), [architecture-fleet.md](./architecture-fleet.md), [architecture-web.md](./architecture-web.md) and [architecture-r9.md](./architecture-r9.md) for release R10. Where they differ, this one wins. Anything they say that is not changed here still holds, and so does every R9 decision: a person presses send, 20 a day is the ceiling, only a verified lead is drafted. Every finding below was checked against the code on `main` at `0c8496c`.

## 1. Intent

R9 made the first send safe. R10 is about what happens after it: real people answer, and the owner starts working leads by hand. A gap research found eight places where the app is not ready for that, and the PM confirmed the first four in the code. R10 closes them and adds no channel, no table and no setting.

## 2. Decisions

Made by the PM on the scope the owner approved (2026-12-15):

1. **A stage change by the owner stops the lead's follow-ups** (§4).
2. **The owner can add addresses and domains to the shared do-not-contact list,** and every agent honours them. Entries are permanent (§5).
3. **Follow-ups are replies in email 1's thread,** decided when each is sent (§6).
4. **A copy of each sent email is saved to the mailbox's Sent folder,** for every mailbox that is not Gmail (§7).
5. **Mail that matches no lead raises one alert a day for each mailbox,** and is never stored (§8).
6. **Replies are counted by step** on the campaign screen (§9.1).
7. **A lead can carry notes,** kept in the action log (§9.2).
8. **The Leads list downloads as a CSV file** (§9.3).
9. **No migration.** Nothing in R10 adds a table or a column.

## 3. Goals, non-goals, anti-goals

**Goals**
- A lead the owner is handling by hand never gets an automatic follow-up.
- An address the owner knows must never be written to is refused for every agent.
- A follow-up reads as a reply in one conversation, in the lead's mail program and in the owner's.
- The owner sees what was sent in their own mail program, and hears about mail the app did not understand.
- The owner can see which step earns replies, keep a note on a lead, and take the leads out as a file.

**Non-goals**
- Removing or editing a do-not-contact entry, or a note. Both are permanent.
- Per-step counts by angle, charts, or a date range on them.
- A Sent copy for Gmail, which saves its own.
- Importing notes or exporting them.

**Anti-goals**
- Storing, showing or summarising mail that belongs to no lead.
- A "Re:" subject on a first email, or on any email that is not really a reply in a thread.
- Sending again because a copy could not be saved.
- Any switch that turns a guardrail off.

## 4. A stage change stops follow-ups (CO-203)

Today `POST /api/agents/{id}/leads/{lid}/stage` only calls `leads.SetStage`. `campaign.StopForLead` is called only from `internal/inbox`. So a lead the owner moves to Won by hand still gets emails 2 and 3.

- When the owner moves a lead to `replied`, `positive`, `call_booked`, `won`, `lost`, `disqualified` or `do_not_contact`, the handler first calls `svc.Campaigns.StopForLead(ctx, leadID, "owner_stage")`, then moves the stage. That is every stage except `found`, `qualified` and `contacted`. The order is the inbox's: stop first, so a failure in between leaves nothing planned.
- `StopForLead` stops each enrolment, cancels its `draft`, `approved` and `scheduled` messages and records `enrollment.stopped`. It does nothing for a lead with no enrolment, and nothing the second time.
- It is not a suppression. Nothing is added to a do-not-contact list, and another campaign may enrol the lead later if the owner moves it back to Qualified. The stopped enrolment itself does not start again (`enrollments` is unique per lead and campaign).
- The Stage panel on the lead page says so: "Moving a lead to Replied or later, or to Lost or Disqualified, cancels its planned follow-ups. It does not add the lead to the do-not-contact list."

## 5. Do-not-contact import (CO-204)

Today the shared list can be downloaded (`GET /api/suppressions.csv`) and nothing but a stop or a bounce adds to it.

- **The route.** `POST /api/suppressions` with `{"entries": "<one address or domain per line>", "confirm": true}`. It is install-wide, behind the session gate and the origin check like every route.
- **Each line** is trimmed; an empty line is skipped. A line with an `@` must be an address `leads.NormalizeEmail` accepts. Any other line must be a domain with a dot that `leads.NormalizeDomain` accepts and that is not a free-mail domain. Anything else is invalid.
- **The whole request is refused** (422, nothing added) without `confirm: true`, with no entry, or with more than 1,000 lines.
- **The write** is `(*fleet.Store).Suppress`, the one `Guard.Suppress` shares to, with the reason `owner_import`. It refuses an entry with no agent today, so it learns one thing: an empty `AgentID` is the owner, for the whole install. Any other ID must still be well formed. An agent can never send an empty one, because its registry client always fills in its own.
- **The answer** is `{"added": n, "skipped": n, "invalid": n}`. Skipped means it was on the list already. No entry is echoed, logged or put in an event (architecture-fleet §5).
- **How it is honoured.** Each agent's guard asks the registry before every send, and the registry answers `suppressed` for a listed address, or for any address at a listed domain. The send is refused (`fleet_suppressed`) and the enrolment stops. This is how one agent's stop already binds the others.
- **The screen.** On Account, beside the download: a labelled textarea and "Add to the do-not-contact list". A confirm dialog says how many lines there are and that entries are permanent: nobody can remove one. The result shows the three counts.

## 6. Threaded follow-ups (CO-205)

Today every step goes out with its own subject and no thread headers, so email 2 arrives as a new conversation from a stranger. `channel.Outbound` already carries `InReplyTo` and `References`, and the email channel already writes both headers; only replies use them.

- **At send time,** for an email step numbered 2 or more, `sequence` looks up step 1 of the same enrolment. When step 1 is an email that was sent and has its Message-ID (`ExternalID`), the step goes out with `In-Reply-To` and `References` set to that ID, and the subject `message.ReplySubject(step 1's subject)`: "Re: " plus the subject step 1 has now, so the owner's edit of step 1 is respected. A subject that already starts with "Re:" is not prefixed again.
- **Otherwise** (step 1 was cancelled, is still a draft, or went out on another channel) the step goes unthreaded with its own stored subject.
- **The row tells the truth.** The message's stored subject becomes the subject it went out with, so the lead page shows what the lead received. Its `in_reply_to` column is not used for this: it still means "the inbound message this answers".
- **Approvals** shows a follow-up that is still to come with the subject it will have, "Re: …", and `threaded: true`. Its subject is not editable; the screen says "Sent as a reply in email 1's thread". Saving an edit of such a step keeps its stored subject, whatever the request holds.
- **The drafting prompt** tells the model that steps after the first are replies in the same thread, so they must read as a continuation and need no new subject line. A subject is still returned and stored for each step, as the fallback. Both `draft.sequence` prompts change, so both versions are raised to numbers not used before: 3 without a brief, 4 with one.
- Nothing else changes: every step still passes `safety.Guard`, the caps and the ceiling of 20, and carries the opt-out line.

## 7. A copy in the Sent folder (CO-206)

The PM tested the owner's own mail server (Stalwart): a message submitted over SMTP is not saved to Sent. So the owner cannot see in their mail program what the agent sent. Gmail saves its own sent mail, and a second copy would duplicate it.

- **When.** After a successful SMTP submit from a pool mailbox whose way is `own_server` or `other`. Never for `gmail`, never after a failed or unknown submit, and never for version 1's file mailbox.
- **What.** The email channel appends the exact bytes it submitted, by IMAP `APPEND`, with the `\Seen` flag, to the folder that mailbox's server marks `\Sent`, or, when none is marked, the folder named "Sent".
- **It never changes the send.** `Send` returns the same Message-ID and a nil error whether or not the copy was saved. A failed copy is logged at warning level without the recipient or the text, and is never retried, as a copy or as a send. The copy has its own deadline of 15 seconds, so a slow IMAP server cannot keep a sent message unconfirmed for long.
- **The alert.** The channel reports a failure through `email.Config.OnSentCopyFailed(ctx, mailboxID)`, as it reports an unreadable message. `wire.go` raises a `needs_review` alert naming the mailbox with `notify.AlertDaily`, so there is at most one a day for each mailbox.
- **Reading is unchanged.** Mailboxes are still opened read-only. The Sent folder is already read, headers only, for the owner's hand-sent answers; a message with the agent's own Message-ID is skipped there (`isOwnSend`), so a copy is never taken for the owner's answer.
- **The fake.** `emailtest` gains `(*Servers).SentFolder(address)` and `(*Servers).RefuseAppend()`, and refuses an `APPEND` to any folder but Sent.

## 8. Mail that matches no lead (CO-207)

Today `inbox.unmatched` drops a person's message that matches no lead, silently. A prospect who answers from another address, about a lead that was merged away, is never seen.

- For each mailbox, one read counts the messages that match no lead and are not a delivery report, an auto-reply or an unsubscribe (those keep their R9 handling). Only messages received after the mailbox's cursor are counted, so the day of overlap every read repeats never counts one twice.
- When the count is above zero the inbox raises one `needs_review` alert: title "Mail at <mailbox> matched no lead", body "N messages arrived that belong to no lead. Outreach did not keep them. Read them in your mail app." It holds no subject, no text and no sender.
- **One a day for each mailbox.** `(*notify.Notifier).AlertDaily(ctx, kind, title, body)` is `Alert`, except that it also does nothing when an alert with the same kind and title was stored in the last 24 hours, read or not. `Alert` alone keeps one while unread, which would raise the same alert again as soon as the owner read it.
- The message is not stored, matched later or shown anywhere (invariant 8).

## 9. Working the leads

### 9.1 Replies by step (CO-208)

`(*results.Service).Steps(ctx, campaignID)` returns one `results.StepCount{StepNo, Sent, Replied, Positive}` for each step of the campaign, over all time.

- **Sent:** the step's messages that were sent.
- **Replied:** an enrolment adds one reply, its first by a person (the reply classes `results` already uses), to the newest step of that enrolment sent at or before the reply was received.
- **Positive:** of those, the leads `results` already counts as positive.
- The campaign's JSON gains `step_results`, each with the counts and the two rates as `results.RangeOf(count, sent)` gives them, so a step with fewer than 20 sends shows its counts and "too few to say". The campaign screen shows them as a small table under the sequence. No chart.

### 9.2 A note on a lead (CO-209)

- `POST /api/agents/{id}/leads/{lid}/notes` with `{"text": "…"}`. The text is trimmed; empty or over 2,000 characters answers 422.
- `(*leads.Service).AddNote(ctx, leadID, text)` records the new action type `lead.noted` for the lead, with the text in `Detail["text"]`. No stage changes and no table is added.
- **The action log's rule** is that a Detail holds no message body and no lead's address. A note is the owner's own words, as the cause of a stage change already is, and it is the one new exception. The action log writes no log line, and the note text appears in no `slog` line at any level, no error and no alert.
- The lead page has an "Add a note" box, and the note appears in "Everything that happened" as "You noted", with its text. The action log is append-only, so a note cannot be edited or removed, and the box says so.

### 9.3 Leads as a file (CO-210)

- `GET /api/agents/{id}/leads.csv` takes the Leads list's filters (`q`, `stage`, `segment`, `country`) and answers every lead that matches, not one page. `leads.List` returns at most 500, so the handler reads it in pages.
- Columns: `name`, `domain`, `email` (the lead's addresses, separated by "; "), `city`, `country`, `stage`, `score`, `verdict` (the latest, or empty), `last_contacted` (the newest sent message, RFC 3339, or empty).
- Behind the session gate, with `Cache-Control: no-store` and a download file name. A cell that starts with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading apostrophe, as the do-not-contact file does, because names come from outside.
- A "Download" button on the Leads screen downloads the current filter.

## 10. Names added

This section is the authority for R10's names.

| Kind | Names |
|---|---|
| Packages, tables, migrations, settings keys, job kinds | None |
| Exported | `message.ReplySubject`; `email.Config.OnSentCopyFailed`; `(*notify.Notifier).AlertDaily`; `results.StepCount`, `(*results.Service).Steps`; `(*leads.Service).AddNote`; `(*emailtest.Servers).SentFolder`, `.RefuseAppend` |
| Changed | `(*fleet.Store).Suppress` takes an empty `AgentID` as the owner's own entry; the `draft.sequence` prompt versions become 3 and 4 |
| Action type | `lead.noted` (Detail: `text`) |
| Stop reason | `owner_stage` |
| Suppression reason | `owner_import` |
| Routes | `POST /api/suppressions`, `POST /api/agents/{id}/leads/{lid}/notes`, `GET /api/agents/{id}/leads.csv` |
| JSON fields | `threaded` on an approval's message; `step_results` on a campaign |

## 11. Invariants

None is weakened. Touched:

- **1, one path to the outside.** The Sent copy is not a send: it goes to the owner's own mailbox, after the guard's send.
- **2, never twice.** A failed copy never causes a second send.
- **3, do-not-contact is permanent.** The import only adds. Nothing removes an entry.
- **8, the agent reads only its own mail.** Mailboxes are still opened read-only. The one write is the `APPEND` of the agent's own message to Sent. Mail that matches no lead is counted and never kept.
- **15, guardrails are not settings.** R10 adds no setting.
- **R9-4, the ceiling of 20.** Threading changes headers and a subject, never the count.

Added:

- **R10-1. A lead the owner moved to Replied or later, or out of the pipeline, gets no automatic follow-up.**
- **R10-2. A Sent copy never changes a send:** not its outcome, not its count, and never a retry.
- **R10-3. Mail that belongs to no lead is never stored,** and its alert holds no content and no sender.

## 12. Tests and CI

- Each rule is written test-first in its own package, with `clock.Fake`, `storetest.New`, the fake model and the in-process SMTP and IMAP servers. No test reads a real mailbox.
- Untested branches in `sequence` and `channel/email` are blockers: threaded, unthreaded for each reason, a copy saved, a copy refused, Gmail left alone.
- The fake IMAP server refuses a read-write `SELECT` as before, and now an `APPEND` to any folder but Sent, so a regression of invariant 8 fails every test that uses it.
- Tests in `internal/api` share one package. A new test helper carries its task's own word in its name and lives in the task's own test file, so two tasks of one wave cannot define the same name (CO-145 and CO-200 were that fault).

## 13. Tasks, waves and routing

Nine tasks. Each has a task file in `docs/tasks/`, which holds its exact `owns` and its named acceptance tests. Every task runs on `claude-high`; none is D4. Copilot's quota is used up.

- **Ownership:** tasks in one wave share no file but the shared registries. `web/src/routes/leads/Lead.tsx` passes from CO-203 to CO-209.
- **CO-206 is in wave 62,** not 61, because it uses `notify.AlertDaily`, which CO-207 builds.

| ID | Title | Wave | Difficulty | Profile | Depends on |
|---|---|---|---|---|---|
| CO-203 | A stage change by the owner stops the lead's follow-ups | 61 | D2 | claude-high | 202 |
| CO-204 | The owner adds addresses and domains to the do-not-contact list | 61 | D3 | claude-high | 202 |
| CO-205 | Follow-ups are replies in email 1's thread | 61 | D3 | claude-high | 202 |
| CO-207 | Mail that matches no lead raises one alert a day | 61 | D2 | claude-high | 202 |
| CO-208 | Replies by step on the campaign screen | 61 | D2 | claude-high | 202 |
| CO-206 | A copy of each sent email in the Sent folder | 62 | D3 | claude-high | 207 |
| CO-209 | A note on a lead | 62 | D2 | claude-high | 203 |
| CO-210 | The Leads list downloads as a CSV file | 62 | D2 | claude-high | 203 |
| CO-211 | R10 end to end | 63 | D3 | claude-high | 203–210 |

What each builds: CO-203 §4 · CO-204 §5 · CO-205 §6 · CO-206 §7 · CO-207 §8 · CO-208 §9.1 · CO-209 §9.2 · CO-210 §9.3 · CO-211 §14.

## 14. Exit check

`TestReadyForRealReplies` in `internal/e2e`, through the JSON API only, with the fake DNS, SMTP, IMAP, sites and model:

1. **A stage move stops follow-ups.** A lead's email 1 has gone and emails 2 and 3 are scheduled. The owner moves the lead to Won. Both are cancelled, and nothing more reaches the fake mail server for that lead.
2. **An imported entry refuses a send.** The owner imports an address and a domain. An approved email to that address, and one to another address at that domain, are refused, and a second agent's send to the address is refused too.
3. **Email 2 is threaded to email 1.** The owner edits email 1's subject before approving. Email 2 arrives with `In-Reply-To` and `References` naming email 1's Message-ID and the subject "Re: " plus the edited subject.
4. **A copy lands in Sent.** After a send from an `own_server` mailbox, its Sent folder holds the same bytes the SMTP server received, marked seen. A send from a Gmail-way mailbox adds nothing.
5. **Mail that matches no lead raises one alert.** Two messages from strangers arrive at one mailbox. Needs you shows one alert naming the mailbox and "2 messages", with no sender and no text, and a later read the same day adds none.
6. **Per-step counts appear.** A lead answers after email 2. The campaign's `step_results` count that reply under step 2.
7. **A note appears on the timeline.** The owner adds a note; the lead's timeline holds it.
8. **The CSV downloads.** `leads.csv` with a stage filter holds exactly the matching leads, with `Cache-Control: no-store`.

## 15. Calls made while writing this, for the PM to check

- **`do_not_contact` is in CO-203's list.** The brief named "replied or later, lost or disqualified". Moving a lead to Do not contact by the stage form cancelled nothing either, and the guard would only refuse each follow-up at its send time.
- **The shared write refuses an entry with no agent,** so CO-204 lets an empty `AgentID` mean the owner (§5). The brief said to use the write as it is.
- **An imported entry is honoured at send time,** as another agent's stop is. `campaign.Contactable` reads the agent's own list only, so a draft to an imported address can still be written and wait in Approvals; its send is then refused (§16).
- **"One a day" is a new notifier method,** `AlertDaily`, meaning one in any 24 hours. Both CO-206 and CO-207 need it, so CO-207 builds it and CO-206 moved to wave 62.
- **CO-208 moved to wave 61.** It shares no file with any wave-61 task and depends on none of them.
- **The Sent copy has a 15-second deadline and a fallback folder name** (§7). Both are ours.
- **A threaded step's stored subject is overwritten with the one it went out with,** and its subject cannot be edited in Approvals (§6).
- **A note is permanent,** and it is free text in the action log, which until now held none but a stage change's cause (§9.2).
- **Per-step counts are over all time and by sends,** without the 14-day settle rule the campaign list uses (§9.1).

## 16. Deferred, and left to the builder

**Deferred:**
- Keeping an imported address out of enrolment and drafting, not only out of sending. It needs the agent to read the shared list before a send is due.
- `References` naming every earlier step, not only step 1. Mail programs thread on step 1's ID alone.
- Removing a do-not-contact entry or a note; per-step counts by angle; a Sent copy for version 1's file mailbox.

**Left to the builder:**
- How the email channel learns a pool mailbox's way at send time, and how it finds the Sent folder once for a connection.
- The SQL of `results.Steps`, inside the three definitions in §9.1.
- The exact words of the two new alerts, inside what §7 and §8 allow them to hold.
- The wording added to the two drafting prompts, and the JSON shape of `step_results`.
