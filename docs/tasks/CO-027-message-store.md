---
id: CO-027
title: Message store and body rules
milestone: R1
wave: 3
priority: P0
size: S
area: message
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-002, CO-004]
owns: [internal/message/**]
---

## Context
Drafting, approval, the sequence runner and the inbox all read and write the `messages` table, and both drafted sequences and drafted replies must end with the same footer and pass the same checks before they can reach the approval queue ([PRD §5.3](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation), [§5.7](../PRD.md#57-what-the-bot-may-say)). This small package holds what they share. Read [architecture §3.1 `message`](../architecture.md#31-exported-interfaces), [§4](../architecture.md#4-database) and [§9](../architecture.md#9-invariants) (invariant 5).

## Target
`internal/message/store.go`, `internal/message/footer.go`, `internal/message/validate.go`.

## Change
1. **Store.** `Insert`, `InsertTx`, `Get`, `Update`, `SetStatus`, `ListByLead` (oldest first), `ListByEnrollment` (by step number), `ListByStatus` (oldest `scheduled_at` first), `FindByExternalID`. Zero times and zero ids are stored as `NULL`. `SetStatus` rejects a status that is not in architecture §4's list.
2. **`Footer(p)`** returns exactly this text, with the profile's values, and a leading blank line:

   ```

   <Name>
   <BusinessName>
   <BusinessAddress>

   If you'd rather not hear from me, reply with "stop" and I won't contact you again.
   ```

   Lines whose value is empty are omitted. The opt-out sentence is fixed copy and exported as `OptOutLine`.
3. **`Validate(body, p, leadWebsite)`** returns a list of problems; empty means the body may be sent. It reports:
   - an empty body, or one over 2,000 characters;
   - any HTML tag;
   - a URL whose host is not the profile's `BookingURL` host, a portfolio item's host, or the lead's own website host;
   - any email address (bodies never contain addresses);
   - a bracket or brace placeholder such as `[Name]`, `{{company}}` or `<insert …>`;
   - a money amount (a number next to `$`, `€`, `£`, `USD`, `EUR`, `GBP`, `AUD`, `CAD` or `NZD`) that is not one of the `From` or `To` values in the profile's price ranges;
   - the opt-out sentence (the footer is added by code afterwards, once).
4. **`WordCount(s string) int`** for the 90-word rule the drafter applies to step 1.

## Interfaces
- **Consumes:** `*sql.DB`, `clock.Clock`, `settings.OwnerProfile`, the `messages` table.
- **Produces:** everything under `// message` in architecture §3.1, plus `message.OptOutLine`, `message.WordCount`, and one constant per status and direction.

## Constraints
- `Validate` is deterministic and makes no model or network call.
- The footer wording changes only through a docs PR to the PRD; it is what recipients rely on to opt out.

## Ownership
May edit `internal/message/**`.

## Acceptance
- [ ] `TestInsertGetRoundTrip`, with zero times stored as `NULL`.
- [ ] `TestSetStatusRejectsUnknownStatus`.
- [ ] `TestListByEnrollmentOrdersBySteps`; `TestFindByExternalID`.
- [ ] `TestFooterGolden`: full profile, and a profile with an empty `BusinessName`.
- [ ] `TestValidate`: one table test with one row per problem above, plus a clean body that returns none.
- [ ] `TestValidateAllowsOwnAndLeadURLsOnly`.
- [ ] `TestValidateAllowsPricesFromProfileOnly`: profile range 1,500–4,000 USD; `$1,500` passes, `$999` is reported.
- [ ] `TestWordCount`.

## References
[PRD §5.3, §5.7](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation) · [architecture §9](../architecture.md#9-invariants)
