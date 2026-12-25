import type { ReactNode } from "react";

const tones = {
  neutral: "bg-pill-neutral text-pill-neutral-ink",
  positive: "bg-pill-positive text-pill-positive-ink",
  negative: "bg-pill-negative text-pill-negative-ink",
  warning: "bg-pill-warning text-pill-warning-ink",
  // only for an answer the agent drafted for the owner
  accent: "bg-accent-tint text-accent",
};

/** Pill is a status: a pale tint with dark ink of the same hue, one per row. */
export function Pill({ tone = "neutral", dot, children }: { tone?: keyof typeof tones; dot?: boolean; children: ReactNode }) {
  return (
    <span
      className={`inline-flex h-[22px] items-center gap-1.5 rounded-md px-2 text-small font-medium whitespace-nowrap ${tones[tone]}`}
    >
      {dot && <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />}
      {children}
    </span>
  );
}
