import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { api, ApiError } from "../../api/client";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { agentOf, scopePath } from "../../nav";
import { AreaField, Block } from "./Block";
import { StepsStrip } from "./SectionRows";
import { type Form, formOf, type Section, sectionOf, versionIn, type VersionPage } from "./sections";

/** StrategyEdit edits a version field by field; saving makes a new proposed version. */
export function StrategyEdit() {
  const { pathname } = useLocation();
  const agent = agentOf(pathname);
  const sid = versionIn(pathname, "/edit");
  const q = useQuery({
    queryKey: ["strategy", agent, sid],
    queryFn: () => api<VersionPage>(`/api/agents/${agent}/strategy/${sid}`),
    enabled: agent !== null && sid !== null,
  });
  if (!agent || !sid) return null;
  if (q.isError) return <p role="alert">This version could not be read. {q.error.message}</p>;
  if (!q.data) return <p className="text-muted">Loading…</p>;
  return <Editor key={q.data.id} agent={agent} v={q.data} />;
}

const evidenceKinds = [
  {
    value: "quotes",
    title: "Quotes from the lead's own site",
    text: "Reads up to 3 pages on their site and keeps exact quotes bearing on what they do, who they serve, and a visible need.",
  },
  {
    value: "site_check",
    title: "Website check",
    text: "Checks mobile layout, load speed, freshness and HTTPS. Available only when map places are set.",
  },
];

