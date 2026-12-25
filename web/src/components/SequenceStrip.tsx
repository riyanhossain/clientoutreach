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
// shortcut: a tag's width is guessed from its length at 11px; measuring would need the DOM
const charWidth = 6.5;
const tagGap = 6;

/**
 * SequenceStrip is the product's own element: one line of days with a mark
 * per step. Sent is a filled dot, planned a hollow one, a reply an orange
 * diamond, cancelled a cross, and today a thin orange line.
 */
export function SequenceStrip({ days, steps, today }: { days: number; steps: Step[]; today?: number }) {
  const x = (d: number) => pad + (d / days) * (width - 2 * pad);
  const anchor = (d: number) => (d === 0 ? "start" : d === days ? "end" : "middle");
  // A tag that would run into the one before it on the first line drops to a second line.
  let end = -Infinity;
  const rows = steps.map((s) => {
    if (!s.tag) return 0;
    const w = s.tag.length * charWidth;
    const left = { start: x(s.day), middle: x(s.day) - w / 2, end: x(s.day) - w }[anchor(s.day)];
    if (left < end + tagGap) return 1;
    end = left + w;
    return 0;
  });
  return (
    <svg
      viewBox={`0 0 ${width} ${rows.includes(1) ? 56 : 44}`}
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
              y={y + 24 + rows[i] * 12}
              textAnchor={anchor(s.day)}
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
