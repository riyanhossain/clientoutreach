---
id: CO-153
title: The JSON API: conventions, the agent resolver and serving the app
milestone: R8
wave: 47
priority: P0
size: M
area: api
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-149]
owns: [internal/api/**, internal/app/services*.go]
---

## Context
Every R8 screen reads and changes data through a JSON API on the one listener ([architecture-web.md](../architecture-web.md) §9). The slices (CO-156 to CO-168) each add their routes; this task gives them one way to do it: the server, the JSON helpers, the error shape, the agent resolver, the services bundle each agent exposes, and serving the embedded app.

## Target
A new package `internal/api`, and `internal/app/services.go`.

## Change
1. **`app.Services`** in `internal/app/services.go`: the per-agent services the screens use, the same set `internal/web.Deps` carries today minus what only the old screens needed (`Container`, `FleetToken`, `BotSlot`, `FleetPublicURL`, `OwnerKey`, `SecretsFile`). `func (a *App) Services() Services`. Append the line that fills it to `internal/app/wire.go` (append-only there).
2. **The server.** `type Agents interface { Agent(id string) (*app.App, bool) }` (CO-155's `host.Host` satisfies it). `type Deps struct { Agents Agents; Registry *fleet.Store; Gate func(http.Handler) http.Handler; Auth interface{ Routes(*http.ServeMux) }; UI fs.FS; Clock clock.Clock; Version string }`. `func New(d Deps) http.Handler`:
   - `/api/auth/*` → `Auth.Routes`, not gated;
   - `GET /healthz` → 200 `ok`, not gated;
   - every other `/api/*` → `Gate` around the API mux; an unknown API route answers 404 JSON;
   - everything else → the app: the file from `UI` when it exists (`/assets/*` with `Cache-Control: public, max-age=31536000, immutable`), otherwise `index.html` with `Cache-Control: no-cache`, so deep links work.
3. **`internal/api/routes.go`**: the one function the slices append their routes to (shared, append-only).
4. **JSON helpers** in `internal/api/json.go`: `writeJSON(w, status, v)`; `readJSON(r, v) error` (1 MB limit, unknown fields refused, 400 `bad_json`); the error shape `{"error": {"code": "...", "message": "..."}}` and, for validation, 422 `{"error": {"code": "invalid", "fields": {"name": "Say what this agent is for."}}}`; helpers for 400, 404, 409, 422 and 500. A 500 logs the error once with `slog` and answers a generic message.
5. **Agent routes.** `s.agent(func(w http.ResponseWriter, r *http.Request, a *app.App, svc app.Services))` resolves `r.PathValue("id")` through `Agents`; an unknown ID answers 404 `no_such_agent`.
6. **Secrets.** `type SecretState struct { Set bool `json:"set"`; UpdatedAt *time.Time `json:"updated_at,omitempty"` }`: the only shape in which a secret ever appears (R8-5).
7. **Test helpers** in `internal/api/apitest`: a fake `Agents` over given instances; `CrossAgent(t, h http.Handler, path string, idA, idB, markerOfA string)`, which asserts that the path with B's ID never returns A's marker; `JSON(t, rec, &v)`.

## Interfaces
- **Consumes:** `auth.Service.Gate` and `Routes` (CO-151) and `webui.Dist` (CO-152), both through `Deps` only, so this task builds and tests on fakes without waiting for them; `fleet.Store`; `app.App`.
- **Produces:** `api.New`, `api.Deps`, `api.Agents`, the helpers above, `apitest`, `app.Services`, `(*app.App).Services`.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- No router library: `net/http`'s patterns. No JSON library beyond `encoding/json`.

## Ownership
May edit the paths in `owns`, and append to `internal/app/wire.go`. Ask before touching anything else.

## Acceptance
- [ ] `TestUnknownAgentIs404`, `TestUnknownApiRouteIs404JSON`, `TestApiGoesThroughGate`, `TestAuthRoutesAndHealthzSkipGate`.
- [ ] `TestDeepLinkServesIndexHtml`, `TestAssetsAreCachedIndexIsNot`.
- [ ] `TestBodyOver1MBRefused`, `TestUnknownFieldRefused`, `TestInternalErrorHidesDetail`.
- [ ] `TestCrossAgentHelperCatchesALeak` (the helper fails on a handler that leaks).
- [ ] `TestServicesMatchesWhatTheScreensUse` (every field set after `Build`).
- [ ] `make verify` is green.

## References
architecture-web.md §9, §6.7
