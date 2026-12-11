import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useLocation } from "react-router";
import { api, ApiError } from "../../api/client";
import { Button } from "../../components/ui/button";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { agentOf } from "../../nav";
import type { ActionResult, Review, Suggestion, SuggestionsResponse } from "./suggestions-types";

export function Suggestions() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const client = useQueryClient();
  const [notice, setNotice] = useState("");
  const { data, isLoading, isError } = useQuery({
    queryKey: ["suggestions", agent],
    queryFn: () => api<SuggestionsResponse>(`/api/agents/${agent}/suggestions`),
    enabled: agent !== "",
  });
  const action = useMutation({
    mutationFn: ({ id, kind }: { id: number; kind: "apply" | "dismiss" }) =>
      api<ActionResult>(`/api/agents/${agent}/suggestions/${id}/${kind}`, { method: "POST" }),
    onSuccess: async (result) => {
      setNotice(result.status === "applied" ? "Suggestion applied." : "Suggestion dismissed.");
      await client.invalidateQueries({ queryKey: ["suggestions", agent] });
    },
    onError: (error) => {
      setNotice(error instanceof ApiError ? error.message : "The suggestion could not be changed.");
      void client.invalidateQueries({ queryKey: ["suggestions", agent] });
    },
  });

  if (isLoading) return <p className="text-muted">Loading suggestions...</p>;
  if (isError || !data) return <p role="alert" className="text-negative">Suggestions could not be loaded.</p>;

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">Suggestions</h1>
          <p className="mt-1 text-muted">
            <b className="font-medium tabular-nums">{countLabel(data.open_count, "open suggestion")}{data.review ? ` from the weekly review of ${weekLabel(data.review.week_at)}` : " waiting for your decision"}.</b>{" "}
            Every suggestion shows its evidence, and nothing changes until you press Apply.
          </p>
        </div>
        <Link className="rounded-control border px-3 py-2 text-small hover:bg-raised" to={`/agents/${agent}/campaigns`}>
          Open campaigns
        </Link>
      </header>

      <p className="text-small text-muted">
        Daily caps, country rules, do-not-contact lists and safety limits are never changed by a suggestion. Applying a change can only return a campaign to review all.
      </p>
      {notice && <p role="status" className="rounded-control border bg-raised p-3 text-small">{notice}</p>}

      {data.review
        ? <WeeklyReview review={data.review} settleDays={data.settle_days} agent={agent} />
        : <Panel title="Before the first weekly review">
          <Empty>No weekly review yet. The first review is written after a full Monday-to-Sunday week; the next review is expected {dateLabel(data.next_review_at)}.</Empty>
        </Panel>}

      <section className="space-y-3">
        <div>
          <h2 className="text-section font-semibold">Open suggestions <span className="tabular-nums">({data.open_count})</span></h2>
          <p className="text-small text-muted">Dismissing a suggestion holds back the same suggestion on that campaign or step for {data.quiet_days} days.</p>
        </div>
        {data.open.length === 0 ? <Empty>No suggestions are waiting for you.</Empty> : data.open.map((suggestion, index) => (
          <SuggestionCard
            key={suggestion.id}
            suggestion={suggestion}
            agent={agent}
            primary={index === 0}
            pending={action.isPending}
            settleDays={data.settle_days}
            onAction={(kind) => action.mutate({ id: suggestion.id, kind })}
          />
        ))}
      </section>

      <p className="rounded-control border bg-raised p-3 text-small text-muted">
        If the campaign changed after the suggestion was made, Apply is refused and the suggestion is marked stale rather than overwriting your edits.
      </p>

      <Panel title="Past decisions" meta="Applied, dismissed and stale suggestions are kept permanently">
        {data.past.length === 0 ? <Empty>No past decisions yet.</Empty> : (
          <div className="-mx-5 overflow-x-auto">
            <table className="w-full min-w-[570px] border-collapse text-small tabular-nums">
              <thead className="text-left text-faint">
                <tr>{["Campaign & kind", "Status", "Suggestion", "Decided"].map((label) => <th key={label} className="border-b border-rule px-4 py-2 font-normal">{label}</th>)}</tr>
              </thead>
              <tbody>
                {data.past.map((suggestion) => (
                  <tr key={suggestion.id} className="border-b border-rule last:border-0">
                    <td className="px-4 py-3">{suggestion.campaign_name}<span className="block text-muted">{kindLabel(suggestion.kind)} · suggested {dateLabel(suggestion.created_at)}</span></td>
                    <td className="px-4 py-3"><Status status={suggestion.status} /></td>
                    <td className="px-4 py-3">{suggestionSummary(suggestion)}<span className="block whitespace-normal text-muted">{pastOutcome(suggestion, data.quiet_days)}</span></td>
                    <td className="px-4 py-3">{suggestion.decided_at ? dateTimeLabel(suggestion.decided_at) : "—"}</td>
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

function WeeklyReview({ review, settleDays, agent }: { review: Review; settleDays: number; agent: string }) {
  const { decided, trusted } = review.totals;

  return (
    <Panel title={`Latest weekly review · ${weekLabel(review.week_at)}`} meta={`Written ${dateTimeLabel(review.created_at)}`}>
      <p className="mb-4 text-small text-muted">
        Compares each campaign’s recent 28 days of settled contacts with the 28 days before, checks running experiments, and summarizes draft decisions.
      </p>
      <div className="-mx-5 overflow-x-auto">
        <table className="w-full min-w-[620px] border-collapse text-small tabular-nums">
          <thead className="text-left text-faint"><tr>{["Campaign", "That week", "28-day trend"].map((label) => <th key={label} className="border-b border-rule px-4 py-2 font-normal">{label}</th>)}</tr></thead>
          <tbody>
            {review.campaigns.map((campaign) => (
              <tr key={campaign.campaign_id} className="border-b border-rule last:border-0">
                <td className="px-4 py-3 font-medium"><Link className="hover:underline" to={`/agents/${agent}/campaigns/${campaign.campaign_id}`}>{campaign.name}</Link></td>
                <td className="px-4 py-3">{campaign.status === "paused" && campaign.activity.first_contacts === 0 ? "Paused · " : ""}
                  {campaign.activity.first_contacts} first contacts · {campaign.activity.replies} replies ({campaign.activity.positive} positive{campaign.activity.stops ? `, ${campaign.activity.stops} stop` : ""})</td>
                <td className="px-4 py-3"><Trend state={campaign.trend} better={campaign.trend_better} /><span className="mt-1 block whitespace-normal text-muted">{campaign.trend_words || `Recent: ${campaign.recent.rate.words} (${campaign.recent.counted} counted); earlier: ${campaign.earlier.rate.words} (${campaign.earlier.counted} counted).`}</span></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="mt-5 grid gap-5 border-t border-rule pt-4 frame:grid-cols-2">
        <section>
          <div className="mb-2 flex items-center justify-between gap-2">
            <h3 className="font-medium">Experiments checked</h3>
            <Link className="text-small text-muted underline" to={`/agents/${agent}/experiments`}>Open experiments</Link>
          </div>
          {review.campaigns.filter((campaign) => campaign.experiment).length === 0 ? <p className="text-small text-muted">No experiments were checked.</p> : (
            <div className="space-y-2">
              {review.campaigns.filter((campaign) => campaign.experiment).map((campaign) => (
                <div key={campaign.campaign_id} className="flex flex-wrap items-center justify-between gap-2 rounded-control border p-2 text-small">
                  <span>{campaign.name}</span><Verdict state={campaign.experiment!.verdict} />
                </div>
              ))}
            </div>
          )}
        </section>
        <section>
          <div className="mb-2 flex items-center justify-between gap-2">
            <h3 className="font-medium">Draft quality that week ({decided} decided)</h3>
            <Link className="text-small text-muted underline" to={`/agents/${agent}/quality`}>Open quality</Link>
          </div>
          {decided === 0 ? <p className="text-small text-muted">No drafts were decided that week.</p> : (
            <p className="text-small text-muted">
              Overall: {review.totals.unchanged_rate.words} approved as written, {review.totals.edited_rate.words} edited, {review.totals.rejected_rate.words} rejected; {trusted} trusted sequences sent apart.
            </p>
          )}
          {review.quality.length > 0 && (
            <div className="mt-2 space-y-1">
              {review.quality.map((row) => <p key={`${row.kind}-${row.prompt_id}-${row.prompt_version}`} className="text-small">{kindLabel(row.kind)} · {row.decided} decided · {row.unchanged_rate.words} unchanged</p>)}
            </div>
          )}
        </section>
      </div>
      {review.notes.length > 0 && (
        <div className="mt-4 border-t border-rule pt-3">
          <h3 className="mb-2 text-small font-medium">Notes from this review</h3>
          <ul className="list-disc space-y-1 pl-5 text-small text-muted">{review.notes.map((note, i) => <li key={`${i}-${note}`}>{note}</li>)}</ul>
        </div>
      )}
      <p className="mt-3 text-small text-muted">Rates use contacts at least {settleDays} days old so replies have time to arrive.</p>
    </Panel>
  );
}

function SuggestionCard({ suggestion, agent, primary, pending, settleDays, onAction }: {
  suggestion: Suggestion;
  agent: string;
  primary: boolean;
  pending: boolean;
  settleDays: number;
  onAction: (kind: "apply" | "dismiss") => void;
}) {
  const retired = suggestion.before.angles.find((angle) => angle.id === suggestion.variant_id);
  const kept = suggestion.before.angles.filter((angle) => angle.id !== suggestion.variant_id);
  const step = suggestion.before.steps.find((item) => item.step_no === suggestion.step_no);
  const edit = suggestion.evidence.steps.find((item) => item.step_no === suggestion.step_no);

  return (
    <Panel title={<>{kindLabel(suggestion.kind)} · <Link className="hover:underline" to={`/agents/${agent}/campaigns/${suggestion.campaign_id}`}>{suggestion.campaign_name}</Link></>} meta={`Suggested ${dateTimeLabel(suggestion.created_at)}`}>
      <div className="mb-4 flex flex-wrap items-center gap-2"><Pill tone="neutral">Open</Pill></div>
      {suggestion.kind === "retire_variant" && (
        <div className="grid gap-3 frame:grid-cols-2">
          <AngleBox label="Stop using for new leads" angle={retired} />
          {kept.map((angle) => <AngleBox key={angle.id} label="Keep active" angle={angle} />)}
        </div>
      )}
      {suggestion.kind === "rewrite_step" && (
        <div className="grid gap-3 frame:grid-cols-2">
          <TextBox label={`Current brief · Step ${suggestion.step_no} (Day ${step?.offset_days ?? 0})`} text={step?.brief ?? ""} />
          <TextBox label={`Proposed new brief · Step ${suggestion.step_no} (Day ${step?.offset_days ?? 0})`} text={suggestion.new_brief ?? ""} />
        </div>
      )}
      {suggestion.kind === "try_variant" && (
        <div className="grid gap-3 frame:grid-cols-2">
          <AngleBox label="Current single angle (stays active)" angle={suggestion.before.angles[0]} />
          <AngleBox label="Proposed second angle to test alongside it" angle={{ name: suggestion.new_name ?? "", brief: suggestion.new_brief ?? "" }} />
        </div>
      )}
      <section className="mt-4 rounded-control border bg-raised p-3">
        <h3 className="mb-2 text-small font-medium">Evidence behind this suggestion</h3>
        <dl className="grid gap-2 text-small frame:grid-cols-[140px_1fr]">
          <dt className="text-muted">Window</dt><dd>{suggestion.kind === "rewrite_step"
            ? `Sequences decided from ${dateLabel(suggestion.evidence.from)} to ${dateLabel(suggestion.evidence.to)}`
            : `Leads enrolled ${dateLabel(suggestion.evidence.from)} to ${dateLabel(suggestion.evidence.to)} (contacts settled after ${settleDays} days)`}</dd>
          {suggestion.evidence.arms.map((arm) => (
            <div key={arm.name} className="contents">
              <dt className="text-muted">{arm.name}</dt>
              <dd>{arm.positive_rate.words} positive replies ({arm.positive} of {arm.counted}) · all replies {arm.reply_rate.words} · stop requests {arm.stop_rate.words}</dd>
            </div>
          ))}
          {suggestion.evidence.verdict.words && <><dt className="text-muted">Verdict</dt><dd><Verdict state={suggestion.evidence.verdict.state} /> <span className="text-muted">{suggestion.evidence.verdict.words}</span></dd></>}
          {edit && <><dt className="text-muted">How often you edited it</dt><dd>Edited in {edit.edited} of {edit.decided} sequences decided by you</dd></>}
          {suggestion.kind === "rewrite_step" && <><dt className="text-muted">Written from</dt><dd className="text-muted">Your brief, your profile, the current sequence briefs, and your recent edits of Step {suggestion.step_no}</dd></>}
          {suggestion.evidence.reasons.length > 0 && <><dt className="text-muted">Commonest rejections</dt><dd>{suggestion.evidence.reasons.map((reason) => <span key={reason.text} className="mr-2 inline-flex rounded-full bg-pill-neutral px-2 py-1">{reason.text} · {reason.count}</span>)}</dd></>}
          {suggestion.kind === "try_variant" && <><dt className="text-muted">What happens next</dt><dd>Saves the campaign with two active angles; the next hourly check starts an experiment.</dd></>}
        </dl>
      </section>
      <div className="mt-4 flex flex-wrap items-center gap-2">
        <span className="mr-auto min-w-48 flex-1 text-small text-muted">
          Applying sends <b className="font-medium text-ink">{suggestion.campaign_name}</b> back to review all so new sequences wait for your approval; already-approved sequences finish as approved.
        </span>
        <Button type="button" disabled={pending} onClick={() => onAction("dismiss")}>Dismiss</Button>
        <Button type="button" variant={primary ? "primary" : "outline"} disabled={pending} onClick={() => onAction("apply")}>Apply</Button>
      </div>
    </Panel>
  );
}

function AngleBox({ label, angle }: { label: string; angle?: { name: string; brief: string } }) {
  return <div className="rounded-control border bg-raised p-3">
    <span className="block text-small text-muted">{label}</span>
    <b className="mt-1 block font-medium">{angle?.name || "Angle"}</b>
    <span className="mt-1 block text-small text-muted">{angle?.brief}</span>
  </div>;
}

function TextBox({ label, text }: { label: string; text: string }) {
  return <div><label className="mb-1 block text-small text-muted">{label}</label><p className="min-h-20 whitespace-pre-wrap rounded-control border bg-raised p-3 text-small">{text}</p></div>;
}

function Status({ status }: { status: string }) {
  if (status === "applied") return <Pill tone="positive">Applied</Pill>;
  if (status === "stale") return <Pill tone="warning">Stale</Pill>;
  return <Pill>{status === "dismissed" ? "Dismissed" : status}</Pill>;
}

function Verdict({ state }: { state: string }) {
  if (state === "clear") return <Pill tone="positive">Clear difference</Pill>;
  if (state === "mixed") return <Pill tone="warning">Mixed</Pill>;
  if (state === "no_clear_difference") return <Pill>No clear difference</Pill>;
  return <Pill>Too early</Pill>;
}

function Trend({ state, better }: { state: string; better: number }) {
  if (state === "clear") return <Pill tone={better === 0 ? "positive" : "negative"}>{better === 0 ? "Improved" : "Declined"}</Pill>;
  if (state === "mixed") return <Pill tone="warning">Mixed</Pill>;
  if (state === "no_clear_difference") return <Pill>No clear difference</Pill>;
  return <Pill>Too early</Pill>;
}

function kindLabel(kind: string): string {
  if (kind === "retire_variant") return "Stop using an angle";
  if (kind === "rewrite_step") return "Rewrite a step’s brief";
  if (kind === "try_variant") return "Try a second angle";
  return "Suggestion";
}

function suggestionSummary(suggestion: Suggestion): string {
  if (suggestion.kind === "retire_variant") return `Stop using angle ${suggestion.before.angles.find((angle) => angle.id === suggestion.variant_id)?.name ?? ""}`;
  if (suggestion.kind === "rewrite_step") return `Rewrite Step ${suggestion.step_no} brief`;
  if (suggestion.kind === "try_variant") return `Try second angle ${suggestion.new_name ?? ""}`;
  return kindLabel(suggestion.kind);
}

function pastOutcome(suggestion: Suggestion, quietDays: number): string {
  if (suggestion.status === "applied") {
    if (suggestion.kind === "retire_variant") {
      const retired = suggestion.before.angles.find((angle) => angle.id === suggestion.variant_id)?.name;
      const kept = suggestion.before.angles.find((angle) => angle.id !== suggestion.variant_id)?.name;
      return `Stopped using ${retired ? `“${retired}”` : "an angle"}${kept ? ` and kept “${kept}”` : ""}; returned the campaign to review all.`;
    }
    if (suggestion.kind === "rewrite_step") {
      return `Rewrote Step ${suggestion.step_no}’s brief; returned the campaign to review all.`;
    }
    return `Added “${suggestion.new_name}” as a second angle; returned the campaign to review all.`;
  }
  if (suggestion.status === "stale") return "This campaign changed after the suggestion was made, so it wasn't applied.";
  if (suggestion.status === "dismissed") {
    const until = new Date(suggestion.decided_at ?? suggestion.created_at);
    until.setDate(until.getDate() + quietDays);
    return `Dismissed by you; the same suggestion is held back for ${quietDays} days (until ${dateLabel(until.toISOString())}).`;
  }
  return "";
}

function weekLabel(value: string): string {
  const start = new Date(value);
  const end = new Date(start);
  end.setDate(end.getDate() + 6);
  return `${dateLabel(start.toISOString())} to ${dateLabel(end.toISOString())}`;
}

function dateLabel(value: string): string {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short" }).format(new Date(value));
}

function dateTimeLabel(value: string): string {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }).format(new Date(value));
}

function countLabel(value: number, singular: string): string {
  return `${value} ${singular}${value === 1 ? "" : "s"}`;
}
