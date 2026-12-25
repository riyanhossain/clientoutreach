import { cn } from "cn";
import { ArrowLeft, ArrowRight, Gauge, ListFilter, Mail, MapPin, Users, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { Button } from "../../components/ui/button";
import { stageTone } from "../leads/format";
import { Timeline } from "../leads/LeadEvidence";
import { LeadNote } from "../leads/LeadNote";
import type { LeadDetail } from "../leads/types";
import { initials } from "./reply";

/** LeadPane is the chosen reply's lead: who it is, its contacts and stage, everything that happened and the note box. */
export function LeadPane({
  data,
  agent,
  onBack,
  className,
}: {
  data: LeadDetail;
  agent: string;
  onBack: () => void;
  className?: string;
}) {
  const l = data.lead;
  // one row per label: a lead can have several emails, and Rows keys its rows by label
  const contacts = new Map<string, ReactNode[]>();
  data.contacts.forEach((c, i) =>
    contacts.set(c.label, [
      ...(contacts.get(c.label) ?? []),
      <span key={i} className="block">
        {c.value}
        {c.note && <span className="block text-small font-normal text-muted">{c.note}</span>}
      </span>,
    ]),
  );
  const rows: [string, ReactNode, LucideIcon?][] = [...contacts].map(([label, value]) => [
    label,
    value,
    label === "Email" ? Mail : undefined,
  ]);
  rows.push(
    [
      "Stage",
      <Pill key="stage" tone={stageTone(l.stage)}>
        {l.stage_label}
      </Pill>,
      ListFilter,
    ],
    [
      "Score",
      l.score != null ? (
        <>
          {l.score} <span className="font-normal text-muted">of 100</span>
        </>
      ) : (
        <span className="font-normal text-muted">Not scored yet</span>
      ),
      Gauge,
    ],
    ["Found by", l.source, MapPin],
  );
  if (l.segment) rows.push(["Segment", l.segment, Users]);

  return (
    <aside aria-label="Lead details" className={cn("grid min-w-0 gap-4 rounded-card border bg-surface px-4 py-5", className)}>
      <Button variant="ghost" size="sm" className="justify-self-start px-0 xl:hidden" onClick={onBack}>
        <ArrowLeft aria-hidden="true" />
        Conversation
      </Button>
      <div className="grid justify-items-center gap-1.5 text-center">
        <span
          aria-hidden="true"
          className="grid size-13 place-items-center rounded-card bg-avatar text-section font-semibold text-avatar-ink"
        >
          {initials(l.name)}
        </span>
        <h3 className="mt-1.5 text-section font-semibold wrap-anywhere">{l.name}</h3>
        {l.place && <p className="text-small text-muted">{l.place}</p>}
        <p className="flex flex-wrap justify-center gap-x-4 gap-y-1">
          <Link to={`/agents/${agent}/leads/${l.id}`} className="inline-flex items-center gap-1 font-medium text-accent">
            Open lead
            <ArrowRight aria-hidden="true" className="size-3.5" />
          </Link>
          {/* only a web address is a link: the website came from map data or an import */}
          {/^https?:\/\//i.test(l.website) && (
            <a href={l.website} target="_blank" rel="noopener noreferrer" className="text-muted wrap-anywhere">
              {l.website.replace(/^https?:\/\//i, "").replace(/\/$/, "")}
            </a>
          )}
        </p>
      </div>
      <div className="rounded-control border px-3 pt-2.5 pb-1">
        <Rows items={rows} stacked />
      </div>
      <section aria-labelledby="lead-happened">
        <h4 id="lead-happened" className="mb-2 text-label font-medium text-faint">
          Everything that happened
        </h4>
        <Timeline entries={data.timeline} />
      </section>
      <LeadNote leadID={l.id} agent={agent} />
    </aside>
  );
}
