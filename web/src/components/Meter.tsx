import type { ReactNode } from "react";
import { count } from "../lib/format";

/**
 * Meter is progress against a cap: the fill is the true ratio. Orange marks
 * the screen's main limit; muted is grey, for everything else.
 */
export function Meter({
  label,
  value,
  max,
  caption,
  muted,
}: {
  label: string;
  value: number;
  max: number;
  caption?: ReactNode;
  muted?: boolean;
}) {
  return (
    <div className="grid min-w-0 gap-1.5">
      <div className="flex justify-between gap-2 tabular-nums">
        <span>{label}</span>
        <span>
          {caption ?? (
            <>
              {count(value)} <span className="text-muted">of {count(max)}</span>
            </>
          )}
        </span>
      </div>
      <MeterBar label={label} value={value} max={max} muted={muted} />
    </div>
  );
}

/** MeterBar is the meter's bar alone, for a figure that already shows its value and cap. */
export function MeterBar({ label, value, max, muted }: { label: string; value: number; max: number; muted?: boolean }) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  return (
    <div
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={max}
      aria-valuenow={value}
      className="h-1.5 overflow-hidden rounded-full bg-active"
    >
      <div className={`h-full rounded-full ${muted ? "bg-chart-grey" : "bg-chart-1"}`} style={{ width: `${pct}%` }} />
    </div>
  );
}