function Editor({ agent, v }: { agent: string; v: VersionPage }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const back = scopePath(agent, "strategy");
  const [form, setForm] = useState(() => formOf(v.section));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const save = useMutation({
    mutationFn: (section: Section) =>
      api(`/api/agents/${agent}/strategy/${v.id}/edit`, { method: "POST", body: JSON.stringify({ sections: [section] }) }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["strategy", agent] });
      navigate(back);
    },
    onError: (e) => setErrors(e instanceof ApiError ? e.fields : {}),
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const { section, errors } = sectionOf(form, v.web_search);
    setErrors(errors);
    if (Object.keys(errors).length === 0) save.mutate(section);
  };
  const area = (id: keyof Form, label: string, more?: { hint?: string; mono?: boolean }) => (
    <AreaField id={id} label={label} value={form[id]} error={errors[id]} onChange={(x) => setForm({ ...form, [id]: x })} {...more} />
  );
  const input = (id: keyof Form, label: string) => (
    <Field
      id={id}
      label={label}
      inputMode="numeric"
      className="tabular-nums"
      value={form[id]}
      error={errors[id]}
      onChange={(e) => setForm({ ...form, [id]: e.target.value })}
    />
  );
  const problems = Object.keys(errors).length;
  const steps = sectionOf(form, v.web_search).section.steps?.filter((s) => Number.isInteger(s.OffsetDays)) ?? [];
  const phrases = form.phrases.split("\n").filter((l) => l.trim()).length;

  return (
    <form onSubmit={submit} noValidate>
      <p className="mb-2 text-small text-muted">
        <Link className="underline" to={back}>
          Strategy
        </Link>{" "}
        / Edit version {v.version}
      </p>
      <div className="mb-2 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold tabular-nums">Edit version {v.version}</h1>
          <p className="mt-1 max-w-[80ch] text-muted">
            <b className="font-medium text-ink">Saving creates a new proposed version</b>
            {v.approved_version
              ? ` and leaves version ${v.approved_version} running until you approve the new one.`
              : " that waits for your approval before anything runs."}
          </p>
        </div>
        <div className="flex gap-2">
          <Button asChild>
            <Link to={back}>Cancel</Link>
          </Button>
          <Button type="submit" variant="primary" disabled={save.isPending}>
            Save as proposed version
          </Button>
        </div>
      </div>
      {problems > 0 && (
        <p role="alert" className="mt-4 rounded-card bg-pill-negative px-4 py-3 text-pill-negative-ink tabular-nums">
          <b className="font-medium">
            {problems} {problems === 1 ? "field needs" : "fields need"} fixing before this version can be saved.
          </b>{" "}
          Nothing was created yet; each problem is shown beside its field below.
        </p>
      )}
      {save.error && !(save.error instanceof ApiError && save.error.code === "invalid") && (
        <p role="alert" className="mt-4 text-negative">
          {save.error.message}
        </p>
      )}

      <Block title="Who to reach" desc="One section for Email. Describe the businesses this agent should contact in plain words.">
        <dl className="grid gap-3 min-[521px]:grid-cols-2">
          <div>
            <dt className="text-small text-muted">Channel</dt>
            <dd className="mt-1 rounded-control bg-raised px-3 py-1.5">Email</dd>
          </div>
          <div>
            <dt className="text-small text-muted">Based on</dt>
            <dd className="mt-1 rounded-control bg-raised px-3 py-1.5 tabular-nums">{v.based_on}</dd>
          </div>
        </dl>
        {area("who", "Who to reach")}
      </Block>

      <Block
        title="Where to find them"
        desc="Give at least one source: open map places with map or Overture categories, web search phrases, or specific listing pages to read. Places must be in countries where cold email is switched on."
      >
        {errors.where && (
          <p role="alert" className="text-small text-negative">
            {errors.where}
          </p>
        )}
        {area("places", "Places (one town or city per line, with country)")}
        {area("categories", "Map categories (one per line, such as healthcare=dentist)", { mono: true })}
        {area("overture_categories", "Overture categories (one per line, such as dental_clinic)", { mono: true })}
        {v.web_search ? (
          area("phrases", "Search phrases (up to 10, one per line)", {
            hint: `${phrases} of 10 phrases used. Only offered when web search is set up.`,
          })
        ) : (
          <p className="text-small text-muted">Web search is not set up on this agent, so search phrases are not offered here.</p>
        )}
        {area("pages", "Pages to read (up to 20 listing URLs, one per line)", { mono: true })}
      </Block>

      <Block title="Fit and evidence" desc="Choose what the agent gathers from each lead's site and how scoring should judge whether they fit your brief.">
        <fieldset className="grid gap-2">
          <legend className="mb-2 font-medium">Kind of evidence</legend>
          <div className="grid gap-3 min-[521px]:grid-cols-2">
            {evidenceKinds.map((k) => (
              <label
                key={k.value}
                className="grid cursor-pointer gap-1 rounded-control border border-control p-3 has-checked:border-ink has-focus-visible:outline-2 has-focus-visible:outline-accent"
              >
                <input
                  type="radio"
                  name="evidence"
                  value={k.value}
                  checked={form.evidence === k.value}
                  onChange={() => setForm({ ...form, evidence: k.value })}
                  className="sr-only"
                />
                <b className="font-medium">{k.title}</b>
                <span className="text-small text-muted">{k.text}</span>
              </label>
            ))}
          </div>
          {errors.evidence && (
            <p role="alert" className="text-small text-negative">
              {errors.evidence}
            </p>
          )}
        </fieldset>
        {area("fit", "What makes a lead a fit on their own site", {
          hint: "Scoring and evidence gathering look for this on the lead's own pages.",
        })}
      </Block>

      <Block
        title="The angles"
        desc="One or two opening angles. Each angle becomes a campaign variant; changing an angle returns a trusted campaign to review all."
      >
        {area("angle_1", "Angle 1")}
        {area("angle_2", "Angle 2 (optional)", { hint: "At most 2 angles." })}
      </Block>

      <Block
        title="The steps and days"
        desc={
          <>
            <p>Between 1 and 3 emails. Day 0 is the first email; any reply or stop request cancels the remaining steps.</p>
            <div className="mt-2">
              <StepsStrip steps={steps} />
            </div>
          </>
        }
      >
        {[1, 2, 3].map((n) => (
          <div key={n} className="grid items-start gap-4 min-[521px]:grid-cols-[96px_minmax(0,1fr)]">
            {input(`step_${n}_day` as keyof Form, `Step ${n} day`)}
            {area(`step_${n}_brief` as keyof Form, `What step ${n} says`)}
          </div>
        ))}
        <p className="text-small text-muted">1 to 3 steps. Changing a step returns a trusted campaign to review all.</p>
      </Block>

      <Block
        title="Volume, stopping and success"
        desc="Daily volume sets the campaign's target from 1 to 50 new contacts a day. Your mailbox warm-up and server caps still apply on every send."
      >
        <div className="max-w-[340px]">{input("daily_volume", "Daily volume (1 to 50)")}</div>
        <div className="grid gap-4 min-[521px]:grid-cols-2">
          {area("stop_when", "When to stop")}
          {area("success", "How success is judged")}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-rule pt-3">
          <span className="text-small text-muted tabular-nums">
            Valid edits save as version {v.next_version} (Proposed, edited by you) and return to Strategy for approval.
          </span>
          <div className="flex gap-2">
            <Button asChild>
              <Link to={back}>Cancel</Link>
            </Button>
            <Button type="submit" disabled={save.isPending}>
              Save as proposed version
            </Button>
          </div>
        </div>
      </Block>
    </form>
  );
}
