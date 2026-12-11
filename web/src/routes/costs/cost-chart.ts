export interface SpendDay {
  date: string;
  cost_micros: number;
}

export interface SpendBar extends SpendDay {
  x: number;
  height: number;
}

export function spendBars(days: SpendDay[]): { bars: SpendBar[]; max: number } {
  const maxCost = Math.max(0, ...days.map((day) => day.cost_micros));
  const step = niceStep(maxCost / 3);
  const max = step * 3;
  return {
    max,
    bars: days.map((day, index) => ({
      ...day,
      x: 54 + index * (900 / Math.max(days.length - 1, 1)),
      height: max === 0 ? 0 : (day.cost_micros / max) * 180,
    })),
  };
}

function niceStep(value: number): number {
  if (value <= 0) return 10_000;
  const magnitude = 10 ** Math.floor(Math.log10(value));
  for (const factor of [1, 2, 5, 10]) {
    if (magnitude * factor >= value) return magnitude * factor;
  }
  return magnitude * 10;
}
