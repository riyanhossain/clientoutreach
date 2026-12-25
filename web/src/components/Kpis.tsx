import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { MeterBar } from "./Meter";

/**
 * A KPI is a label above a figure, with the figure's total and a note under
 * it. icon sits in a tinted square; tone "positive" colours the figure green,
 * a fixed meaning the server's data carries (positive replies are good news);
 * meter draws value against max, grey when muted.
 */
export interface Kpi {
  label: string;
  value: ReactNode;
  of?: ReactNode;
  note?: ReactNode;
  icon?: LucideIcon;
  tone?: "positive";
  meter?: { value: number; max: number; muted?: boolean };
}

// The icon's square takes the card's colour: green for good news, orange beside the screen's main limit.
function iconTint(k: Kpi) {
  if (k.tone === "positive") return "bg-pill-positive text-positive";
  if (k.meter && !k.meter.muted) return "bg-accent-tint text-accent";
  return "bg-raised text-muted";
}

/** Kpis is a row of metric cards: four across from the frame width, two on a phone, one below 560 px. */
export function Kpis({ items, label }: { items: Kpi[]; label: string }) {
  return (
    <section aria-label={label} className="grid gap-2.5 min-[560px]:grid-cols-2 frame:grid-cols-4 frame:gap-4">
      {items.map((k) => (
        <div
          key={k.label}
          className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] content-start gap-x-3 gap-y-1 rounded-card border bg-surface p-3.5 frame:min-h-33 frame:p-5"
        >
          <div className="col-start-1 text-muted">{k.label}</div>
          {k.icon && (
            <div className={`col-start-2 row-span-2 row-start-1 grid size-8 place-items-center rounded-control frame:size-10 ${iconTint(k)}`}>
              <k.icon aria-hidden="true" className="size-4.5" strokeWidth={1.75} />
            </div>
          )}
          <div className={`col-start-1 text-kpi font-medium tabular-nums ${k.tone === "positive" ? "text-positive" : ""}`}>
            {k.value}
            {k.of && <small className="ml-1 text-section font-normal text-muted">of {k.of}</small>}
          </div>
          {k.meter && (
            <div className="col-span-full mt-2.5">
              <MeterBar label={k.label} value={k.meter.value} max={k.meter.max} muted={k.meter.muted} />
            </div>
          )}
          {k.note && <div className="col-span-full mt-1.5 text-small text-muted">{k.note}</div>}
        </div>
      ))}
    </section>
  );
}
