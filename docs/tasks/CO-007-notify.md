---
id: CO-007
title: Alerts and desktop notifications
milestone: R0
wave: 2
priority: P1
size: S
area: notify
difficulty: D1
profile: claude-sonnet
reviewers: []
depends_on: [CO-002]
owns: [internal/notify/**]
---

## Context
The owner is alerted when a hot lead replies, a channel stops, the bot was not running, the model budget is reached, or something needs a decision ([PRD §7.5](../PRD.md#75-alerts)). An alert is a row the dashboard lists plus a macOS desktop notification. Read [architecture §3.1 `notify`](../architecture.md#31-exported-interfaces).

## Target
`internal/notify/notify.go`, `internal/notify/desktop_darwin.go`, `internal/notify/desktop_other.go`.

## Change
1. **`Alert`.** Inserts an `alerts` row, then shows a desktop notification. If an unread alert with the same `kind`, `lead_id` and `title` already exists, do nothing and return nil. A failure to show the desktop notification is logged and does not fail `Alert`.
2. **Desktop notification.** On macOS, run `osascript` with the AppleScript `display notification` command, passing arguments as an argv array, never through a shell. Escape backslashes and double quotes in title and body, and cut the body at 200 characters. On other systems, do nothing. Build tags select the file.
3. **Injectable runner.** `WithRunner(func(name string, args ...string) error)` replaces the command runner so tests capture the call.
4. **Reading.** `List(ctx, unreadOnly bool) ([]Alert, error)` newest first, at most 200; `MarkRead(ctx, id int64) error`; `UnreadCount(ctx) (int, error)`.

## Interfaces
- **Consumes:** `*sql.DB`, `clock.Clock`, the `alerts` table.
- **Produces:** `notify.New`, `(*Notifier).Alert`, `List`, `MarkRead`, `UnreadCount`, `notify.WithRunner`, `notify.Kind` and its five constants, `notify.Alert{ID int64; At time.Time; Kind Kind; Title, Body string; LeadID int64; ReadAt time.Time}`.

## Constraints
- Titles and bodies may contain text from leads; treat them as untrusted when building the AppleScript string.
- No sound, no click action, no dependency.

## Ownership
May edit `internal/notify/**`.

## Acceptance
- [ ] `TestAlertStoresRowAndCallsRunner`: the runner receives `osascript` and a script containing the title.
- [ ] `TestAlertEscapesQuotesAndBackslashes`: a title of `He said "hi" \ bye` produces a script that still has balanced quotes.
- [ ] `TestDuplicateUnreadAlertIsSkipped`; after `MarkRead`, the same alert is stored again.
- [ ] `TestRunnerFailureDoesNotFailAlert`.
- [ ] `TestListAndUnreadCount`.
- [ ] `make verify` passes on Linux CI (the non-macOS file compiles).

## References
[PRD §7.5](../PRD.md#75-alerts) · [architecture §3.1](../architecture.md#31-exported-interfaces)
