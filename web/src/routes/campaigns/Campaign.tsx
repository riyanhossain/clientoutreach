import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { FlaskConical, type LucideIcon, Mail, MapPin, Search, ShieldCheck, Users } from "lucide-react";
import { useLocation, useNavigate, useParams, useSearchParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { PageHeader } from "../../components/PageHeader";
import { Pill } from "../../components/Pill";
import { Tabs } from "../../components/Tabs";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import {
  type CampaignForm, type CampaignTab, campaignTabs, formOf, newCampaignForm, saveBody, tabFromAddress, tabOf, type VariantRow,
} from "./campaign-form";
import { campaignIDParam, statusLabel } from "./campaign-utils";
import { Countries, type Country, Phrases, WhereToHunt, WhoToContact } from "./CampaignFields";
import { Angles, Steps } from "./CampaignSequence";
import { Trust, TrustPanel } from "./CampaignTrust";
import { type StepResult, StepResults } from "./StepResults";

/** CampaignDetail is a campaign as GET /api/agents/{id}/campaigns/{cid} answers it. */
export interface CampaignDetail {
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

const tabIcons: Record<CampaignTab, LucideIcon> = { sequence: Mail, angles: FlaskConical, who: MapPin, trust: ShieldCheck, phrases: Search };

function CampaignEditor({ agent, detail, countries, initial }: {
  agent: string; detail?: CampaignDetail; countries: Country[]; initial: CampaignForm;
}) {
  const [form, setForm] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [search, setSearch] = useSearchParams();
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
  const email = form.channel !== "linkedin";
  const tabs = campaignTabs(email);
  const tab = tabFromAddress(tabs, search.get("tab"));
  // An error whose field no tab here shows goes in the line at the top, so none is lost.
  const marked = new Set(Object.keys(errors).map(tabOf).filter((t) => tabs.some((x) => x.id === t)));
  const other = Object.entries(errors).filter(([field]) => !marked.has(tabOf(field))).map(([, message]) => message);
  const markedNames = tabs.filter((t) => marked.has(t.id)).map((t) => t.label);
  const counts: Partial<Record<CampaignTab, number>> = {
    sequence: form.steps.length, angles: form.variants.length,
    who: email ? form.countries.length : undefined, phrases: form.phrases.filter((p) => p.trim() !== "").length,
  };
  const props = { form, set, errors };
  return (
    <div>
      <Header detail={detail} form={form} saving={save.isPending} onSave={submit} />
      {Object.keys(errors).length > 0 && (
        <p role="alert" className="-mt-2 mb-4 text-small text-negative">
          The campaign was not saved. {other.join(" ")}{other.length > 0 && markedNames.length > 0 ? " " : ""}
          {markedNames.length > 0 && `Fix the fields marked in ${joinAnd(markedNames)}.`}
        </p>
      )}
      {detail && detail.warnings.length > 0 && <Warnings warnings={detail.warnings} />}
      <Tabs label="Campaign" current={tab}
        items={tabs.map((t) => ({ ...t, icon: t.id === "who" && !email ? Users : tabIcons[t.id], count: counts[t.id], error: marked.has(t.id) }))}
        onSelect={(id) => setSearch((p) => { p.set("tab", id); return p; }, { replace: true })} />
      <div className="grid gap-4">
        {tab === "sequence" && <Steps {...props} />}
        {tab === "sequence" && detail?.channel === "email" && <StepResults steps={detail.step_results} />}
        {tab === "angles" && <Angles {...props} counts={Object.fromEntries((detail?.variants ?? []).map((v) => [v.name, v.counts ?? { enrolled: 0, sent: 0, replied: 0, positive: 0 }]))} />}
        {tab === "who" && <WhoToContact {...props} />}
        {tab === "who" && email && <WhereToHunt {...props} agent={agent} countries={countries} />}
        {tab === "who" && email && <Countries {...props} agent={agent} countries={countries} />}
        {tab === "phrases" && <Phrases {...props} saved={detail?.source === "posts" ? initial.phrases : []} />}
        {tab === "trust" && (detail?.channel === "email" ? <Trust agent={agent} detail={detail} /> : <TrustPanel />)}
      </div>
    </div>
  );
}

function joinAnd(names: string[]): string {
  return names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

function Header({ detail, form, saving, onSave }: {
  detail?: CampaignDetail; form: CampaignForm; saving: boolean; onSave: () => void;
}) {
  const phrases = form.phrases.filter((p) => p.trim() !== "").length;
  const trusted = detail?.trust.level === "trusted";
  return (
    <PageHeader
      title={detail ? detail.name : "New campaign"}
      pills={detail && (
        <>
          <Pill tone={detail.status === "active" ? "positive" : "neutral"}>{statusLabel(detail.status)}</Pill>
          <Pill tone={trusted ? "positive" : "neutral"}>{trusted ? "Trusted" : "Review all"}</Pill>
        </>
      )}
      sub={
        <span className="tabular-nums">
          {!detail && <><b>Not saved yet.</b> A draft campaign runs nothing until you make it active.</>}
          {detail?.channel === "linkedin" && `${phrases} ${phrases === 1 ? "search phrase" : "search phrases"} on LinkedIn.`}
          {detail && detail.channel !== "linkedin" && `${detail.counts.enrolled} enrolled, ${detail.counts.contacted} contacted, ${detail.counts.replied} replied, ${detail.counts.waiting} waiting for approval.`}
        </span>
      }
      actions={<Button variant="primary" size="lg" disabled={saving} onClick={onSave}>{detail ? "Save changes" : "Create campaign"}</Button>}
    />
  );
}

function Warnings({ warnings }: { warnings: string[] }) {
  return (
    <div role="status" className="mb-5 rounded-card border bg-surface p-4">
      <b className="font-medium">The campaign is active, but it will not send until these are fixed:</b>
      <ul className="mt-2 list-disc pl-5 text-muted">{warnings.map((w) => <li key={w}>{w}</li>)}</ul>
    </div>
  );
}
