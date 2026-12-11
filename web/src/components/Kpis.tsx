import type { ReactNode } from "react";

/** A KPI is a label above a figure, with the figure's total and a note under it. */
export interface Kpi {
  label: string;
  value: ReactNode;
  of?: ReactNode;
  note?: ReactNode;
}

/**
 * Kpis is one container split by rules, no tiles and no icons. The first
 * figure leads, set larger. On a phone the figures go two to a row.
 */
export function Kpis({ items, label }: { items: Kpi[]; label: string }) {
  return (
    <section
      aria-label={label}
      // the 1px gaps show the border colour through, so the rules follow the grid on every width
      className="grid grid-cols-2 gap-px overflow-hidden rounded-card border bg-border frame:auto-cols-fr frame:grid-flow-col frame:grid-cols-none"
    >
      {items.map((k, i) => (
        <div key={k.label} className="bg-surface px-5 py-4 last:odd:col-span-2 frame:last:odd:col-span-1">
          <div className="text-muted">{k.label}</div>
          <div className={`mt-1.5 tabular-nums ${i === 0 ? "text-lead" : "text-kpi"}`}>
            {k.value}
            {k.of && <small className="ml-1 text-[0.55em] text-muted">of {k.of}</small>}
          </div>
          {k.note && <div className="mt-1 text-small text-muted">{k.note}</div>}
        </div>
      ))}
    </section>
  );
}
