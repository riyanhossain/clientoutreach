import { Reply } from "lucide-react";
import { Panel } from "../../components/Panel";
import type { CampaignRate } from "./campaign-utils";
import { StepNo } from "./CampaignSequence";

export interface StepResult {
  step_no: number;
  sent: number;
  replies: CampaignRate;
  positive: CampaignRate;
}

export function StepResults({ steps }: { steps: StepResult[] }) {
  return (
    <Panel title="Replies by step" icon={Reply} meta="Over all time">
      <p className="-mt-1.5 mb-3 text-small text-muted">A reply counts once, under the newest email sent before it arrived.</p>
      {steps.every((s) => s.sent === 0) ? (
        <p className="text-muted">Nothing sent yet.</p>
      ) : (
        <div className="relative -mx-5 -mb-5 overflow-x-auto">
          <table className="w-full min-w-[480px] border-collapse tabular-nums">
            <thead><tr className="text-left text-small text-faint">{["Step", "Sent", "Replies", "Positive"].map((label) => <th key={label} className={`h-9 px-4 font-normal ${label === "Sent" ? "text-right" : ""}`}>{label}</th>)}</tr></thead>
            <tbody>
              {steps.map((s) => (
                <tr key={s.step_no} className="border-t border-rule">
                  <td className="px-4 py-3"><span className="flex items-center gap-2.5 whitespace-nowrap"><StepNo n={s.step_no} small />Email {s.step_no}</span></td>
                  <td className="px-4 py-3 text-right">{s.sent}</td>
                  <td className="px-4 py-3">{s.replies.words}</td>
                  <td className="px-4 py-3">{s.positive.words}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}
