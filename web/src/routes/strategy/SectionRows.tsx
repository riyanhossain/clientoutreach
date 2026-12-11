import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api } from "../../api/client";
import { Pill } from "../../components/Pill";
import { SequenceStrip } from "../../components/SequenceStrip";
import { Button } from "../../components/ui/button";
import { scopePath } from "../../nav";
import { type Section, type Step, tones, type Version } from "./sections";

/** VersionHead is a version's number, status and origin, with what it means now. */
export function VersionHead({ v }: { v: Version }) {
  return (
    <div className="grid min-w-0 gap-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <b className="font-medium tabular-nums">Version {v.version}</b>
        <Pill tone={tones[v.status]}>{v.status_label}</Pill>
        <span className="text-small text-muted tabular-nums">{v.origin}</span>
      </div>
      {(v.summary || v.dictated_text) && (
        <p className="text-small text-muted">
          {v.summary}
          {v.dictated_text && ` Filed from what you wrote: "${v.dictated_text}"`}
        </p>
      )}
    </div>
  );
}

/** StepsStrip shows a sequence's planned emails on its days. */
export function StepsStrip({ steps }: { steps: Step[] }) {
  if (steps.length === 0) return null;
  const last = Math.max(...steps.map((s) => s.OffsetDays));
  return (
    <div className="max-w-[300px]">
      <SequenceStrip
        days={Math.max(last, 1)}
        steps={steps.map((s, i) => ({
          day: s.OffsetDays,
          kind: "planned",
          label: `Step ${i + 1} on day ${s.OffsetDays}`,
          tag: `Day ${s.OffsetDays}`,
        }))}
      />
    </div>
  );
}

const chips = (xs: string[] | null, mono?: boolean) =>
  xs?.length ? (
    <span className="flex flex-wrap gap-1.5">
      {xs.map((x) => (
        <span key={x} className={`rounded-control bg-raised px-2 py-0.5 ${mono ? "font-mono text-small" : ""}`}>
          {x}
        </span>
      ))}
    </span>
  ) : (
    <span className="text-muted">None</span>
  );

function Where({ s, webSearch }: { s: Section; webSearch: boolean }) {
  const { places, categories, overture_categories, phrases, pages } = s.where;
  const rows: [string, ReactNode][] = [
    ["Places", chips(places?.map((p) => `${p.name}, ${p.country}`) ?? null)],
    ["Map categories", chips(categories, true)],
    ["Overture categories", chips(overture_categories, true)],
    [
      "Search phrases",
      phrases?.length ? (
        <ul className="grid list-disc gap-1 pl-4">
          {phrases.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      ) : (
        <span className="text-muted">{webSearch ? "None (map data only)" : "Not available without web search"}</span>
      ),
    ],
    [
      "Pages to read",
      pages?.length ? (
        <ul className="grid list-disc gap-1 pl-4 font-mono text-small break-all">
          {pages.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      ) : (
        <span className="text-muted">None</span>
      ),
    ],
  ];
  return (
    <dl className="grid gap-x-4 gap-y-2 min-[521px]:grid-cols-[150px_minmax(0,1fr)]">
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="min-w-0">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

/**
 * SectionRows shows versions' email sections row by row, side by side when
 * there are two, so a proposal reads against the version running now.
 */
export function SectionRows({ versions, webSearch }: { versions: Version[]; webSearch: boolean }) {
  const row = (label: string, cell: (s: Section) => ReactNode) => (
    <div className="border-t border-rule px-5 py-4">
      <p className="mb-2 text-small text-muted">{label}</p>
      <div className={`grid gap-4 ${versions.length > 1 ? "frame:grid-cols-2 frame:gap-6" : ""}`}>
        {versions.map((v) => (
          <div key={v.id} className="min-w-0">
            {versions.length > 1 && <p className="mb-1 text-small text-faint frame:hidden">Version {v.version}</p>}
            {v.section ? cell(v.section) : <span className="text-muted">Not written yet</span>}
          </div>
        ))}
      </div>
    </div>
  );
  return (
    <>
      {row("Who to reach", (s) => <p>{s.who}</p>)}
      {row("Where to find them", (s) => <Where s={s} webSearch={webSearch} />)}
      {row("What makes a fit, and which kind of evidence", (s) => (
        <div className="grid justify-items-start gap-1.5">
          <Pill>{s.evidence === "site_check" ? "Website check" : "Quotes from their own site"}</Pill>
          <p className="text-muted">{s.fit}</p>
        </div>
      ))}
      {row("The angles", (s) => (
        <ol className="grid list-decimal gap-1.5 pl-4">
          {(s.angles ?? []).map((a) => (
            <li key={a}>{a}</li>
          ))}
        </ol>
      ))}
      {row("The steps and days", (s) => (
        <div className="grid gap-2.5">
          <StepsStrip steps={s.steps ?? []} />
          {(s.steps ?? []).map((st) => (
            <p key={st.StepNo}>
              <span className="font-medium tabular-nums">Day {st.OffsetDays}</span> <span className="text-muted">{st.Brief}</span>
            </p>
          ))}
        </div>
      ))}
      {row("Daily volume", (s) => (
        <p>
          <span className="font-medium tabular-nums">{s.daily_volume}</span> new contacts a day{" "}
          <span className="text-muted">(within this agent's mailbox and server caps)</span>
        </p>
      ))}
      {row("When to stop", (s) => <p>{s.stop_when}</p>)}
      {row("How success is judged", (s) => <p>{s.success}</p>)}
    </>
  );
}

/** Decide is the bar under a version: discard, edit and approve a proposal, or edit any other version. */
export function Decide({ agent, v, note, onDone }: { agent: string; v: Version; note: string; onDone?: () => void }) {
  const qc = useQueryClient();
  const decide = useMutation({
    mutationFn: (action: "approve" | "discard") =>
      api(`/api/agents/${agent}/strategy/${v.id}/${action}`, { method: "POST" }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["strategy", agent] });
      onDone?.();
    },
  });
  const proposed = v.status === "proposed";
  return (
    <div className="flex flex-wrap items-center gap-2 border-t px-5 py-3">
      <span className="min-w-0 flex-1 basis-full text-small text-muted frame:basis-0">{note}</span>
      {decide.error && (
        <span role="alert" className="text-small text-negative">
          {decide.error.message}
        </span>
      )}
      {proposed && (
        <Button variant="ghost" className="text-negative" disabled={decide.isPending} onClick={() => decide.mutate("discard")}>
          Discard
        </Button>
      )}
      <Button asChild>
        <Link to={scopePath(agent, `strategy/${v.id}/edit`)}>Edit</Link>
      </Button>
      {proposed && (
        <Button variant="primary" disabled={decide.isPending} onClick={() => decide.mutate("approve")}>
          Approve version {v.version}
        </Button>
      )}
    </div>
  );
}
