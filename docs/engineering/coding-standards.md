# Coding Standards — Client Outreach Bot

Write code a senior Go engineer would be happy to inherit, as if one careful person wrote the whole codebase.

## 1. Simplicity first (non-negotiable)

- Build the smallest, plainest change that meets the task's Acceptance. Nothing "for later".
- Standard library first. The approved third-party dependencies are a pure-Go SQLite driver and IMAP/SMTP message libraries; anything else needs a line of justification in the PR and must be free and open source.
- No frameworks in Go: `net/http` with its built-in routing, `encoding/json`, `database/sql`, `log/slog`, `testing`. (Before R8 the screens used `html/template`; from R8 they are the React app in `web/`, §10.)
- No interface until there are two implementations or a test needs a fake. Define interfaces where they are used, not where they are implemented.
- No generic helpers packages (`util`, `common`, `helpers`). Put a function next to its only caller.

## 2. Structure

- One package per row of architecture §3. Packages import only packages listed above them in that table.
- One concept per file, named after it. Files stay under 400 lines; functions under 60.
- Constructors are `New(...)` and take their dependencies as arguments. No package-level mutable state and no `init()` side effects.
- `context.Context` is the first parameter of anything that does I/O.
- Time comes from `clock.Clock`, never `time.Now()`, outside `clock` and `cmd`.

## 3. Naming

- Use the words from the PRD and architecture: lead, identity, campaign, variant, enrolment (`Enrollment` in code), step, draft, approval, suppression, action.
- `FindX` returns `(X, bool, error)`; `GetX` returns `(X, error)` and errors when missing; `ListX` returns a slice.
- Units in names: `timeoutMs`, `costMicros`, `sizeBytes`.

## 4. Errors and logging

- Return errors; wrap with `fmt.Errorf("doing x: %w", err)`. Never ignore one; never `panic` outside `main`.
- Sentinel errors (`ErrBudgetExceeded`, `ErrAlreadySent`) are checked with `errors.Is`.
- Log once, at the boundary (job runner, HTTP handler), with `slog`. Never log secrets, message bodies or email addresses at `Info` level.

## 5. Database

- SQL lives in the package that owns the concept, in plain strings with `?` placeholders. No ORM, no query builder, no string concatenation of values.
- Multi-step changes run inside `store.InTx`. A state change and its `actionlog` row share the transaction.
- Schema changes are new migration files; never edit a merged migration.

## 6. Tests

- Test behaviour through the package's exported API. One behaviour per test, named as a sentence: `TestGuardBlocksSendToSuppressedDomain`.
- Table-driven tests where cases share a shape.
- Deterministic: `clock.Fake`, `storetest.New`, `llmtest.NewFake`, `httptest` servers. No real network, no sleeps, no real mailbox.
- Run with `-race`. Tests must pass on a machine with no secrets file.
- Untested branches in `safety`, `sequence` and `channel/email` are blockers.

## 7. The JSON API (`internal/api`)

- Handlers are thin: parse, call a package, answer JSON. No SQL in `internal/api` beyond read-only queries for a screen.
- Text from a lead, a site or a model is data. The React app shows it as text (§10).
- Every change passes the origin check and the session (`auth.Gate`, architecture-web §7).
- Screens are proved by screenshots in the PR, in light and dark mode (§10).

## 8. Comments and commits

- Comments explain *why*, never *what*. Exported names have a doc comment. No commented-out code, no bare TODOs (`TODO(CO-0xx): …` only).
- Conventional Commits ending in the task ID.

## 9. Self-check before opening a PR

There are no review agents. Check each line yourself and say so in the PR.

- [ ] CI's `verify` check is green on the PR (it runs `make verify` on Linux). Locally, run only the tests for the packages you changed.
- [ ] Every Acceptance item has a named test or pasted evidence.
- [ ] Only owned paths and shared registry files changed.
- [ ] Names match architecture.md exactly.
- [ ] No invariant in architecture §9 is weakened; anything that sends goes through `safety.Guard`.
- [ ] No real addresses, names or secrets anywhere in the diff.
- [ ] Nothing was added that Acceptance does not need.

**Report format, if you are asked to review a PR:** verdict line, then findings grouped as Blocker, Major, Nit (at most three nits), each citing `file:line` and the rule it breaks.

## 10. The web app (`web/`, from R8)

The screens are a React app over the JSON API ([architecture-web.md](../architecture-web.md) §9, §10). The same spirit holds: the smallest plain change that meets Acceptance.

- **Stack, and nothing else without an `ask`:** Vite, React, TypeScript (strict), Tailwind CSS, shadcn/ui, TanStack Query, React Router, `lucide-react`, Vitest with Testing Library, and `@novnc/novnc` for the browser remote view only. No state library, no chart library, no CSS-in-JS, no form library.
- **Data comes from the API only,** through `web/src/api/client.ts` and TanStack Query. No business rule is decided in the browser: the server validates, and the screen shows its field errors.
- **One screen, one folder:** `web/src/routes/<area>/`. Shared pieces live in `web/src/components/` only when two screens use them.
- **Tokens, not values:** colours, type, radii and spacing come from `web/src/styles/tokens.css`, a copy of the approved design's `design/web-r11/tokens.css`. No hex colour or pixel size inside a component unless the design names it.
- **The design's rules** (R11, owner decision 2026-12-25, [architecture-r11.md](../architecture-r11.md) §9): no gradients; no shadows at rest (a focus ring, the drawer's scrim and a 1px ring on the pressed segment are not shadows); colour only on data, status, navigation state, count badges and step numbers; one accent-coloured primary button per screen; small icons in tinted squares are allowed on metric cards; tabular figures on numbers; sentence case, the sidebar's group labels included; labels on every control.
- **Text from data is text:** never `dangerouslySetInnerHTML` with anything that came from a lead, a site or a model.
- **IDs from the address bar are checked:** the agent ID comes from `agentOf(location.pathname)` (`web/src/nav.ts`), which accepts only a well-formed ID, never from `useParams`. Any other ID taken from the path must be a whole number before it goes into an API path.
- **Secrets are never in the browser:** a secret field sends a value to set and shows only whether one is set.
- **Tests:** Vitest for logic that is easy to get wrong; screens are proved by screenshots at 1440 px (light and dark) and 390 px in the PR.
- **Checks:** `npm run typecheck` and `npm test` in `web/` before opening the PR.
