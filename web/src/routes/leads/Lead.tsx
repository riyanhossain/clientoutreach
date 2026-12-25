import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarRange, Contact, Gauge, ListFilter, PenLine } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useLocation, useParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { SequenceStrip } from "../../components/SequenceStrip";
import { Tabs } from "../../components/Tabs";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { agentOf } from "../../nav";
import { DraftedAnswer } from "./DraftedAnswer";
import { classTone, replyStart, shortDate, stageTone, stripSteps } from "./format";
import type { LeadDetail } from "./types";
import { StopContact, WriteMyOwn } from "./LeadActions";
import { Evidence, MarkIcon, Timeline } from "./LeadEvidence";
import { LeadNote } from "./LeadNote";
import { Verification, type VerdictFields } from "./LeadVerdict";
import { selectClass } from "./Leads";

const tabs = ["Conversation", "Everything that happened", "Evidence"] as const;

/** Lead is one lead, in the panels of design/web-r11/leads.html: the conversation first, the sequence, why it qualified and the contact beside it. */
export function Lead() {
  // from the raw path, and a lead ID only when it is a number: useParams decodes %2F, which would let a link
  // put ../ into the API path
  const agent = agentOf(useLocation().pathname) ?? "";
  const param = useParams().lead ?? "";
  const lead = /^\d+$/.test(param) ? param : "";
  const [tab, setTab] = useState<(typeof tabs)[number]>("Conversation");
  const { data, error } = useQuery({
    queryKey: ["lead", agent, lead],
    queryFn: () => api<LeadDetail & VerdictFields>(`/api/agents/${agent}/leads/${lead}`),
    enabled: agent !== "" && lead !== "",
  });
  if (error instanceof ApiError && error.status === 404) return <Empty>There is no such lead.</Empty>;
  if (!data) return null;

  const l = data.lead;
  const lastReply = data.conversation.findLast((m) => m.direction === "in" && m.class);
  const counts = {
    Conversation: data.conversation.length,
    "Everything that happened": data.timeline.length,
    Evidence: data.quotes.length + data.signals.length,
  };

  return (
    <>
      <PageHeader
        title={l.name}
        pills={
          <>
            <Pill tone={stageTone(l.stage)} dot>
              {l.stage_label}
            </Pill>
            {lastReply && <Pill tone={classTone(lastReply.class)}>{lastReply.class_label}</Pill>}
          </>
        }
        sub={l.place}
        actions={
          <>
            {l.stage !== "do_not_contact" && <StopContact data={data} agent={agent} />}
            {data.answer && (
              <Button asChild>
                <a href="#answer">See the drafted answer</a>
              </Button>
            )}
          </>
        }
      />

      <Tabs
        label="Lead"
        items={tabs.map((t) => ({ id: t, label: t, count: counts[t] }))}
        current={tab}
        onSelect={(id) => setTab(id as (typeof tabs)[number])}
      />

      <div className="grid grid-cols-[minmax(0,1fr)] gap-5 frame:grid-cols-[minmax(0,1fr)_340px]">
        <div className="grid min-w-0 content-start gap-3">
          {tab === "Conversation" && <Conversation data={data} agent={agent} />}
          {tab === "Everything that happened" && <Timeline entries={data.timeline} />}
          {tab === "Evidence" && <Evidence data={data} />}
        </div>
        <Rail data={data} agent={agent} />
      </div>
    </>
  );
}

function Conversation({ data, agent }: { data: LeadDetail; agent: string }) {
  const [writing, setWriting] = useState(false);
  const start = replyStart(data);
  const a = data.answer;
  if (data.conversation.length === 0 && !a) return <Empty>Nothing sent or received yet.</Empty>;
  const writeButton = start && (
    <Button variant="ghost" onClick={() => setWriting(true)}>
      <PenLine aria-hidden="true" />
      Write my own
    </Button>
  );

  return (
    <section aria-label="Conversation" className="grid gap-3">
      {data.conversation.map((m) => {
        const ours = m.direction === "out";
        return (
          <article key={m.id} className={`rounded-card border p-4 ${ours ? "bg-surface" : "bg-raised"}`}>
            <header className="mb-2 flex flex-wrap justify-between gap-x-3 text-small">
              <b className="font-medium">
                {ours ? (m.step_no ? `You, email ${m.step_no}` : "You") : m.from || data.lead.name}
              </b>
              <span className="text-muted tabular-nums">
                {shortDate(m.at)}, {new Date(m.at).toTimeString().slice(0, 5)} ·{" "}
                {ours ? `to ${m.to}` : `from ${m.from}`}
              </span>
            </header>
            {m.subject && <p className="mb-1 font-medium">{m.subject}</p>}
            <p className="whitespace-pre-line">{m.body}</p>
          </article>
        );
      })}
      {writing && start ? (
        <WriteMyOwn data={data} agent={agent} start={start} onClose={() => setWriting(false)} />
      ) : a ? (
        <DraftedAnswer answer={a} agent={agent} writeButton={writeButton} />
      ) : (
        writeButton && <div className="flex justify-end">{writeButton}</div>
      )}
    </section>
  );
}

