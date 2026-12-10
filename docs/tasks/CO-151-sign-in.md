---
id: CO-151
title: Sign-in: one owner account, sessions and the gate
milestone: R8
wave: 47
priority: P0
size: L
area: auth
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-149]
owns: [internal/auth/**, cmd/outreach/auth*.go]
---

## Context
R8 makes Outreach a web app the owner can run on a server ([architecture-web.md](../architecture-web.md)). One owner account with a password replaces the owner key and its `?key=` link, on every install (decisions 2 and 9). Every data route passes through one gate (R8-3). Read §7 and §8 before starting.

## Target
A new package `internal/auth` and two commands, `outreach setup-link` and `outreach reset-password`.

## Change
1. **Storage.** Its own SQLite database, `auth.Open(ctx, path string, clk clock.Clock, cfg Config) (*Service, error)`, opened at `<data dir>/auth.db` by the caller (CO-155), with its own embedded migrations and these tables: `owner` (one row: `email`, `password_hash`, `salt`, `iterations`, `created_at`, `password_changed_at`), `setup` (`code_hash`, `created_at`), `sessions` (`token_hash` primary key, `host`, `created_at`, `last_seen_at`, `expires_at`), `sign_in_failures` (`addr`, `at`). `Config{PublicURL string}`.
2. **The setup link.** `SetupLink(ctx) (link string, ok bool, err error)`: while no owner exists, makes a new code (32 bytes from `crypto/rand`, base64url), stores only its SHA-256, and returns `<base>/setup?code=<code>`; each call replaces the previous code. `ok` is false once the owner exists. `<base>` is `PublicURL`, or `http://127.0.0.1:7878` when it is empty.
3. **The owner.** `CreateOwner(ctx, code, email, password string) (token string, err error)` compares the code's hash in constant time, needs an `@` in the email and 12 to 256 characters of password, creates the owner, clears the code and returns a session (the owner is signed in at once). Errors: `ErrOwnerExists`, `ErrBadCode`, `ErrWeakPassword`.
4. **Passwords.** PBKDF2-HMAC-SHA256 from the standard library's `crypto/pbkdf2`, 600,000 iterations, a 16-byte salt; the iteration count is stored with the hash.
5. **Sign-in.** `SignIn(ctx, email, password, addr string) (token string, err error)`. A wrong email and a wrong password give the same `ErrBadCredentials` and take the same time (hash the password even when the email is wrong). After 5 failures from one `addr` within 15 minutes, that address gets `ErrThrottled` for 15 minutes from the fifth failure; other addresses are unaffected; a success clears that address's failures.
6. **Sessions.** A token is 32 random bytes, base64url; only its SHA-256 is stored, with the request's host. It expires 30 days after creation; `last_seen_at` is updated at most once an hour. `Session(ctx, token string) (bool, error)`, `SignOut(ctx, token)`, `ChangePassword(ctx, token, old, new string)` (ends every other session), `ResetPassword(ctx, new string)` (ends every session), and `IssueSession(ctx, host string) (string, error)` for the Postiz hand-off (§8, used by CO-160 from an already signed-in request).
7. **The cookie.** `auth.CookieName = "outreach_session"`: `HttpOnly`, `SameSite=Lax`, `Path=/`, `Max-Age` 30 days, `Secure` only when `PublicURL` starts with `https://`.
8. **`(*Service).Gate(next http.Handler) http.Handler`** (R8-3): answers 401 `{"error":{"code":"signed_out"}}` without a valid session; for `POST`, `PUT`, `PATCH` and `DELETE` the `Origin` must equal the expected origin (`PublicURL`'s, or `http://127.0.0.1:7878` and `http://localhost:7878` when it is empty), otherwise 403 `cross_origin`; every response gets `X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'` and `Cache-Control: no-store`.
9. **`(*Service).Routes(mux *http.ServeMux)`**, not behind the gate but with the same origin rule on changes:
   - `POST /api/auth/setup` `{code, email, password}` → 201 and the cookie;
   - `POST /api/auth/sign-in` `{email, password}` → 204 and the cookie; 401 `bad_credentials`; 429 `throttled`;
   - `POST /api/auth/sign-out` → 204, cookie cleared;
   - `GET /api/auth/me` → 200 `{"email": ...}`, or 401 `{"error": {"code": "signed_out"}, "setup_needed": true|false}`;
   - `GET /api/auth/check` → 204 or 401, for a proxy's forward auth (§8);
   - `POST /api/auth/password` `{old, new}` → 204.
10. **The client address.** `ClientAddr(r *http.Request, cfg Config) string`: with `PublicURL` set and the connection coming from a private or loopback address (the proxy), the last `X-Forwarded-For` entry; otherwise the connection's address.
11. **Commands** in `cmd/outreach/auth.go`, appended to the command switch in `cmd/outreach/main.go` (append-only there): `outreach setup-link` prints the link, or "An owner account exists. Sign in at <base>."; `outreach reset-password` reads the new password twice from the terminal without echo (`golang.org/x/term`; justify it in the PR) and resets.

## Interfaces
- **Consumes:** `clock.Clock`; nothing from other R8 tasks.
- **Produces:** `auth.Open`, `auth.Config`, `auth.Service` and its methods above, `auth.CookieName`, `auth.ClientAddr`, `ErrOwnerExists`, `ErrBadCode`, `ErrWeakPassword`, `ErrBadCredentials`, `ErrThrottled`. CO-152 builds the Sign-in and Setup screens on the routes in step 9; CO-153 mounts `Routes` and `Gate`; CO-155 opens it.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- Standard library crypto only (`crypto/pbkdf2`, `crypto/rand`, `crypto/subtle`, `crypto/sha256`). No email is ever sent: there is no reset email.
- Never log a password, a code, a token or an email address. No error message says whether an email exists.
- Time comes from the clock.

## Ownership
May edit the paths in `owns`, and append to `cmd/outreach/main.go`'s command switch and `go.mod`/`go.sum`. Ask before touching anything else.

## Acceptance
- [ ] `TestSetupCodeCreatesTheOwnerOnce`, `TestEachSetupLinkReplacesThePreviousCode`, `TestSetupRefusedOnceOwnerExists`.
- [ ] `TestShortPasswordRefused`, `TestPasswordStoredAsPBKDF2With600000Iterations`.
- [ ] `TestWrongEmailAndWrongPasswordLookTheSame`.
- [ ] `TestFifthFailureThrottlesThatAddressFor15Minutes` (another address still signs in).
- [ ] `TestSessionExpiresAfter30Days`, `TestChangePasswordEndsOtherSessions`, `TestResetPasswordEndsEverySession`.
- [ ] `TestGateAnswers401WithoutSession`, `TestGateRefusesChangeFromAnotherOrigin`, `TestGateNeverFramed`.
- [ ] `TestCookieSecureOnlyWithHttpsPublicURL`, `TestForwardedForTrustedOnlyFromPrivateProxy`.
- [ ] `TestSetupLinkCommandPrintsLinkOrSignInAddress`.
- [ ] `make verify` is green.

## References
architecture-web.md §7, §8, §13 (R8-3, R8-5)
