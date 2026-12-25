import { Link2, X } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { Pill } from "../../components/Pill";
import { SequenceStrip } from "../../components/SequenceStrip";
import { scopePath } from "../../nav";
import { bearsOn, type Item, plan } from "./items";

/**
 * Aside is the evidence beside the draft: the plan, why the lead qualified,
 * and the quotes from their site. Drafts do not record which quote backs
 * which phrase, so the quotes stand beside the email without highlights; only
 * the one quote or finding email 1 is built on is marked.
 */
export function Aside({ agent, v }: { agent: string; v: Item }) {
  const sequence = v.kind === "sequence" || v.kind === "spot";
  const p = plan(v);
  return (
    <aside className="grid gap-5 [&>section+section]:border-t [&>section+section]:border-rule [&>section+section]:pt-5">
      {sequence && (
        <Section title="Planned" meta={p.note}>
          <SequenceStrip days={p.days} steps={p.steps} today={v.today} />
          <p className="mt-1 text-muted tabular-nums">{v.planned}</p>
        </Section>
      )}
      {v.kind === "spot" && (
        <Section title="Campaign">
          <p>
            {v.campaign}{" "}
            <span className="text-muted">
              {v.trusted_since ? `trusted since ${v.trusted_since}` : "back at review all"},{" "}
              <Link to={scopePath(agent, `campaigns/${v.campaign_id}`)} className="underline">
                see its trust
              </Link>
            </span>
          </p>
          <div className="mt-2 flex flex-wrap gap-1.5">
            <Pill tone="positive">Code checks</Pill>
            <Pill tone="positive">No missing facts</Pill>
            <Pill tone="positive">Fact check</Pill>
          </div>
          <dl className="mt-3 grid gap-2 text-muted">
            <Choice term="Looks right">keeps the campaign trusted.</Choice>
            <Choice term="Edit">
              changes the emails still to come, and sends {v.campaign} back to review all: every new sequence waits for
              you again.
            </Choice>
            <Choice term="Reject">
              stops this sequence, so nothing more goes to this lead, and sends the campaign back to review all.
            </Choice>
          </dl>
        </Section>
      )}
      {v.kind !== "social" && (
        <Section title="Why this lead">
          {v.scored ? (
            <>
              <p className="flex items-baseline gap-1.5">
                <b className="text-kpi font-medium tabular-nums">{v.score}</b>
                <span className="text-muted">out of 100</span>
              </p>
              {v.score_reason && <p className="mt-1.5">{v.score_reason}</p>}
            </>
          ) : (
            <p className="text-muted">Not scored yet.</p>
          )}
          <div className="mt-3 grid gap-2">
            {!v.checked && <p className="text-muted">Site not checked yet.</p>}
            {v.checked && v.findings.length === 0 && <p className="text-muted">No problems found on their site.</p>}
            {v.findings.map((f) => (
              <div key={f.code} className={`flex items-baseline gap-2 ${f.built_on ? marked + " py-2" : ""}`}>
                <X aria-hidden="true" className="relative top-0.5 size-3.5 flex-none text-negative" />
                <span>
                  {f.built_on && <BuiltOn />}
                  {f.label}
                  {f.detail && <span className="block text-small text-muted">{f.detail}</span>}
                </span>
              </div>
            ))}
          </div>
        </Section>
      )}
      {v.quotes.length > 0 && (
        <Section title="From their site" meta={v.quotes.length === 1 ? "1 quote" : `${v.quotes.length} quotes`}>
          {v.quotes.map((q) => (
            <div
              key={q.page_url + q.quote}
              className={`grid gap-1 border-rule py-3 [&+&]:border-t ${q.built_on ? marked : "first-of-type:pt-0"}`}
            >
              {q.built_on && <BuiltOn />}
              <q>{q.quote}</q>
              <span className="flex min-w-0 items-center gap-1.5 text-small text-muted">
                <Link2 aria-hidden="true" className="size-3 flex-none" />
                <span className="truncate">{q.page_url.replace(/^https?:\/\//, "")}</span>
              </span>
              <span className="text-small text-muted">{bearsOn(q.bears_on)}</span>
            </div>
          ))}
        </Section>
      )}
    </aside>
  );
}

// marked highlights the evidence email 1 is built on, bleeding into the gutter so its text stays aligned.
const marked = "-mx-3 rounded-control bg-accent-tint px-3";

function BuiltOn() {
  return <span className="block text-small font-medium text-accent">Email 1 is built on this</span>;
}

function Section({ title, meta, children }: { title: string; meta?: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2 flex items-baseline justify-between font-semibold">
        {title}
        {meta && <span className="text-small font-normal text-faint tabular-nums">{meta}</span>}
      </h3>
      {children}
    </section>
  );
}

function Choice({ term, children }: { term: string; children: ReactNode }) {
  return (
    <div>
      <dt className="inline font-medium text-ink">{term}</dt> <dd className="inline">{children}</dd>
    </div>
  );
}
