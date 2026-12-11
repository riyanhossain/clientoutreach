import { count, money } from "../../lib/format";

/**
 * costLabel is a row's cost. Calls whose reply carried no cost are stored as
 * zero, so a row with any says "cost unknown" rather than a sum that looks complete.
 */
export function costLabel(costMicros: number, costUnknownCalls: number): string {
  const cost = money(costMicros / 1_000_000);
  if (!costUnknownCalls) return cost;
  return costMicros ? `${cost} + cost unknown` : "cost unknown";
}

/** costUnknownNote is the one sentence saying the budget cannot count calls of unknown cost. */
export function costUnknownNote(calls: number): string {
  return calls === 1
    ? "1 model call came back without a cost, so the daily budget cannot count it."
    : `${count(calls)} model calls came back without a cost, so the daily budget cannot count them.`;
}
