import { useLayoutEffect, useRef, useState } from "react";
import { count } from "../lib/format";

/** A note marks one bar with a label above the plot, such as the day a campaign started. */
export interface Annotation {
  at: number;
  label: string;
}

// Round ticks (steps of 1, 2, 2.5 or 5 × 10^n) whose top sits above the largest value (charts.js ticks()).
function ticks(max: number, wanted = 4): number[] {
  if (max <= 0) max = 1;
  const raw = max / wanted;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? 10 * mag;
  let hi = Math.ceil(max / step) * step;
  if (hi <= max) hi += step;
  const out: number[] = [];
  for (let v = 0; v <= hi + step / 2; v += step) out.push(+v.toFixed(10));
  return out;
}

// shortcut: text widths are estimated from the character count, not measured; measure them if labels start to collide.
const textWidth = (s: string, size: number) => s.length * size * 0.56;

/**
 * BarsChart is one series of bars (charts.js bars()): one highlighted bar in
 * the brand hue, the rest muted, a dashed reference line such as a cap, and
 * notes above the plot. Grid lines are quiet and the figures tabular.
 */
export function BarsChart({
  labels,
  values,
  highlight,
  reference,
  annotations = [],
  height = 200,
  format = count,
}: {
  labels: string[];
  values: number[];
  highlight?: number;
  reference?: { value: number; label: string };
  annotations?: Annotation[];
  height?: number;
  format?: (v: number) => string;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(600);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.max(240, e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const h = height;
  const yt = ticks(Math.max(...values, reference?.value ?? 0));
  const top = yt[yt.length - 1];
  const padL = 12 + Math.max(...yt.map((v) => textWidth(format(v), 12)));
  const padB = 26;
  const padT = annotations.length ? 26 : 8;
  const band = (w - padL) / values.length;
  const bw = Math.max(2, band * 0.62);
  const x = (i: number) => padL + band * i + band / 2;
  const y = (v: number) => padT + (h - padT - padB) * (1 - v / top);

  // Every k-th label, counted back from the last so the latest period is always named.
  const longest = Math.max(...labels.map((l) => l.length));
  const fits = Math.max(2, Math.min(8, Math.floor((w - padL) / (longest * 7 + 18))));
  const k = Math.ceil(labels.length / fits);
  const max = Math.max(...values);

  return (
    <div ref={box} className="relative min-w-0">
      <svg
        viewBox={`0 0 ${w} ${h}`}
        width="100%"
        height={h}
        role="img"
        aria-label={`${labels.length} bars from ${labels[0]} to ${labels[labels.length - 1]}; highest ${format(max)}`}
        className="block overflow-visible tabular-nums"
      >
        {yt.map((v) => (
          <g key={v}>
            <line x1={padL} x2={w} y1={y(v)} y2={y(v)} stroke="var(--grid)" shapeRendering="crispEdges" />
            <text x={padL - 8} y={y(v) + 4} textAnchor="end" fontSize={12} fill="var(--muted)">
              {format(v)}
            </text>
          </g>
        ))}
        {labels.map(
          (l, i) =>
            (labels.length - 1 - i) % k === 0 && (
              <text key={i} x={x(i)} y={h - padB + 18} textAnchor="middle" fontSize={12} fill="var(--muted)">
                {l}
              </text>
            ),
        )}
        {values.map((v, i) => (
          <rect
            key={i}
            x={x(i) - bw / 2}
            y={y(v)}
            width={bw}
            height={Math.max(0, y(0) - y(v))}
            fill={i === highlight ? "var(--chart-1)" : "var(--chart-muted)"}
            shapeRendering="crispEdges"
          >
            <title>{`${labels[i]}: ${format(v)}`}</title>
          </rect>
        ))}
        {reference && (
          <g>
            <line
              x1={padL}
              x2={w}
              y1={y(reference.value)}
              y2={y(reference.value)}
              stroke="var(--muted)"
              strokeDasharray="4 4"
              opacity={0.7}
            />
            <text x={w} y={y(reference.value) - 5} textAnchor="end" fontSize={11} fill="var(--muted)">
              {reference.label}
            </text>
          </g>
        )}
        {annotations.map((a) => {
          const right = x(a.at) + textWidth(a.label, 11) > w;
          return (
            <g key={a.at}>
              <line x1={x(a.at)} x2={x(a.at)} y1={padT - 16} y2={y(values[a.at]) - 4} stroke="var(--muted)" opacity={0.45} />
              <text x={x(a.at) + (right ? -4 : 4)} y={padT - 9} textAnchor={right ? "end" : "start"} fontSize={11} fill="var(--muted)">
                {a.label}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}
