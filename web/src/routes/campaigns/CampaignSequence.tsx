import { Plus, X } from "lucide-react";
import { SequenceStrip } from "../../components/SequenceStrip";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { addStep, canAddStep, removeAt, setAt, type StepRow } from "./campaign-form";
import { ErrorText, Section, type SectionProps } from "./CampaignFields";

const areaClass = "min-h-16 w-full rounded-control border border-control bg-surface p-3 text-ink placeholder:text-faint";

function plannedDays(steps: StepRow[]): number[] {
  return steps.filter((s) => /^\d+$/.test(s.day.trim())).map((s) => Number(s.day));
}

export function Steps({ form, set, errors }: SectionProps) {
  const days = plannedDays(form.steps);
  return (
    <Section
      title="The sequence"
      desc={<>Up to three emails. You write the brief; the bot writes each email from it, the site check and your profile. Any reply stops the sequence. With no steps, the bot sends the standard three emails over ten days. Changing a step or angle sends the campaign back to review all.</>}
    >
      {days.length > 0 && (
        <div className="max-w-80">
          <SequenceStrip days={Math.max(10, ...days)} steps={days.map((day, i) => ({ day, kind: "planned", label: `Email ${i + 1}, day ${day}`, tag: `Day ${day}` }))} />
        </div>
      )}
      {form.steps.length === 0 && <p className="text-muted">No steps: the standard three emails over ten days.</p>}
      {form.steps.map((step, i) => (
        <div key={i} className="grid grid-cols-[72px_minmax(0,1fr)_auto] items-start gap-3">
          <label className="grid gap-1 text-small text-muted">Day
            <Input inputMode="numeric" aria-label={`Day of email ${i + 1}`} value={step.day}
              onChange={(e) => set({ steps: setAt(form.steps, i, { ...step, day: e.currentTarget.value }) })} />
          </label>
          <textarea className={areaClass} rows={2} aria-label={`Brief for email ${i + 1}`} value={step.brief}
            onChange={(e) => set({ steps: setAt(form.steps, i, { ...step, brief: e.currentTarget.value }) })} />
          <Button variant="ghost" size="icon" className="mt-5" aria-label={`Remove email ${i + 1}`} onClick={() => set({ steps: removeAt(form.steps, i) })}><X /></Button>
        </div>
      ))}
      {canAddStep(form.steps) && (
        <div><Button onClick={() => set({ steps: addStep(form.steps) })}><Plus />Add a step</Button></div>
      )}
      <ErrorText>{errors.steps}</ErrorText>
    </Section>
  );
}

type Counts = { enrolled: number; sent: number; replied: number; positive: number };

export function Angles({ form, set, errors, counts }: SectionProps & { counts: Record<string, Counts> }) {
  return (
    <Section
      title="Angles"
      desc={form.channel === "linkedin"
        ? "What a comment, connection note or message leads with when drafting from a signal."
        : "Each lead gets one active angle at random, so you can see which opening gets more replies. These are counts of leads."}
    >
      <div className="relative -mx-5 -my-5 overflow-x-auto">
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
                  <td className="px-4 py-5 text-right"><input type="checkbox" aria-label="In use" checked={v.active} onChange={(e) => edit({ active: e.currentTarget.checked })} /></td>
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
