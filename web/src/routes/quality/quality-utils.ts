export interface QualityCounts {
  unchanged: number;
  edited: number;
  rejected: number;
  trusted: number;
}

export interface QualityRate {
  count: number;
  of: number;
  words: string;
}

export function qualityTotals(rows: QualityCounts[]): QualityCounts & { decided: number } {
  const totals = rows.reduce(
    (sum, row) => ({
      unchanged: sum.unchanged + row.unchanged,
      edited: sum.edited + row.edited,
      rejected: sum.rejected + row.rejected,
      trusted: sum.trusted + row.trusted,
    }),
    { unchanged: 0, edited: 0, rejected: 0, trusted: 0 },
  );
  return { ...totals, decided: totals.unchanged + totals.edited + totals.rejected };
}

export function qualityRateWords(rate: QualityRate, showRateFrom: number): string {
  return rate.of < showRateFrom ? `${rate.count} of ${rate.of}: too few to say` : rate.words;
}
