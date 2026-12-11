export interface CampaignRate {
  count: number;
  of: number;
  low: number;
  high: number;
  words: string;
}

export function formatMoney(micros: number): string {
  if (micros === 0) return "$0.00";
  return `$${(micros / 1_000_000).toFixed(2)}`;
}

export function positiveNote(positive: number): string {
  return positive === 0 ? "0 positive yet" : `${positive} positive`;
}

export function statusLabel(status: string): string {
  if (status === "active") return "Active";
  if (status === "paused") return "Paused";
  return "Draft";
}
