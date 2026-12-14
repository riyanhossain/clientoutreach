---
id: CO-212
title: The owner reads alerts in the web app
milestone: R10
wave: 63
priority: P0
size: S
area: api
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-206, CO-207]
owns: [internal/api/alerts.go, internal/api/alerts_test.go, web/src/routes/inbox/Inbox.tsx, web/src/routes/inbox/Alerts.tsx, web/src/routes/inbox/Alerts.test.tsx]
---

## Context
The web app counts alerts but never shows one. The Needs page says "N alerts unread" and its Open button goes to the Inbox, which lists replies only. No route returns an alert's title or body, and none marks an alert read, so the count never falls. `notify.List` and `notify.MarkRead` have no caller in `internal/api`.

R10 adds two alerts the owner must be able to read: mail that matches no lead (CO-207) and a failed Sent copy (CO-206). Found by CO-211.

What exists:
- `notify.Alert{ID, At, Kind, Title, Body, LeadID, ReadAt}`; `(*Notifier).List(ctx, unreadOnly bool)`; `(*Notifier).MarkRead(ctx, id)`.
- `Services.Notifier` holds each agent's notifier (`internal/app/wire.go`).
- The Needs item for alerts already links to `inbox` (`internal/api/needs.go`).

## Target
On the Inbox screen, the owner sees the agent's alerts, newest first, and marks each one read. Once every alert is read, the Needs item disappears.

## Change
1. `internal/api/alerts.go`:
   - `GET /api/agents/{id}/alerts` answers `{"alerts":[{"id":1,"kind":"needs_review","title":"…","body":"…","at":"<RFC 3339>","read":false,"leadId":0}]}`, newest first, at most 100.
   - `POST /api/agents/{id}/alerts/{aid}/read` marks one alert read and answers 204. Reading an alert that is already read also answers 204. An `aid` that is not a whole number answers 400; one that is unknown answers 404.
   - Both go behind `s.agent`. Register them in `internal/api/routes.go`, a shared registry.
2. `web/src/routes/inbox/Alerts.tsx`: an "Alerts" panel at the top of the Inbox, shown only when there are unread alerts.
   - Each row shows the title, the body and the time, each as text, with a "Mark read" button.
   - A row with a `leadId` links to that lead.
   - After a mark, refetch the alerts and the needs count.
   - `Inbox.tsx` renders the panel.

## Interfaces
- The two routes above, exactly as written. CO-211 uses them.
- No change to `notify`, no migration.

## Constraints
- Alert text is data: render it as text, never as HTML.
- No "mark all read", no filters, no paging beyond the first 100.
- Follow the design's rules (coding-standards §10): tokens, no shadows at rest, sentence case.

## Ownership
The paths in `owns`, plus the shared `internal/api/routes.go`.

## Acceptance
- `TestAlertsListNewestFirstWithReadState`: two alerts, one read; the list holds both, newest first, with `read` set right.
- `TestMarkAlertReadDropsItFromNeeds`: after the POST, `GET /api/needs` shows no alert item for the agent.
- `TestMarkAlertReadRefusesABadID`: a non-numeric `aid` answers 400; an unknown one answers 404.
- `TestAlertsAreAgentScoped`: each agent keeps its own alerts, so marking alert 1 read through agent A leaves agent B's alert 1 unread, and A's list never shows B's alerts.
- Vitest `Alerts.test.tsx`: unread alerts render as text, and Mark read calls the route.
- Screenshots of the Inbox with two alerts: 1440 px light and dark, and 390 px.
- `go test -race ./internal/api/...`, `npm run typecheck` and `npm test` pass.

## References
- `docs/architecture-r10.md` (the alerts in CO-206 and CO-207)
- `internal/notify/notify.go`, `internal/api/needs.go`, `web/src/routes/inbox/Inbox.tsx`
