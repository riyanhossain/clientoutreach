---
id: CO-127
title: Social work on a bot's screens
milestone: R6
wave: 39
priority: P1
size: M
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-113, CO-119, CO-122, CO-123]
owns: [internal/web/approvals*.go, internal/web/channels*.go, internal/web/leads_detail*.go, internal/web/campaigns*.go, internal/web/templates/**, internal/summary/**]
---

## Context
The owner approves every comment, connection request and message on the bot's Approvals screen, each beside the signal that allows it (R6-5, R6-6). The bot's Channels screen shows its LinkedIn account as the fleet reports it, and turns the channel on only while the account is live. A bot never learns which other bot shares its environment (invariant 11). Names and rules: architecture-fleet §16.7 and §16.9.

## Change
1. **Approvals:** `social` items as in `approvals-social.html`, showing the action in plain words, the signal (the post's quotation and link, the reply, or the accepted request), the draft, and Approve, Edit, Reject and Snooze, with no trust wording.
2. **Channels:** a panel per browser channel, as in `channels.html`:
   - the account's state from the channel's `Health`;
   - "Turn on" (the existing `POST /channels/{name}/resume`), offered only while the account is live;
   - today's comments, requests and messages against the caps;
   - "Shared with another bot" when `Account.Shared` is set.
3. **Lead detail:** the lead's signals, as in `lead.html`.
4. **The campaign form:** a LinkedIn campaign, with source `posts` and its phrases, saved through `campaign.Save`.
5. **`summary`:** `SocialToday` counts today's confirmed browser sends by action, and `NeedsYou.Approvals` counts `social` items.

## Interfaces
- **Consumes:** `channel/browser.Channel.Health`, `fleetclient.Account` (CO-119, CO-112); the approval kind `social` (CO-123); `signals.ListByLead` (CO-112); the `posts` source config (CO-122); `Summary.SocialToday` (CO-112); the designs (CO-113).
- **Produces:** the bot's screens for social work, and `Summary.SocialToday` filled in.

## Constraints
- A lead's or a post's text is escaped; never `template.HTML` on it.
- Plain words: no handles in code form, container names or file paths.
- Screens are proved by screenshots in light and dark.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestApprovalsShowsTheSignalBesideTheDraft`
- [ ] `TestSocialItemHasNoTrustWording`
- [ ] `TestChannelsOffersTurnOnOnlyWhileLive`
- [ ] `TestChannelsNeverNamesTheOtherBot`
- [ ] `TestLeadShowsItsSignals`
- [ ] `TestCampaignFormSavesPhrases`
- [ ] `TestSummaryCountsSocialToday`
- [ ] Screenshots in light and dark, beside the design.
- [ ] `make verify` is green.

## References
PRD-v2 §10 and §13 · architecture-fleet §7, §11 and §16.7–§16.10
