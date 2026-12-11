import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useLocation, useParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { agentOf } from "../../nav";

interface Step { step_no: number; offset_days: number; brief: string }
interface Variant { id?: number; name: string; brief: string; active: boolean; counts?: { enrolled: number; sent: number; replied: number; positive: number } }
interface CampaignDetail {
  id: number;
  name: string;
  segment: string;
  source: string;
  channel: string;
  countries: { code: string; name: string; email_mode: string }[];
  daily_cap: number;
  min_score: number;
  status: string;
  steps: Step[];
  variants: Variant[];
  trust: { level: string; streak: number; streak_left: number; sent_alone: number; waited_for_you: number; spot_checks: number; first_spot_check_id?: number; since?: string };
  counts: { enrolled: number; contacted: number; replied: number; waiting: number };
  warnings: string[];
}

export function Campaign() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const cid = useParams().cid ?? "";
  const campaignID = /^\d+$/.test(cid) && Number.isSafeInteger(Number(cid)) && Number(cid) > 0 ? cid : null;
  const queryClient = useQueryClient();
  const isNew = cid === "new";
  const [trustError, setTrustError] = useState("");
  const query = useQuery({
    queryKey: ["campaign", agent, campaignID],
    queryFn: () => {
      if (!agent || !campaignID) throw new Error("A valid agent and campaign ID are required.");
      return api<CampaignDetail>(`/api/agents/${agent}/campaigns/${campaignID}`);
    },
    enabled: !isNew && agent !== "" && campaignID !== null,
  });

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => {
      if (!agent || (!isNew && !campaignID)) throw new Error("A valid agent and campaign ID are required.");
      return api<CampaignDetail>(
        `/api/agents/${agent}/campaigns${isNew ? "" : `/${campaignID}`}`,
        { method: isNew ? "POST" : "PATCH", body: JSON.stringify(body) },
      );
    },
    onSuccess: async (saved) => {
      await queryClient.invalidateQueries({ queryKey: ["campaigns", agent] });
      if (isNew && "id" in saved) window.location.assign(`/agents/${agent}/campaigns/${saved.id}`);
      else if (!isNew) await query.refetch();
    },
  });
  const trust = useMutation({
    mutationFn: () => {
      if (!agent || !campaignID) throw new Error("A valid agent and campaign ID are required.");
      return api<CampaignDetail>(`/api/agents/${agent}/campaigns/${campaignID}`, {
        method: "PATCH",
        body: JSON.stringify({ trust: "review_all" }),
      });
    },
    onError: (err) => setTrustError(err instanceof ApiError ? err.fields.trust ?? err.message : "Could not change trust."),
    onSuccess: async () => {
      setTrustError("");
      await query.refetch();
    },
  });

  const [name, setName] = useState("");
  const [dailyCap, setDailyCap] = useState(5);
  const [minScore, setMinScore] = useState(50);
  const [status, setStatus] = useState("draft");
  const [segment, setSegment] = useState("A");
  const [channel, setChannel] = useState("email");
  const [steps, setSteps] = useState<Step[]>([
    { step_no: 1, offset_days: 0, brief: "One specific observation about their site, why it costs them customers, a one-line offer." },
  ]);
  const [variants] = useState<Variant[]>([{ name: "default", brief: "", active: true }]);

  if (!agent) return <p className="text-muted">This campaign has no valid agent scope.</p>;
  if (!isNew && !campaignID) return <p className="text-muted">Campaign IDs must be whole numbers.</p>;
  if (!isNew && query.isLoading) return <p className="text-muted">Loading campaign...</p>;

  const detail = query.data;
  const currentName = detail?.name ?? name;

  return (
    <div className="space-y-4">
      <p className="text-small text-muted"><Link to={`/agents/${agent}/campaigns`}>Campaigns</Link> / {isNew ? "New campaign" : currentName}</p>
      <div className="flex items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">{isNew ? "New campaign" : currentName}</h1>
          {!isNew && detail && (
            <p className="mt-1 text-muted">
              {statusLabel(detail.status)}{detail.trust.level === "trusted" ? " and trusted" : ""}. {detail.counts.enrolled} enrolled, {detail.counts.contacted} contacted, {detail.counts.replied} replied, {detail.counts.waiting} waiting for approval.
            </p>
          )}
        </div>
        <Button
          variant="primary"
          disabled={save.isPending || !agent || (!isNew && !campaignID)}
          onClick={() => save.mutate(isNew ? {
            name, segment, source: channel === "linkedin" ? "posts" : "osm", channel,
            countries: ["US"], daily_cap: dailyCap, min_score: minScore, status,
            steps, variants,
          } : {
            name: detail?.name, segment: detail?.segment, channel: detail?.channel,
            countries: detail?.countries.map((c) => c.code), daily_cap: detail?.daily_cap,
            min_score: detail?.min_score, status: detail?.status,
            steps: detail?.steps, variants: detail?.variants.map(({ id: _id, counts: _counts, ...v }) => v),
          })}
        >
          {isNew ? "Create campaign" : "Save changes"}
        </Button>
      </div>

      {!isNew && detail && (
        <>
          <section className="grid gap-4 border-b border-border py-5 frame:grid-cols-[280px_1fr]">
            <div><h2 className="text-section font-medium">Trust</h2><p className="mt-1 text-small text-muted">Every campaign starts at review all. After 20 approved sequences in a row, it becomes trusted.</p></div>
            <div className="rounded-card border p-5">
              <div className="flex items-center gap-2">
                <b className="font-medium">Trust</b>
                <span className={detail.trust.level === "trusted" ? "rounded-[4px] bg-pill-positive px-2 py-1 text-small text-pill-positive-ink" : "rounded-[4px] bg-pill-neutral px-2 py-1 text-small text-pill-neutral-ink"}>
                  {detail.trust.level === "trusted" ? "Trusted" : "Review all"}
                </span>
                {detail.trust.since && <span className="ml-auto text-small text-muted">since {detail.trust.since}</span>}
              </div>
              {detail.trust.level === "trusted" ? (
                <dl className="mt-4 grid grid-cols-[180px_1fr] gap-2 text-small">
                  <dt className="text-muted">Sent on their own</dt><dd className="tabular-nums">{detail.trust.sent_alone} sequences</dd>
                  <dt className="text-muted">Waited for you</dt><dd className="tabular-nums">{detail.trust.waited_for_you}</dd>
                  <dt className="text-muted">Spot checks</dt><dd className="tabular-nums">{detail.trust.spot_checks}</dd>
                </dl>
              ) : (
                <div className="mt-4">
                  <div className="flex justify-between text-small"><span>Approved in a row without an edit</span><b className="font-medium tabular-nums">{detail.trust.streak} of 20</b></div>
                  <div className="mt-2 h-2 overflow-hidden rounded-full bg-raised"><i className="block h-full bg-accent" style={{ width: `${Math.min(100, detail.trust.streak * 5)}%` }} /></div>
                  <p className="mt-2 text-small text-muted">{detail.trust.streak_left > 0 ? `${detail.trust.streak_left} more` : "This campaign is ready"} and this campaign becomes trusted. An edit or rejection starts the count again.</p>
                </div>
              )}
              {detail.trust.level === "trusted" && (
                <div className="mt-4 flex items-center justify-between border-t border-rule pt-4">
                  <span className="text-small text-muted">A spot check or changed sequence can return this campaign to review all.</span>
                  <Button variant="outline" onClick={() => trust.mutate()} disabled={trust.isPending}>Back to review all</Button>
                </div>
              )}
              {trustError && <p className="mt-2 text-small text-negative">{trustError}</p>}
            </div>
          </section>

          <section className="grid gap-4 border-b border-border py-5 frame:grid-cols-[280px_1fr]">
            <div><h2 className="text-section font-medium">Who to contact</h2><p className="mt-1 text-small text-muted">Only leads scoring at or above the minimum are enrolled.</p></div>
            <div className="grid gap-4 rounded-card border p-5 frame:grid-cols-3">
              <Field label="Name" value={detail.name} onChange={() => undefined} />
              <Field label="Segment" value={detail.segment === "A" ? "A. Weak website" : detail.segment === "B" ? "B. Asking for a developer" : "C. Agency needing capacity"} />
              <Field label="Channel" value={detail.channel === "email" ? "Email" : "LinkedIn"} />
              <Field label="New leads a day" value={String(detail.daily_cap)} />
              <Field label="Minimum score" value={String(detail.min_score)} />
              <Field label="Status" value={statusLabel(detail.status)} />
            </div>
          </section>

          <section className="grid gap-4 border-b border-border py-5 frame:grid-cols-[280px_1fr]">
            <div><h2 className="text-section font-medium">Countries</h2><p className="mt-1 text-small text-muted">Email goes only where the country's rule allows it.</p></div>
            <div className="overflow-hidden rounded-card border">
              {detail.countries.map((country) => (
                <div key={country.code} className="flex min-h-11 items-center justify-between border-b border-rule px-5 last:border-b-0">
                  <span>{country.name}</span><span className="text-small text-muted">{country.email_mode === "on" ? "Email on" : country.email_mode}</span>
                </div>
              ))}
            </div>
          </section>

          <section className="grid gap-4 border-b border-border py-5 frame:grid-cols-[280px_1fr]">
            <div><h2 className="text-section font-medium">The sequence</h2><p className="mt-1 text-small text-muted">Changing a step or angle sends the campaign back to review all.</p></div>
            <div className="grid gap-3 rounded-card border p-5">
              {detail.steps.map((step) => (
                <div key={step.step_no} className="grid grid-cols-[72px_1fr] gap-3">
                  <b className="pt-2 text-small font-medium">Day {step.offset_days}</b>
                  <textarea className="min-h-20 w-full rounded-control border border-border bg-surface p-3" value={step.brief} readOnly />
                </div>
              ))}
            </div>
          </section>

          <section className="grid gap-4 py-5 frame:grid-cols-[280px_1fr]">
            <div><h2 className="text-section font-medium">Angles</h2><p className="mt-1 text-small text-muted">Each lead gets one active angle at random.</p></div>
            <div className="overflow-hidden rounded-card border">
              <table className="w-full border-collapse tabular-nums">
                <thead><tr className="text-left text-small text-faint">{["Angle", "Enrolled", "Sent", "Replied", "In use"].map((label) => <th key={label} className="h-9 px-4 font-normal">{label}</th>)}</tr></thead>
                <tbody>
                  {detail.variants.map((variant) => (
                    <tr key={variant.id ?? variant.name} className="border-t border-rule">
                      <td className="px-4 py-3 font-medium">{variant.name}<span className="block text-small font-normal text-muted">{variant.brief}</span></td>
                      <td className="px-4 py-3 text-right">{variant.counts?.enrolled ?? 0}</td>
                      <td className="px-4 py-3 text-right">{variant.counts?.sent ?? 0}</td>
                      <td className="px-4 py-3 text-right">{variant.counts?.replied ?? 0}</td>
                      <td className="px-4 py-3 text-right">{variant.active ? "Yes" : "No"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}

      {isNew && (
        <section className="grid gap-4 border-t border-border py-5 frame:grid-cols-[280px_1fr]">
          <div><h2 className="text-section font-medium">Campaign setup</h2></div>
          <div className="grid gap-4 rounded-card border p-5 frame:grid-cols-3">
            <Field label="Name" value={name} onChange={setName} />
            <Field label="Segment" value={segment} onChange={setSegment} />
            <Field label="Channel" value={channel} onChange={setChannel} />
            <Field label="New leads a day" value={String(dailyCap)} onChange={(v) => setDailyCap(Number(v))} />
            <Field label="Minimum score" value={String(minScore)} onChange={(v) => setMinScore(Number(v))} />
            <Field label="Status" value={status} onChange={setStatus} />
            <div className="frame:col-span-3">
              <Label htmlFor="step-brief">First step brief</Label>
              <textarea id="step-brief" className="mt-2 min-h-20 w-full rounded-control border border-border bg-surface p-3" value={steps[0]?.brief ?? ""} onChange={(e) => setSteps([{ step_no: 1, offset_days: 0, brief: e.target.value }])} />
            </div>
          </div>
        </section>
      )}
      {save.isError && <p className="text-small text-negative">The campaign could not be saved.</p>}
    </div>
  );
}

function statusLabel(status: string): string {
  return status === "active" ? "Active" : status === "paused" ? "Paused" : "Draft";
}

function Field({ label, value, onChange }: { label: string; value: string; onChange?: (value: string) => void }) {
  return (
    <div>
      <Label>{label}</Label>
      {onChange ? <Input className="mt-2" value={value} onChange={(e) => onChange(e.currentTarget.value)} /> : <div className="mt-2 rounded-control border px-3 py-2">{value}</div>}
    </div>
  );
}
