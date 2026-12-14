import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { type CampaignForm, formOf, newCampaignForm, saveBody, type VariantRow } from "./campaign-form";
import { campaignIDParam, statusLabel } from "./campaign-utils";
import { Countries, type Country, Phrases, WhereToHunt, WhoToContact } from "./CampaignFields";
import { Angles, Steps } from "./CampaignSequence";
import { type StepResult, StepResults } from "./StepResults";

interface CampaignDetail {
  id: number;
  name: string;
  segment: string;
  source: string;
  source_config?: Record<string, unknown>;
  channel: string;
  countries: { code: string; name: string; email_mode: string }[];
  daily_cap: number;
  min_score: number;
  status: string;
  steps: { step_no: number; offset_days: number; brief: string }[];
  variants: (VariantRow & { id?: number; counts?: { enrolled: number; sent: number; replied: number; positive: number } })[];
  trust: { level: string; streak: number; streak_left: number; sent_alone: number; waited_for_you: number; spot_checks: number; first_spot_check_id?: number; since?: string; send_without_review: boolean };
  counts: { enrolled: number; contacted: number; replied: number; waiting: number };
  step_results: StepResult[];
  warnings: string[];
}

export function Campaign() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const cid = useParams().cid ?? "";
  const [search] = useSearchParams();
  const isNew = cid === "new";
  const campaignID = campaignIDParam(cid);
  const query = useQuery({
    queryKey: ["campaign", agent, campaignID],
    queryFn: () => api<CampaignDetail>(`/api/agents/${agent}/campaigns/${campaignID}`),
    enabled: !isNew && agent !== "" && campaignID !== null,
  });
  const countries = useQuery({
    queryKey: ["agent", agent, "countries"],
    queryFn: () => api<{ countries: Country[] }>(`/api/agents/${agent}/settings/countries`),
    enabled: agent !== "",
  });

  if (!agent) return <p className="text-muted">This campaign has no valid agent scope.</p>;
  if (!isNew && !campaignID) return <p className="text-muted">Campaign IDs must be whole numbers.</p>;
  if (!isNew && query.isError) return <p className="text-muted">This campaign could not be loaded.</p>;
  if ((!isNew && !query.data) || !countries.data) return <p className="text-muted">Loading campaign...</p>;
  return (
    <CampaignEditor
      key={cid}
      agent={agent}
      detail={isNew ? undefined : query.data}
      countries={countries.data.countries}
      initial={query.data && !isNew ? formOf(query.data) : newCampaignForm(search.get("channel"))}
    />
  );
}

// shownErrors are the fields a section shows its own message beneath.
const shownErrors = ["name", "segment", "channel", "status", "daily_cap", "min_score", "phrases", "categories", "countries", "steps", "variants"];

function CampaignEditor({ agent, detail, countries, initial }: {
  agent: string; detail?: CampaignDetail; countries: Country[]; initial: CampaignForm;
}) {
  const [form, setForm] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const set = (patch: Partial<CampaignForm>) => setForm((f) => ({ ...f, ...patch }));
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: (body: object) => api<CampaignDetail>(`/api/agents/${agent}/campaigns${detail ? `/${detail.id}` : ""}`,
      { method: detail ? "PATCH" : "POST", body: JSON.stringify(body) }),
    onSuccess: async (saved) => {
      setErrors({});
      await queryClient.invalidateQueries({ queryKey: ["campaigns", agent] });
      if (!detail) return navigate(`/agents/${agent}/campaigns/${saved.id}`);
      queryClient.setQueryData(["campaign", agent, String(detail.id)], saved);
      setForm(formOf(saved));
    },
    onError: (err) => setErrors(err instanceof ApiError && Object.keys(err.fields).length > 0 ? err.fields : { form: "The campaign could not be saved." }),
  });
  const submit = () => {
    const out = saveBody(form, detail && { source: detail.source, source_config: detail.source_config });
    setErrors(out.errors);
    if (Object.keys(out.errors).length === 0) save.mutate(out.body);
  };
  const other = Object.entries(errors).filter(([field]) => !shownErrors.includes(field)).map(([, message]) => message);
  const props = { form, set, errors };
  const email = form.channel !== "linkedin";
  return (
    <div>
      <Header agent={agent} detail={detail} form={form} saving={save.isPending} onSave={submit} />
      {Object.keys(errors).length > 0 && (
        <p role="alert" className="mt-3 text-small text-negative">The campaign was not saved. {other.length > 0 ? other.join(" ") : "Fix the fields marked below."}</p>
      )}
      {detail && detail.warnings.length > 0 && <Warnings warnings={detail.warnings} />}
      <div className="mt-4 border-t border-border" />
      {detail && detail.channel === "email" && <Trust agent={agent} detail={detail} />}
      <WhoToContact {...props} />
      {!email && <Phrases {...props} saved={detail?.source === "posts" ? initial.phrases : []} />}
      {email && <WhereToHunt {...props} agent={agent} countries={countries} />}
      {email && <Countries {...props} agent={agent} countries={countries} />}
      {email && <Steps {...props} />}
      {detail?.channel === "email" && <StepResults steps={detail.step_results} />}
      <Angles {...props} counts={Object.fromEntries((detail?.variants ?? []).map((v) => [v.name, v.counts ?? { enrolled: 0, sent: 0, replied: 0, positive: 0 }]))} />
    </div>
  );
}

