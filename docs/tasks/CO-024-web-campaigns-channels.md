---
id: CO-024
title: Campaign and channel screens
milestone: R1
wave: 6
priority: P1
size: M
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-008, CO-014, CO-016, CO-019]
owns: [internal/web/campaigns*.go, internal/web/channels*.go, internal/web/templates/campaigns/**, internal/web/templates/channels/**]
---

## Context
The owner sets up a campaign (where to hunt, who to contact, what to say) and checks that the email channel is healthy from these screens. The full campaign comparison and experiment screens come in release 4; this task builds setup and status only ([PRD §5.1](../PRD.md#51-who-to-target), [§7.2](../PRD.md#72-screens)). Read [architecture §8](../architecture.md#8-web).

## Target
`internal/web/campaigns.go`, `internal/web/channels.go`, `internal/web/templates/campaigns/`, `internal/web/templates/channels/`.

## Change
1. **`GET /campaigns`.** Each campaign with its status and enrolment counts by status.
2. **`GET /campaigns/{id}`, `POST /campaigns`, `POST /campaigns/{id}`.** One form for creating and editing:
   - name, segment, daily cap, minimum score, status (`draft`, `active`, `paused`);
   - **areas** for the map-data source: a place name and country, with a "Find" button that calls `osm.ResolveArea` and stores the returned area; a place that cannot be found shows a message and is not saved;
   - **categories** as `key=value` rows, with a short list of common examples to pick from;
   - **countries:** a multi-select limited to the 35 in settings, each showing its email mode; a country whose mode is `off` is marked "no email will be sent here";
   - **steps:** day offset and brief for each;
   - **variants:** name, brief and an active switch.

   Validation errors from `campaign.Save` are shown next to their fields with the entered values kept.
3. **Activating.** Setting status to `active` shows, but does not block on, warnings for: an incomplete owner profile, no model set for `score` or `draft`, an email channel that is not `ok`, and no country with a sendable mode.
4. **Campaign detail** also shows per variant: enrolled, sent, replied and positive counts. Counts only; no percentages until the experiment screen in release 4 defines them.
5. **`GET /channels`.** For email: status and reason, last success, today's sends against today's cap (showing the ramp value), and a **Test connection** button (`POST /channels/email/test`) that calls `Health` and shows the result. It never sends a message. Below it, bounces and stop requests per day for the last 14 days (counted from messages classified `bounce` and `stop`), since those are the only early warnings of a reputation problem the mailbox gives ([PRD §10](../PRD.md#10-risks)).
6. **Unresolved sends.** A list from `guard.Unresolved` with the lead, the message and when it was attempted, and two buttons per entry: "It was sent" (`guard.Confirm` with an empty external id, message → `sent`) and "It was not sent" (`guard.Fail`, message → `scheduled` at the next slot). The page says to check the Sent folder first.
7. **Resume.** `POST /channels/{name}/resume` calls `guard.ResumeChannel`.
8. Append Campaigns and Channels to `nav.go`, routes to `routes.go`, and `Campaigns`, `OSM`, `Email` to `Deps`.

## Interfaces
- **Consumes:** `campaign.Service` (`Save`, `Get`, `List`, `Counts`), `osm.Source.ResolveArea`, `settings.Store` (`Countries`, `Profile`, `ModelFor`, `CapFor`), `safety.Guard` (`ChannelState`, `Unresolved`, `Confirm`, `Fail`, `ResumeChannel`, `NextSlot`), `channel.Channel.Health`, `message.Store`.
- **Produces:** the campaign and channel routes in architecture §8.

## Constraints
- **Match the approved design:** `campaign.html` and `channels.html` in `design/out/` ([design README](../../design/README.md)). Layout, wording, the sequence strip and the tokens come from there. Where the design and this task's Acceptance differ, Acceptance wins; say so in the PR.
- The channel screen never shows or accepts credentials; it says they live in `secrets.env`.
- "Test connection" must not send mail under any circumstances.
- Campaign names, briefs and place names are escaped.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestCreateCampaignWithDefaultsShowsThreeSteps`.
- [ ] `TestCampaignValidationErrorsKeepEnteredValues`.
- [ ] `TestFindAreaStoresResolvedArea`; `TestUnknownAreaShowsMessage` (fake Nominatim).
- [ ] `TestCountryWithEmailOffIsMarked`.
- [ ] `TestActivationWarningsAreShownButDoNotBlock`.
- [ ] `TestCampaignDetailShowsVariantCountsWithoutPercentages`.
- [ ] `TestChannelsPageShowsStatusAndRampCap`.
- [ ] `TestTestConnectionCallsHealthAndSendsNothing`: the fake SMTP server receives no message.
- [ ] `TestResolveUnresolvedAsSentAndAsNotSent`.
- [ ] `TestResumeChannel`.
- [ ] Screenshots of the campaign form and the channel screen, light and dark, in the PR, each beside its design file.

## References
[PRD §5.1, §6.4, §7.2](../PRD.md#51-who-to-target) · [architecture §8](../architecture.md#8-web)
