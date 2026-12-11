import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { agentOf } from "../../nav";
import { qualityRateWords, qualityTotals, type QualityCounts, type QualityRate } from "./quality-utils";

interface QualityRow extends QualityCounts {
  kind: string;
  prompt_id: string;
  prompt_version: number;
  decided: number;
  unchanged_rate: QualityRate;
  edited_rate: QualityRate;
  rejected_rate: QualityRate;
}

interface QualityResponse {
  updated_at: string;
  days: number;
  rows: QualityRow[];
  totals: {
    unchanged_rate: QualityRate;
  };
  reasons: { text: string; count: number }[];
  checks: {
    fact_checked: number;
    fact_passed: number;
    held: number;
    missing_facts: number;
    rate: QualityRate;
  };
  step_edits: {
    campaign_id: number;
    campaign: string;
    step_no: number;
    offset_days: number;
    has_offset: boolean;
    decided: number;
    edited: number;
    flagged: boolean;
    rate: QualityRate;
  }[];
  trusted_campaigns: string[];
  show_rate_from: number;
}

export function Quality() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const [days, setDays] = useState(30);
  const { data, isLoading, isError } = useQuery({
    queryKey: ["quality", agent, days],
    queryFn: () => api<QualityResponse>(`/api/agents/${agent}/quality?days=${days}`),
    enabled: agent !== "",
  });

  if (isLoading) return <p className="text-muted">Loading draft quality...</p>;
  if (isError || !data) return <p role="alert" className="text-negative">Draft quality could not be loaded.</p>;

  const totals = qualityTotals(data.rows);
  const unchangedPct = totals.decided === 0 ? 0 : Math.round((100 * totals.unchanged) / totals.decided);
  const checksPct = data.checks.fact_checked === 0 ? 0 : Math.round((100 * data.checks.fact_passed) / data.checks.fact_checked);

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">Draft quality</h1>
          <p className="mt-1 text-muted">
            {totals.decided === 0 ? `No drafts decided by you${days ? ` in the last ${days} days` : " yet"}.` : (
              <>
                <b className="font-medium tabular-nums">{countLabel(totals.decided, "draft")} decided by you{days ? ` in the last ${days} days` : ""}:</b>{" "}
                {number(totals.unchanged)} approved as written, {number(totals.edited)} edited first, and {number(totals.rejected)} rejected.
              </>
            )}
            {totals.trusted > 0 && <> {number(totals.trusted)} trusted sequences went out on their own and are counted apart.</>}
            {totals.decided === 0 && totals.trusted === 0 && <> Approve, edit or reject drafts to measure each prompt here.</>}
          </p>
        </div>
        <Link className="rounded-control border px-3 py-2 text-small hover:bg-raised" to={`/agents/${agent}/approvals`}>
          Open approvals
        </Link>
      </header>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex rounded-control bg-raised p-0.5" aria-label="Decision range">
          {[30, 90, 0].map((option) => (
            <button
              key={option}
              type="button"
              aria-pressed={days === option}
              className="h-8 rounded-control px-3 text-small text-muted aria-pressed:bg-surface aria-pressed:text-ink"
              onClick={() => setDays(option)}
            >
              {option === 0 ? "All" : `${option} days`}
            </button>
          ))}
        </div>
        <span className="text-small text-faint">Decisions made in the window · Updated {dateTimeLabel(data.updated_at)}</span>
      </div>

      <div className="grid grid-cols-2 gap-3 frame:grid-cols-4">
        <Kpi
          label="Approved as written"
          value={totals.decided >= data.show_rate_from ? `${unchangedPct} per 100` : number(totals.unchanged)}
          detail={qualityRateWords(data.totals.unchanged_rate, data.show_rate_from)}
        />
        <Kpi label="Sent while trusted" value={number(totals.trusted)} detail="Counted apart from your decisions" />
        <Kpi label="Fact checks passed" value={data.checks.fact_checked >= data.show_rate_from ? `${checksPct} per 100` : number(data.checks.fact_passed)} detail={qualityRateWords(data.checks.rate, data.show_rate_from)} />
        <Kpi label="Stopped for missing facts" value={number(data.checks.missing_facts)} detail="Held for you instead of guessing" />
      </div>

      <Panel title="By kind of draft and prompt version" meta="Trusted sends stay separate so they do not inflate approval rates">
        {data.rows.length === 0 ? <Empty>No owner decisions in this window.</Empty> : (
          <div className="-mx-5 overflow-x-auto">
            <table className="w-full min-w-[690px] border-collapse text-small tabular-nums">
              <thead className="text-left text-faint">
                <tr>{["Kind of draft & prompt", "Decided by you", "Approved as written", "Edited, then approved", "Rejected", "Sent while trusted"].map((label) => <th key={label} className="border-b border-rule px-4 py-2 font-normal">{label}</th>)}</tr>
              </thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={`${row.kind}-${row.prompt_id}-${row.prompt_version}`} className="border-b border-rule last:border-0">
                    <td className="px-4 py-3 font-medium">{kindLabel(row.kind)}<span className="block font-normal text-muted">{promptLabel(row.prompt_id, row.prompt_version)}</span></td>
                    <td className="px-4 py-3 text-right">{number(row.decided)}</td>
                    <RateCell rate={row.unchanged_rate} count={row.unchanged} min={data.show_rate_from} />
                    <RateCell rate={row.edited_rate} count={row.edited} min={data.show_rate_from} />
                    <RateCell rate={row.rejected_rate} count={row.rejected} min={data.show_rate_from} />
                    <td className="px-4 py-3">{number(row.trusted)}<span className="block text-muted">{row.trusted ? trustedNote(row.kind, data.trusted_campaigns) : "none trusted"}</span></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <p className="mt-4 text-small text-muted">
          A sequence becomes trusted only after 20 owner-decided sequences in a row on that campaign are approved as written. Replies, weekly social posts and LinkedIn actions always wait for you.
        </p>
      </Panel>

      <div className="grid gap-4 frame:grid-cols-2">
        <Panel title="Commonest rejection reasons" meta={days ? `${number(totals.rejected)} rejected in ${days} days` : `${number(totals.rejected)} rejected`}>
          {data.reasons.length === 0 ? <Empty>No rejection reasons in this window.</Empty> : (
            <div className="divide-y divide-rule">
              {data.reasons.map((reason) => (
                <div key={reason.text} className="flex justify-between gap-4 py-2 text-small">
                  <span className="break-words">“{reason.text}”</span><span className="tabular-nums">{number(reason.count)}</span>
                </div>
              ))}
            </div>
          )}
          <p className="mt-3 text-small text-muted">Trimmed and grouped from your own words when rejecting a draft.</p>
        </Panel>

        <Panel title="Fact checks and missing facts" meta="Before any send">
          <div className="space-y-2">
            <div className="flex flex-wrap justify-between gap-2 text-small">
              <b className="font-medium">Fact checks passed</b>
              <span className="tabular-nums">{number(data.checks.fact_passed)} of {number(data.checks.fact_checked)} · {qualityRateWords(data.checks.rate, data.show_rate_from)}</span>
            </div>
            <p className="text-small text-muted">
              On a trusted campaign, a separate check matches factual claims in a draft to stored site evidence or your profile. {data.checks.held === 0
                ? "Every checked draft matched and went through."
                : `${number(data.checks.held)} drafts with an unmatched statement waited on Approvals instead of sending.`}
            </p>
            <div className="border-t border-rule pt-3">
              <div className="flex justify-between gap-2 text-small"><b className="font-medium">Drafts stopped for missing facts</b><span className="tabular-nums">{number(data.checks.missing_facts)} drafts</span></div>
              <p className="mt-1 text-small text-muted">When a writer needs a detail not found on the lead’s site or your profile, it stops and asks rather than inventing one.</p>
            </div>
          </div>
        </Panel>
      </div>

      <Panel title="Edits per step, by campaign" meta="Edited in at least a third of 20+ decided sequences can trigger a weekly brief suggestion">
        {data.step_edits.length === 0 ? <Empty>No sequence-step edits in this window.</Empty> : (
          <div className="-mx-5 overflow-x-auto">
            <table className="w-full min-w-[570px] border-collapse text-small tabular-nums">
              <thead className="text-left text-faint"><tr>{["Campaign", "Step", "Edited", "Share edited"].map((label) => <th key={label} className="border-b border-rule px-4 py-2 font-normal">{label}</th>)}</tr></thead>
              <tbody>
                {data.step_edits.map((row, i) => (
                  <tr key={`${row.campaign_id}-${row.step_no}`} className="border-b border-rule last:border-0">
                    <td className="px-4 py-3">{row.campaign}<span className="block text-muted">{i === 0 || data.step_edits[i - 1].campaign_id !== row.campaign_id ? `${number(row.decided)} sequences decided by you` : ""}</span></td>
                    <td className="px-4 py-3">Step {row.step_no}{row.has_offset && <span className="text-muted"> (Day {row.offset_days})</span>}{row.flagged && <span className="ml-2 inline-flex rounded-full bg-pill-warning px-2 py-0.5 text-pill-warning-ink">Often edited</span>}</td>
                    <td className="px-4 py-3">{number(row.edited)} of {number(row.decided)}</td>
                    <td className="px-4 py-3">{qualityRateWords(row.rate, data.show_rate_from)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

function Kpi({ label, value, detail }: { label: string; value: string; detail: string }) {
  return <div className="rounded-card border p-4"><div className="text-small text-muted">{label}</div><div className="mt-1 text-kpi font-medium tabular-nums">{value}</div><div className="mt-1 text-small text-muted">{detail}</div></div>;
}

function RateCell({ rate, count, min }: { rate: QualityRate; count: number; min: number }) {
  return <td className="px-4 py-3">{qualityRateWords(rate, min)}{rate.of >= min && <span className="block text-muted">{number(count)} of {number(rate.of)}</span>}</td>;
}

function kindLabel(kind: string): string {
  const labels: Record<string, string> = {
    sequence: "Email sequences", reply: "Email replies", post: "Weekly social posts",
    posts: "Weekly social posts", social: "LinkedIn actions", spot_check: "Spot checks",
  };
  return labels[kind] ?? (kind || "Drafts");
}

function promptLabel(id: string, version: number): string {
  const names: Record<string, string> = {
    "draft.sequence": "Sequence writer", "inbox.reply": "Reply writer",
    post_batch: "Weekly post writer", "social.v1": "Social writer", "draft.social": "Social writer",
  };
  const name = names[id] ?? id;
  if (name && version > 0) return `${name}, version ${version}`;
  if (name) return name;
  return version > 0 ? `Version ${version}` : "No prompt version";
}

function trustedNote(kind: string, campaigns: string[]): string {
  if (kind !== "sequence") return "always waits for you";
  if (campaigns.length === 0) return "counted apart";
  return campaigns.length === 1 ? `on ${campaigns[0]}` : `across ${campaigns.length} trusted campaigns`;
}

function number(value: number): string {
  return new Intl.NumberFormat().format(value);
}

function dateTimeLabel(value: string): string {
  return new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" }).format(new Date(value));
}

function countLabel(value: number, singular: string): string {
  return `${number(value)} ${singular}${value === 1 ? "" : "s"}`;
}