function Header({ agent, detail, form, saving, onSave }: {
  agent: string; detail?: CampaignDetail; form: CampaignForm; saving: boolean; onSave: () => void;
}) {
  const title = detail ? detail.name : "New campaign";
  const phrases = form.phrases.filter((p) => p.trim() !== "").length;
  return (
    <>
      <p className="text-small text-muted"><Link to={`/agents/${agent}/campaigns`}>Campaigns</Link> / {title}</p>
      <div className="mt-4 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">{title}</h1>
          <p className="mt-1 text-muted">
            {!detail && <><b className="font-medium text-ink">Not saved yet.</b> A draft campaign runs nothing until you make it active.</>}
            {detail && <b className="font-medium text-ink">{statusLabel(detail.status)}{detail.trust.level === "trusted" ? " and trusted" : ""}. </b>}
            {detail?.channel === "linkedin" && `${phrases} ${phrases === 1 ? "search phrase" : "search phrases"} on LinkedIn.`}
            {detail && detail.channel !== "linkedin" && `${detail.counts.enrolled} enrolled, ${detail.counts.contacted} contacted, ${detail.counts.replied} replied, ${detail.counts.waiting} waiting for approval.`}
          </p>
        </div>
        <Button variant="primary" size="lg" disabled={saving} onClick={onSave}>{detail ? "Save changes" : "Create campaign"}</Button>
      </div>
    </>
  );
}

function Warnings({ warnings }: { warnings: string[] }) {
  return (
    <div role="status" className="mt-4 rounded-card border bg-surface p-4">
      <b className="font-medium">The campaign is active, but it will not send until these are fixed:</b>
      <ul className="mt-2 list-disc pl-5 text-muted">{warnings.map((w) => <li key={w}>{w}</li>)}</ul>
    </div>
  );
}

function Trust({ agent, detail }: { agent: string; detail: CampaignDetail }) {
  const queryClient = useQueryClient();
  const [error, setError] = useState("");
  const trust = useMutation({
    mutationFn: () => api<CampaignDetail>(`/api/agents/${agent}/campaigns/${detail.id}`, { method: "PATCH", body: JSON.stringify({ trust: "review_all" }) }),
    onError: (err) => setError(err instanceof ApiError ? err.fields.trust ?? err.message : "Could not change trust."),
    onSuccess: (saved) => {
      setError("");
      queryClient.setQueryData(["campaign", agent, String(detail.id)], saved);
    },
  });
  const t = detail.trust;
  const trusted = t.level === "trusted";
  return (
    <section className="grid gap-4 border-b border-border py-5 frame:grid-cols-[280px_1fr]">
      <div><h2 className="text-section font-medium">Trust</h2><p className="mt-1 text-small text-muted">Every campaign starts at review all. After 20 approved sequences in a row, it becomes trusted.</p></div>
      <div className="rounded-card border bg-surface p-5">
        <div className="flex items-center gap-2">
          <b className="font-medium">Trust</b>
          <span className={trusted ? "rounded-[4px] bg-pill-positive px-2 py-1 text-small text-pill-positive-ink" : "rounded-[4px] bg-pill-neutral px-2 py-1 text-small text-pill-neutral-ink"}>{trusted ? "Trusted" : "Review all"}</span>
          {t.since && <span className="ml-auto text-small text-muted">since {t.since}</span>}
        </div>
        {trusted && !t.send_without_review && (
          <p className="mt-3">Trusted, but every email still waits for you. You can change that in <Link className="underline" to={`/agents/${agent}/settings`}>Settings</Link>.</p>
        )}
        {trusted ? (
          <dl className="mt-4 grid grid-cols-[180px_1fr] gap-2 text-small">
            <dt className="text-muted">Sent on their own</dt><dd className="tabular-nums">{t.sent_alone} sequences</dd>
            <dt className="text-muted">Waited for you</dt><dd className="tabular-nums">{t.waited_for_you}</dd>
            <dt className="text-muted">Spot checks</dt>
            <dd className="tabular-nums">{t.spot_checks > 0 ? <>{t.spot_checks} to look at <Link className="underline" to={`/agents/${agent}/approvals?item=${t.first_spot_check_id}`}>Open</Link></> : "None to look at. One in ten is shown after it was sent."}</dd>
          </dl>
        ) : (
          <div className="mt-4">
            <div className="flex justify-between text-small"><span>Approved in a row without an edit</span><b className="font-medium tabular-nums">{t.streak} of 20</b></div>
            <div className="mt-2 h-2 overflow-hidden rounded-full bg-raised"><i className="block h-full bg-accent" style={{ width: `${Math.min(100, t.streak * 5)}%` }} /></div>
            <p className="mt-2 text-small text-muted">{t.streak_left > 0 ? `${t.streak_left} more` : "This campaign is ready"} and this campaign becomes trusted. An edit or rejection starts the count again.</p>
          </div>
        )}
        {trusted && (
          <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-rule pt-4">
            <span className="text-small text-muted">It goes back to review all on its own when you edit or reject a spot check, when a mailbox pauses for stop requests, or when you change the sequence or the angles.</span>
            <Button onClick={() => trust.mutate()} disabled={trust.isPending}>Back to review all</Button>
          </div>
        )}
        {error && <p className="mt-2 text-small text-negative">{error}</p>}
      </div>
    </section>
  );
}
