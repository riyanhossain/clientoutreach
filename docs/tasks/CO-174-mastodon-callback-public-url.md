---
id: CO-174
title: The Mastodon callback follows the Postiz public address (micro-task)
milestone: R8
wave: 50
priority: P1
size: S
area: fleet
difficulty: D1
profile: copilot-auto
reviewers: []
depends_on: [CO-160]
owns: [internal/fleet/publish/mastodon.go, internal/fleet/publish/mastodon_test.go, internal/fleet/publish/publish.go, internal/fleet/publish/publish_test.go, internal/fleet/publish/env_test.go, internal/fleet/publish/export_test.go, internal/fleet/app/wire.go, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go, docs/runbooks/social-publishing.md, internal/api/publishing_test.go]
---

## Context
CO-160 (#485) made `OUTREACH_POSTIZ_PUBLIC_URL` Postiz's public origin. The default is `http://localhost:7809`; on a server it is the Postiz domain. Postiz builds its own Mastodon redirect from `FRONTEND_URL`, which follows that variable. But `internal/fleet/publish/mastodon.go` still registers the Mastodon app with the constants `mastodonRedirectURI` (`http://localhost:7809/integrations/social/mastodon`) and `mastodonWebsite` (`http://localhost:7809`). So on a server, Mastodon's sign-in return goes to `localhost` and fails.

## Target
`internal/fleet/publish`, its constructor's one caller, and the runbook line.

## Change
1. `publish.New` takes the Postiz public URL as a new argument. `registerMastodonApp` sends `<public URL>/integrations/social/mastodon` as `redirect_uris` and `<public URL>` as `website`. The two constants go.
2. `fleetapp.Config` gains `PostizPublicURL` (`OUTREACH_POSTIZ_PUBLIC_URL`). `cmd/outreach/fleet.go` fills it with `envOr("OUTREACH_POSTIZ_PUBLIC_URL", "http://localhost:7809")`, and `wire.go` passes it to `publish.New`.
3. The test that pins the URL now checks it follows the configured address.
4. `docs/runbooks/social-publishing.md`: the Mastodon step names the variable. It also says that an app registered on a computer keeps its `localhost` callback, so after a move to a server the owner presses **Save Mastodon server** again to register a new one.

Nothing else changes.

## Constraints
- Touch only the paths in `owns`.
- Never contact a real person or a live account. Tests use the existing fakes; no real Mastodon instance.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMastodonAppUsesThePostizPublicURL` (or similar): with `https://postiz.example.com`, the registration sends `https://postiz.example.com/integrations/social/mastodon` and `https://postiz.example.com`.
- [ ] With the variable unset, the registration still sends today's `http://localhost:7809` values.
- [ ] `make verify` is green.

## References
CO-160 #485 · architecture-web §8
