import { Clock, FlaskConical, Plus, Trash2 } from "lucide-react";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { addStep, canAddStep, removeAt, setAt, stepWhen } from "./campaign-form";
import { ErrorText, Section, type SectionProps } from "./CampaignFields";

/**
 * StepNo is a step's number in an orange circle. CSS draws the number: it is
 * decoration beside "Email n", so it stays out of the text a row reads as.
 */
export function StepNo({ n, small }: { n: number; small?: boolean }) {
  return (
    <span aria-hidden="true" data-n={n}
      className={`grid flex-none place-items-center rounded-full bg-accent-tint font-semibold text-accent tabular-nums before:content-[attr(data-n)] ${small ? "size-6 text-small" : "mt-3.5 size-7 frame:size-8"}`} />
  );
}

export function Steps({ form, set, errors }: SectionProps) {
  const n = form.steps.length;
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-3xl text-muted">
          {n === 0 ? "No steps: the agent sends the standard three emails over ten days." : `${n} ${n === 1 ? "email" : "emails"} in this sequence.`}
          {" "}Up to three. You write the brief; the agent writes each email from it, the site check and your profile. Any reply stops it. Changing a step or angle sends the campaign back to review all.
        </p>
        {canAddStep(form.steps) && <Button onClick={() => set({ steps: addStep(form.steps) })}><Plus />Add a step</Button>}
      </div>
      {n > 0 && (
        <ol className="grid gap-3.5">
          {form.steps.map((step, i) => {
            const edit = (patch: Partial<typeof step>) => set({ steps: setAt(form.steps, i, { ...step, ...patch }) });
            const when = stepWhen(form.steps, i);
            return (
              <li key={i} className="relative grid grid-cols-[28px_minmax(0,1fr)] gap-2.5 frame:grid-cols-[32px_minmax(0,1fr)] frame:gap-4">
                {i < n - 1 && <span aria-hidden="true" className="absolute top-10 -bottom-3.5 left-[13px] w-0.5 bg-rule frame:left-[15px]" />}
                <StepNo n={i + 1} />
                <div className="grid min-w-0 gap-2.5 rounded-card border bg-surface px-4 py-4 frame:px-4.5">
                  <header className="flex flex-wrap items-center gap-2.5">
                    <h3 className="font-semibold">Email {i + 1}</h3>
                    {i > 0 && <Pill><span className="font-mono">Re:</span> email 1's subject</Pill>}
                    {when && <span className="inline-flex items-center gap-1.5 text-small text-muted"><Clock aria-hidden="true" className="size-3.5" />{when}</span>}
                    <span className="ml-auto flex items-center gap-1.5">
                      <label htmlFor={`step-day-${i}`} className="text-small text-muted">Day</label>
                      <Input id={`step-day-${i}`} inputMode="numeric" className="h-7 w-16 text-right tabular-nums" value={step.day}
                        onChange={(e) => edit({ day: e.currentTarget.value })} />
                      <Button variant="ghost" size="icon" aria-label={`Remove email ${i + 1}`} onClick={() => set({ steps: removeAt(form.steps, i) })}><Trash2 /></Button>
                    </span>
                  </header>
                  {i > 0 && <p className="text-small text-muted">Goes as a reply in email 1's thread when email 1 went out by email; otherwise under its own subject.</p>}
                  <textarea rows={3} aria-label={`Brief for email ${i + 1}`} value={step.brief} onChange={(e) => edit({ brief: e.currentTarget.value })}
                    className="min-h-16 w-full rounded-control border border-transparent bg-raised p-3 text-ink placeholder:text-faint" />
                </div>
              </li>
            );
          })}
        </ol>
      )}
      <ErrorText>{errors.steps}</ErrorText>
    </div>
  );
}

type Counts = { enrolled: number; sent: number; replied: number; positive: number };

export function Angles({ form, set, errors, counts }: SectionProps & { counts: Record<string, Counts> }) {
  return (
    <Section
      title="Angles"
      icon={FlaskConical}
      desc={form.channel === "linkedin"
        ? "What a comment, connection note or message leads with when drafting from a signal."
        : "Each lead gets one active angle at random, so you can see which opening gets more replies. These are counts of leads."}
    >
      <div className="relative -mx-5 -mb-5 overflow-x-auto">
        <table className="w-full min-w-[560px] border-collapse tabular-nums">
          <thead><tr className="text-left text-small text-faint">{["Angle", "Enrolled", "Sent", "Replied", "Positive", "In use"].map((label) => <th key={label} className="h-9 px-4 font-normal">{label}</th>)}</tr></thead>
          <tbody>
            {form.variants.map((v, i) => {
              const c = counts[v.name];
              const edit = (patch: Partial<typeof v>) => set({ variants: setAt(form.variants, i, { ...v, ...patch }) });
              return (
                <tr key={i} className="border-t border-rule align-top">
                  <td className="grid gap-2 px-4 py-3">
                    <Input aria-label="Angle name" placeholder="Name a new angle" value={v.name} onChange={(e) => edit({ name: e.currentTarget.value })} />
                    <Input aria-label="Angle brief" placeholder="What the opening leads with" value={v.brief} onChange={(e) => edit({ brief: e.currentTarget.value })} />
                  </td>
                  {[c?.enrolled, c?.sent, c?.replied, c?.positive].map((n, j) => <td key={j} className="px-4 py-5 text-right">{n ?? ""}</td>)}
                  <td className="px-4 py-5 text-right"><input type="checkbox" className="accent-(--primary)" aria-label="In use" checked={v.active} onChange={(e) => edit({ active: e.currentTarget.checked })} /></td>
                </tr>
              );
            })}
          </tbody>
        </table>
        <div className="border-t border-rule px-4 py-3">
          <Button onClick={() => set({ variants: [...form.variants, { name: "", brief: "", active: true }] })}><Plus />Add an angle</Button>
          <ErrorText>{errors.variants}</ErrorText>
        </div>
      </div>
    </Section>
  );
}