function Rail({ data, agent }: { data: LeadDetail & VerdictFields; agent: string }) {
  const l = data.lead;
  const need = data.quotes.find((q) => q.bears_on === "need") ?? data.quotes[0];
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
  const contactRows: [string, ReactNode][] = [...contacts, ["Found by", l.source]];
  if (l.segment) contactRows.push(["Segment", l.segment]);
  return (
    <aside className="grid content-start gap-4">
      <Verification leadID={l.id} verdict={data.verification} agent={agent} />
      {data.strip && (
        <Panel title="Sequence" icon={CalendarRange}>
          <SequenceStrip days={data.strip.days} today={data.strip.today ?? undefined} steps={stripSteps(data.strip)} />
          <div className="mt-2 flex flex-wrap gap-3 text-small text-muted">
            {(["sent", "planned", "reply", "cancelled"] as const).map((k) => (
              <span key={k} className="inline-flex items-center gap-1.5">
                <MarkIcon kind={k} />
                {k[0].toUpperCase() + k.slice(1)}
              </span>
            ))}
          </div>
        </Panel>
      )}
      <Panel title="Why it qualified" icon={Gauge}>
        {l.score != null ? (
          <>
            <p>
              <b className="text-kpi font-normal tabular-nums">{l.score}</b>{" "}
              <span className="text-muted">out of 100</span>
            </p>
            {l.score_reason && <p className="mt-1.5 text-muted">{l.score_reason}</p>}
          </>
        ) : (
          <p className="text-muted">Not scored yet.</p>
        )}
        {need && (
          <blockquote className="mt-3 border-l-2 border-chart-1 pl-3">
            <q>{need.quote}</q>
            <span className="mt-1 block text-small text-muted">{need.page_label}</span>
          </blockquote>
        )}
      </Panel>
      <Panel title="Contact" icon={Contact}>
        <Rows items={contactRows} stacked />
        {!data.contact.contactable && <p className="mt-2 text-muted">{data.contact.sentence}</p>}
      </Panel>
      <StageForm data={data} agent={agent} />
      <LeadNote leadID={l.id} agent={agent} />
    </aside>
  );
}

function StageForm({ data, agent }: { data: LeadDetail; agent: string }) {
  const queryClient = useQueryClient();
  const move = useMutation({
    mutationFn: (body: { to: string; note: string }) =>
      api(`/api/agents/${agent}/leads/${data.lead.id}/stage`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["lead", agent] }),
  });
  const err = move.error instanceof ApiError ? move.error.fields.to : undefined;
  return (
    <Panel title="Stage" icon={ListFilter}>
      <form
        className="grid gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          move.mutate({ to: String(f.get("to")), note: String(f.get("note")) });
        }}
      >
        <select
          name="to"
          aria-label="Move to stage"
          defaultValue={data.lead.stage}
          key={data.lead.stage}
          className={selectClass}
        >
          {data.stages.map((s) => (
            <option key={s.value} value={s.value}>
              {s.label}
            </option>
          ))}
        </select>
        <Input name="note" placeholder="Why (optional)" aria-label="Why" />
        {err && (
          <p role="alert" className="text-small text-negative">
            {err}
          </p>
        )}
        <Button type="submit" disabled={move.isPending}>
          Move
        </Button>
      </form>
      <p className="mt-2 text-small text-muted">
        Moving a lead to Replied or later, or to Lost or Disqualified, cancels its planned follow-ups. It does not add
        the lead to the do-not-contact list.
      </p>
    </Panel>
  );
}
