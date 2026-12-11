/** A step of a sequence on its day, counted from the strip's start. */
export interface Step {
  day: number;
  kind: "sent" | "planned" | "reply" | "cancelled";
  label: string;
  /** tag is a short caption under the mark, such as a date. */
  tag?: string;
}

const width = 300;
const pad = 8;
const y = 16;

/**
 * SequenceStrip is the product's own element: one line of days with a mark
 * per step. Sent is a filled dot, planned a hollow one, a reply a diamond in
 * the brand hue, cancelled a cross, and today a thin line in the brand hue.
 */
export function SequenceStrip({ days, steps, today }: { days: number; steps: Step[]; today?: number }) {
  const x = (d: number) => pad + (d / days) * (width - 2 * pad);
  return (
    <svg
      viewBox={`0 0 ${width} 44`}
      role="img"
      aria-label={steps.map((s) => s.label).join("; ")}
      className="h-auto w-full overflow-visible"
    >
      <line x1={pad} x2={width - pad} y1={y} y2={y} stroke="var(--border)" strokeWidth={2} />
      {today != null && (
        <line x1={x(today)} x2={x(today)} y1={y - 11} y2={y + 9} stroke="var(--chart-1)" strokeWidth={1} />
      )}
      {steps.map((s, i) => (
        <StepMark key={i} step={s} cx={x(s.day)} />
      ))}
      {steps.map(
        (s, i) =>
          s.tag && (
            <text
              key={i}
              x={x(s.day)}
              y={y + 24}
              textAnchor={s.day === 0 ? "start" : s.day === days ? "end" : "middle"}
              fontSize={11}
              fill="var(--muted)"
            >
              {s.tag}
            </text>
          ),
      )}
    </svg>
  );
}

function StepMark({ step, cx }: { step: Step; cx: number }) {
  const title = <title>{step.label}</title>;
  switch (step.kind) {
    case "sent":
      return <circle cx={cx} cy={y} r={5} fill="var(--text)">{title}</circle>;
    case "planned":
      return (
        <circle cx={cx} cy={y} r={4.5} fill="var(--surface)" stroke="var(--text)" strokeWidth={1.5}>
          {title}
        </circle>
      );
    case "reply":
      return (
        <rect x={cx - 5} y={y - 5} width={10} height={10} rx={1.2} transform={`rotate(45 ${cx} ${y})`} fill="var(--chart-1)">
          {title}
        </rect>
      );
    case "cancelled":
      return (
        <path
          d={`M${cx - 4} ${y - 4}l8 8M${cx + 4} ${y - 4}l-8 8`}
          stroke="var(--muted)"
          strokeWidth={1.5}
          strokeLinecap="round"
        >
          {title}
        </path>
      );
  }
}
