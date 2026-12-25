import type { ReactNode } from "react";
import { Panel } from "../../components/Panel";
import { Label } from "../../components/ui/label";

/** Block is one titled part of a form screen: what it is on the left, its controls in a card on the right. */
export function Block({ title, desc, children }: { title: string; desc: ReactNode; children: ReactNode }) {
  return (
    <section className="grid gap-4 border-t border-rule py-6 first:border-t-0 frame:grid-cols-[minmax(0,280px)_minmax(0,1fr)] frame:gap-8">
      <div>
        <h2 className="text-section font-semibold">{title}</h2>
        <div className="mt-1 grid gap-2 text-muted">{desc}</div>
      </div>
      <Panel className="grid content-start gap-4">{children}</Panel>
    </section>
  );
}

/** AreaField is a labelled textarea with the server's message for it, or a quiet hint, beneath. */
export function AreaField({
  id,
  label,
  value,
  onChange,
  error,
  hint,
  mono,
  rows = 3,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  error?: string;
  hint?: ReactNode;
  mono?: boolean;
  rows?: number;
}) {
  return (
    <div className="grid min-w-0 gap-2">
      <Label htmlFor={id}>{label}</Label>
      <textarea
        id={id}
        name={id}
        rows={rows}
        value={value}
        spellCheck={mono ? false : undefined}
        onChange={(e) => onChange(e.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error` : undefined}
        className={`w-full rounded-control border border-control bg-surface px-3 py-2 text-body outline-none focus-visible:outline-2 focus-visible:outline-accent aria-[invalid]:border-negative ${mono ? "font-mono" : ""}`}
      />
      {error ? (
        <p id={`${id}-error`} role="alert" className="text-small text-negative">
          {error}
        </p>
      ) : (
        hint && <p className="text-small text-muted">{hint}</p>
      )}
    </div>
  );
}
