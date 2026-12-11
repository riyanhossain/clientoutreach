// Numbers and times as every screen shows them: English, tabular, a true minus.

const MINUS = "−";
const dollars = new Intl.NumberFormat("en", { style: "currency", currency: "USD" });
const whole = new Intl.NumberFormat("en", { maximumFractionDigits: 0 });
const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto" });

/** money shows dollars with two decimals: 0.14 → "$0.14". */
export const money = (v: number) => dollars.format(v);

/** count shows a whole number with separators: 12345 → "12,345". */
export const count = (v: number) => whole.format(v);

/** signed shows a change with its sign: "+2", "0", "−1". */
export const signed = (v: number) => (v > 0 ? "+" : v < 0 ? MINUS : "") + count(Math.abs(v));

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["minute", 60],
  ["hour", 60 * 60],
  ["day", 24 * 60 * 60],
];

/** relativeTime says how long ago (or how soon) at is from now: "5 minutes ago", "yesterday". */
export function relativeTime(at: Date | string, now: Date): string {
  const seconds = (new Date(at).getTime() - now.getTime()) / 1000;
  if (Math.abs(seconds) < 60) return relative.format(0, "second");
  let unit = steps[0];
  for (const s of steps) if (Math.abs(seconds) >= s[1]) unit = s;
  return relative.format(Math.round(seconds / unit[1]), unit[0]);
}
