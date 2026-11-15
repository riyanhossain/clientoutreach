---
id: CO-006
title: Model client, call log and budget
milestone: R0
wave: 3
priority: P0
size: M
area: llm
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-003, CO-004]
owns: [internal/llm/**]
---

## Context
Every model call goes through OpenRouter, uses the model the owner set for that kind of task, is logged with its tokens and cost, and stops when the daily budget is spent ([PRD §6.6](../PRD.md#66-model-usage)). Read [architecture §3.1 `llm`](../architecture.md#31-exported-interfaces) and review focus 3 in the [tasks README](./README.md#review-focus).

## Target
`internal/llm/client.go`, `internal/llm/openrouter.go`, `internal/llm/spend.go`, `internal/llm/llmtest/fake.go`.

## Change
1. **Read OpenRouter's current API documentation first** for the chat-completions endpoint, authentication header, how to request a JSON reply, and where token counts and cost appear in the response. Name what you read, and the date, in the PR.
2. **`NewOpenRouter`.** Returns a `Client`. Accept an option `WithBaseURL(string)` so tests point it at an `httptest` server, and `WithHTTPClient`. Request timeout 60 seconds.
3. **`Complete`**, in order:
   1. Resolve the model with `settings.ModelFor(task)`; `ErrNoModel` is returned as is, with no HTTP call.
   2. Budget check: if `SpendSince(start of the local day)` is at or above `DailyBudgetMicros`, write an `llm_calls` row with status `budget` and return `ErrBudgetExceeded` with no HTTP call. The local day uses the `working_hours` timezone.
   3. Send system and user messages. When `Request.JSON` is true, ask for a JSON object reply in the way the documentation specifies.
   4. On success, read text, token counts and cost. If the response carries no cost, store `0` and set `Detail["cost_unknown"] = true` on the action.
   5. Validate: empty text returns `ErrEmptyReply`; with `JSON` true, text that is not a JSON object returns `ErrBadJSON`. Both are logged as status `error`.
   6. Write one `llm_calls` row and one `llm.call` action (with `PromptID`, `PromptVersion`, `Model`, `CostMicros`, `Duration`, `LeadID`) for every call, successful or not.
4. **No retries here.** A failed call returns its error; the job queue retries.
5. **`SpendSince`.** Sum of `cost_micros` for calls at or after the given time.
6. **`llmtest.NewFake`.** Returns queued replies in order and records each `Request`. `(*Fake).Requests() []llm.Request`, `(*Fake).FailNext(err error)`. Running out of replies fails the test clearly.

## Interfaces
- **Consumes:** `settings.Store` (`ModelFor`, `DailyBudgetMicros`, `WorkingHours`), `actionlog.Log`, `clock.Clock`, the `llm_calls` table.
- **Produces:** everything under `// llm` in architecture §3.1, plus `llm.ErrEmptyReply`, `llm.ErrBadJSON`, `llm.WithBaseURL`, `llm.WithHTTPClient`, `(*llmtest.Fake).Requests`, `(*llmtest.Fake).FailNext`.

## Constraints
- The API key is never logged, stored in the database, or included in an error string.
- Prompt text is not stored in `llm_calls`; it may contain a lead's details. Only ids, versions, tokens and cost are stored.
- No test may reach the real OpenRouter.
- Prompts belong to the packages that use them. This package knows nothing about scoring or drafting.

## Ownership
May edit `internal/llm/**`.

## Acceptance
- [ ] `TestCompleteSendsModelFromSettings`: the fake server receives the model set for the task.
- [ ] `TestCompleteWithoutModelMakesNoRequest`.
- [ ] `TestCompleteLogsCallAndAction`: one `llm_calls` row and one `llm.call` action with tokens, cost and duration.
- [ ] `TestBudgetExceededMakesNoRequest`: with spend at the budget, the server sees no request, the error is `ErrBudgetExceeded`, and a `budget` row is written.
- [ ] `TestBudgetResetsNextLocalDay`: advancing the fake clock past local midnight allows a call again.
- [ ] `TestEmptyReplyIsAnError`, `TestBadJSONIsAnError` (review focus 3): replies of `""`, `"I can't help with that"` and `"[1,2]"` with `JSON` true.
- [ ] `TestServerErrorIsReturnedAndLogged`: HTTP 500 and 429.
- [ ] `TestAPIKeyNeverAppearsInLogsOrErrors`: capture `slog` output and the error string for a failing call.
- [ ] `TestFakeReturnsRepliesInOrderAndRecordsRequests`.

## References
[architecture §3.1](../architecture.md#31-exported-interfaces) · [PRD §6.6](../PRD.md#66-model-usage) · OpenRouter API documentation
