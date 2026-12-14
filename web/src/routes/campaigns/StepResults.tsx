import type { CampaignRate } from "./campaign-utils";
import { Section } from "./CampaignFields";

export interface StepResult {
  step_no: number;
  sent: number;
  replies: CampaignRate;
  positive: CampaignRate;
}

export function StepResults({ steps }: { steps: StepResult[] }) {
  return (
    <Section title="Replies by step" desc="Over all time. A reply counts once, under the newest email sent before it arrived.">
      {steps.every((s) => s.sent === 0) ? (
        <p className="text-muted">Nothing sent yet.</p>
      ) : (
        <div className="relative -mx-5 -my-5 overflow-x-auto">
          <table className="w-full min-w-[480px] border-collapse tabular-nums">
            <thead><tr className="text-left text-small text-faint">{["Step", "Sent", "Replies", "Positive"].map((label) => <th key={label} className="h-9 px-4 font-normal">{label}</th>)}</tr></thead>
            <tbody>
              {steps.map((s) => (
                <tr key={s.step_no} className="border-t border-rule">
                  <td className="whitespace-nowrap px-4 py-3">Email {s.step_no}</td>
                  <td className="px-4 py-3 text-right">{s.sent}</td>
                  <td className="px-4 py-3">{s.replies.words}</td>
                  <td className="px-4 py-3">{s.positive.words}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  );
}
