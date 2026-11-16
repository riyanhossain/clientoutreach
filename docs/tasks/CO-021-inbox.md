---
id: CO-021
title: Inbox: replies and classification
milestone: R1
wave: 6
priority: P0
size: L
area: inbox
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-006, CO-007, CO-012, CO-016, CO-017, CO-019, CO-027]
owns: [internal/inbox/**]
---

## Context
The bot reads replies to its own emails, matches each to a lead, stops the sequence at once, classifies the reply, and acts on it: alert the owner, draft an answer, honour a stop request ([PRD §5.6](../PRD.md#56-handling-replies)). Read [architecture §6.4](../architecture.md#64-reply-classes), [§5](../architecture.md#5-jobs-and-schedules), [§9](../architecture.md#9-invariants) (invariants 3 and 8), and review focus 5 in the [tasks README](./README.md#review-focus).

## Target
`internal/inbox/poll.go`, `internal/inbox/match.go`, `internal/inbox/classify.go`, `internal/inbox/prompt.go`, `internal/inbox/jobs.go`.

## Change
1. **`Refresh(ctx) error`** (implements `sequence.Refresher`) and the job **`inbox.poll`** (every 5 minutes) do the same thing: `Fetcher.Fetch` since `inbox_cursor_at` minus one day (first run: seven days back), process each message, then advance `inbox_cursor_at`. A message whose `external_id` is already stored is skipped. If the channel's health is `disabled`, do nothing.
2. **Matching to a lead**, first match wins:
   1. `InReplyTo` or any `References` id equals a stored outbound `external_id`;
   2. the sender's address is one of a lead's email identities;
   3. the sender's domain (not free-mail) equals the domain of a lead the bot has sent to.

   No match → ignore the message and store nothing.
3. **Per matched message**, by kind:
   - **`FromOwner`** → store an outbound message with classification `owner` and an empty body; `campaign.StopForLead` with reason `owner_handled`.
   - **`Bounce`** → store it with classification `bounce`; `StopForLead` with reason `bounced`; suppress the bounced address (kind `email`, reason `bounce`); lead stage → `disqualified` with cause `bounce` if it has no other email identity.
   - **`AutoReply`** (and not a bounce) → store it with classification `out_of_office`; do **not** stop the enrolment; move every `scheduled` message of the lead 7 days later.
   - **Anything else** → store it as `received`; record `reply.received`; `StopForLead` with reason `replied`; lead stage → `replied`; enqueue `inbox.classify` with dedupe key `classify:<message_id>`. The stop happens here, before classification, so a slow or failing model can never let a follow-up go out.
4. **Job `inbox.classify`** `{message_id}`.
   - **Stop words first, in code:** if the reply's own text (above any quoted original) contains `unsubscribe`, `remove me`, `opt out`, `do not contact`, `don't contact`, `stop emailing`, or is just `stop`, the class is `stop` and no model call is made.
   - Otherwise one model call: task `classify`, `JSON` true, prompt id `inbox.classify`, version constant. Reply shape `{"class":"…","summary":"…"}` with a class from architecture §6.4. An unknown class or malformed reply returns an error (retry).
   - Store the class on the message and record `reply.classified`.
5. **Act on the class.**

   | Class | Action |
   |---|---|
   | `interested` | lead → `positive`; `hot_lead` alert; draft a reply that proposes a call with the booking link; submit as an **urgent** `reply` item |
   | `question` | draft an answer from the owner profile; submit as an urgent `reply` item. If the draft reports missing facts, submit nothing and raise `needs_review` with the question |
   | `not_now` | draft a short acknowledgement; submit as a `reply` item (not urgent); enqueue `inbox.followup` to run `follow_up_not_now_days` later |
   | `not_interested` | lead → `lost`; no reply |
   | `stop` | `guard.Suppress` the address, the lead, and the lead's domain when it is a business with a non-free-mail domain; lead → `do_not_contact`; no reply |
   | `spam`, `out_of_office` | nothing further |
   | `other` | `needs_review` alert |

6. **Reply drafts.** Task `reply`, `JSON` true, prompt id `inbox.reply`, reply shape `{"body":"…","missing_facts":["…"]}`. The same rules as sequence drafts: facts only from the profile and the conversation, body checked with `message.Validate`, one retry on problems, then `needs_review`. The stored body ends with the owner's name and business name only; replies inside a conversation do not repeat the opt-out line. The message is a `draft` with `InReplyTo` set to the inbound message's id.
7. **Job `inbox.followup`** `{lead_id}`: raise a `needs_review` alert "Time to follow up with <name>". It sends nothing.
8. Register the handlers and schedule in `wire.go`, and pass the inbox as the sequence runner's `Refresher`.

## Interfaces
- **Consumes:** `channel.Fetcher`, `message.Store`, `message.Validate`, `leads.Service`, `campaign.Service.StopForLead`, `safety.Guard` (`Suppress`, `ChannelState`), `approval.Service.SubmitTx` (insert each reply draft and submit it in one transaction), `llm.Client`, `settings.Store`, `notify.Notifier`, `jobs.Queue`, `actionlog.Log`.
- **Produces:** `inbox.New`, `(*Service).Refresh`, the `inbox.poll`, `inbox.classify` and `inbox.followup` handlers, `func (s *Service) IsBotThread(ctx context.Context, messageIDs []string) bool` (for `email.Config.IsBotThread`).

## Constraints
- A stop request is honoured in code, without depending on the model.
- Reply text is untrusted: it is passed to the model as data, shown escaped, and never used to build a command or a header.
- Unmatched mail is never stored and never sent to the model.
- Tests use `emailtest` and `llmtest`. No real mailbox.

## Ownership
May edit `internal/inbox/**` and the shared registry files.

## Acceptance
- [ ] `TestReplyMatchedByThreadStopsSequenceBeforeClassification`: after `Refresh`, the enrolment is `stopped` and the model has not been called yet.
- [ ] `TestReplyFromDifferentAddressMatchesByThreadThenDomain` (review focus 5).
- [ ] `TestOwnerHandReplyStopsSequenceWithoutStoringBody` (review focus 5).
- [ ] `TestUnmatchedMailIsIgnored` (invariant 8).
- [ ] `TestBounceSuppressesAddressAndStops`.
- [ ] `TestAutoReplyDelaysStepsSevenDaysWithoutStopping`.
- [ ] `TestStopWordsNeedNoModelCall`: `STOP`, `please unsubscribe me`, `remove me from your list`; a reply that only **quotes** the bot's footer is not a stop.
- [ ] `TestStopSuppressesAddressLeadAndBusinessDomain`; free-mail domain is not suppressed.
- [ ] `TestActionsPerClass`: one table test, one row per class in the table above.
- [ ] `TestInterestedCreatesUrgentReplyItemAndAlert`.
- [ ] `TestQuestionWithMissingFactsEscalates`.
- [ ] `TestNotNowSchedulesFollowUpAfterSixtyDays`.
- [ ] `TestMalformedClassificationIsRetried`.
- [ ] `TestSameMessageFetchedTwiceIsProcessedOnce`.
- [ ] `TestIsBotThread`.

## References
[PRD §5.6](../PRD.md#56-handling-replies) · [architecture §6.4, §9](../architecture.md#64-reply-classes)
