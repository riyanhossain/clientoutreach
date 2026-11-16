---
id: CO-040
title: Keys, passwords and connections on screen
milestone: R2
wave: 11
priority: P0
size: L
area: connections
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-032]
owns: [internal/secrets/**, internal/summary/**, internal/settings/mailbox.go, internal/settings/mailbox_test.go, internal/web/fleetapi_test.go, internal/web/connections_fixture_test.go, internal/web/connections_mailbox_test.go, internal/web/connections_internal_test.go, internal/llm/**, internal/channel/email/**, internal/web/connections.go, internal/web/connections_test.go, internal/web/fleetconnect.go, internal/web/fleetconnect_test.go, internal/web/settings.go, internal/web/settings_test.go, internal/web/templates/settings/**]
---

## Context
The product is now for anyone, so nobody may be asked to edit a file ([PRD-v2 §12.2](../PRD-v2.md#122-the-first-run-and-connections)). Version 1 read its model key and mailbox password from a hand-edited file and deliberately had no field for them. This task lets the owner type them into the bot's own screen, keeps them on the owner's machine, and never shows them again. It also lets the bot use any provider that speaks the same interface as OpenRouter, including a model running locally. Read [architecture-fleet §7, §8 and §8.1](../architecture-fleet.md#8-instance-settings-added).

## Target
`internal/secrets/`, `internal/llm/`, `internal/channel/email/`, `internal/web/connections.go`, `internal/web/fleetconnect.go`, the settings templates.

## Change
1. **`secrets.Store`** exactly as architecture-fleet §8.1: one JSON file in the data directory with mode `0600`, written atomically (write a temp file, then rename). `Open` refuses a file readable by group or others.
2. **Used at call time.** The model client and the email channel ask the store for their value on every call or connection, falling back to version 1's secrets file when the store has none. A replaced key works on the next call, with no restart.
3. **Any compatible provider.** Setting `llm_base_url` (default: OpenRouter's). The client sends the same request to that address. With a local address and no key, no `Authorization` header is sent. Cost is recorded as `0` with `cost_unknown` when the provider reports none, as today.
4. **`GET /settings/connections`** as `design/out/connections.html`, in three parts:
   - **The model:** provider address (OpenRouter preselected, or "Other" with an address field), the key as a write-only field ("Set on 17 Nov" with Replace, or "Not set"), and Test.
   - **Mailbox:** the bot's one mailbox with its way, state, today's count and when it was last checked. The table of several mailboxes arrives with the sending pool (R3).
   - **Set up or replace the mailbox:** the three ways with their limits in the design's words; for Gmail the address and app password; for another mailbox its login, password, IMAP and SMTP addresses. "Your own mail server" is shown with its limits and is not selectable until R3.
5. **Tests before saving.** Model test: one tiny request per model in use; report which answered and how long each took. Mailbox test: sign in over IMAP and SMTP without sending anything. A failed test saves nothing and says what failed in plain words (wrong password, address not reachable, app passwords not enabled), never echoing the secret.
6. **`POST /fleet/v1/connections/model` and `/mailbox`** (architecture-fleet §7): the same validation, test and storage, for the fleet's first run. With `"test": true`, only the test runs.
7. **`Summary.Setup`** now reads the store.
8. Add a Connections tab to the settings tabs, as in the design.

## Interfaces
- **Consumes:** `settings.Store`, `config.Secrets` (fallback), `channel.Channel.Health`, the `/fleet/v1/` token check from CO-032.
- **Produces:** everything under `// secrets` in architecture-fleet §8.1, setting `llm_base_url`, the connections routes in architecture-fleet §7 and §11.

## Constraints
- **A secret is write-only.** No response body, template, log line, action detail, error text or test name contains a key or password, in full or in part. The page never pre-fills a secret field.
- Secret fields are submitted only by `POST`, pass the origin rule, and are never placed in a URL.
- The store lives in the bot's own volume; nothing sends a secret to the fleet's database or to another bot.
- Standalone mode and version 1's secrets file keep working unchanged.
- A mailbox test must never send a message.
- Every branch that touches a secret is tested; an untested branch is a blocker.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestStoreWritesAtomicallyWithMode0600`; `TestOpenRefusesWorldReadableFile`; `TestSetRefusesEmptyValue`.
- [ ] `TestStoreValueWinsOverSecretsFile`; `TestFallsBackToSecretsFile`.
- [ ] `TestReplacedKeyIsUsedOnNextCallWithoutRestart`.
- [ ] `TestCustomBaseURLIsCalled`; `TestLocalProviderSendsNoAuthorizationHeader`.
- [ ] `TestConnectionsPageNeverContainsASecret`: set a known key and password, then assert neither appears in the HTML of any settings page.
- [ ] `TestSecretsNeverAppearInLogsActionsOrErrors`: run a failing model test and a failing mailbox test with known secrets and scan the captured logs, the action log and the responses.
- [ ] `TestFailedTestSavesNothing` for the model and for the mailbox.
- [ ] `TestMailboxTestSendsNoMessage`: the fake SMTP server receives none.
- [ ] `TestFleetConnectionCallsStoreAndTest`, and `"test": true` stores nothing.
- [ ] `TestSummarySetupReflectsStore`.
- [ ] `TestOwnMailServerOptionIsShownButNotSelectable`.
- [ ] Screenshots of the screen, light and dark, beside `design/out/connections.html`.

## References
[PRD-v2 §9.4, §12.2](../PRD-v2.md#94-three-ways-to-send-chosen-per-bot) · [architecture-fleet §7, §8.1](../architecture-fleet.md#81-keys-and-passwords) · [design](../../design/README.md)
