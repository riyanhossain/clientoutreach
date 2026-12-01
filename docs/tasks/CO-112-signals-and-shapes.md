---
id: CO-112
title: Signals, message actions and the shapes both sides share
milestone: R6
wave: 36
priority: P0
size: M
area: schema
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-109]
owns: [internal/store/migrations/*_browser_channels.sql, internal/store/schema_test.go, internal/signals/**, internal/message/store.go, internal/message/store_test.go, internal/channel/channel.go, internal/actionlog/types*.go, internal/fleetclient/types.go, internal/fleetclient/types_test.go]
---

## Context
An additive interface micro-task (pm-playbook §8). Every later R6 task in a bot, and the fleet's browser API, use the names added here: the signals that allow contact on a browser network (R6-6), a message's action, the channel fields for browser actions, and the JSON shapes between a bot and the fleet. They land first, so no task in a later wave produces a name another task in its wave consumes. This is the only R6 instance migration. Names and rules: architecture-fleet §16.7 to §16.9.

## Change
1. **Migration `NNNN_browser_channels.sql`**, numbered after the last merged instance migration: the `signals` table and `messages.action`, as in §16.8.
2. **`message.Message.Action`:** stored in `messages.action` in every insert, update and scan the message store does. Empty, as today, for every existing caller.
3. **Package `signals`** (§16.8):
   - `Record` keeps one row per `(channel, kind, external_id)`, returning the first id for a repeat. It cuts `text` to 1,000 characters and records `signal.recorded` in the same transaction.
   - `Get`, `ListByLead`, `Undrafted` (oldest first, at most `limit`), and `SetDrafted` in the caller's transaction.
   - `Allows` applies the table in §16.7: `comment` needs an `intent_post` whose `url` is the target; `connect` needs an `intent_post` or a `comment_reply`; `message` needs a `connection_accepted` or a `message`. Anything else is false.
4. **`channel`:** `Outbound.Action` and `Outbound.Handle`, and `Inbound.Signal`.
5. **`actionlog`:** `SignalRecorded`.
6. **`fleetclient` shapes** (§16.8): `Lease`, `Act`, `ActResult`, `Read`, `ReadItem`, `Account`, `Refusal` (it implements `error`), `CheckRequest.Channel`, `Claim.Channel` and `Claim.Handle`, the new `CheckResult.Reason` values in its doc comment, and `Summary.SocialToday`. Shapes only: the client's methods come in CO-119.

## Interfaces
- **Consumes:** `store`, `store.InTx`, `actionlog.Log`, `clock.Clock`, the `leads` and `messages` tables, the existing `fleetclient` shapes.
- **Produces:** the instance migration; package `signals` (`Signal`, `New`, `Record`, `Get`, `ListByLead`, `Undrafted`, `SetDrafted`, `Allows`); `message.Message.Action`; `channel.Outbound.Action`, `channel.Outbound.Handle`, `channel.Inbound.Signal`; `actionlog.SignalRecorded`; the `fleetclient` shapes above.

## Constraints
- Additive only. Every existing test passes unchanged, and nothing outside `signals` changes behaviour.
- No other task touches `internal/store/migrations` while this one is open.
- JSON shapes follow the existing `fleetclient` style.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMigrationAddsSignalsAndMessageAction`
- [ ] `TestMessageActionRoundTrips`, with empty kept empty.
- [ ] `TestRecordSignalOnceByExternalID`
- [ ] `TestUndraftedOldestFirstAndSetDrafted`
- [ ] `TestAllowsFollowsTheSignalTable` (table-driven over every action and signal kind, including a comment on a post that isn't the signal's)
- [ ] `TestRefusalIsAnError` (`errors.As` finds it)
- [ ] `TestBrowserShapesRoundTripAsJSON`
- [ ] `make verify` is green.

## References
PRD v1 §5.5 · PRD-v2 §10 and §11.2 · architecture §9 · architecture-fleet §16.7–§16.9 · pm-playbook §8
