import { cn } from "cn";
import { ArrowLeft, ChevronRight, PenLine, UserRound } from "lucide-react";
import { useState } from "react";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { DraftedAnswer } from "../leads/DraftedAnswer";
import { classTone, replyStart, shortDate } from "../leads/format";
import { WriteMyOwn } from "../leads/LeadActions";
import type { LeadDetail } from "../leads/types";
import type { Reply } from "./reply";

type Message = LeadDetail["conversation"][number];

/**
 * Thread is the chosen reply's conversation, every message but the newest two folded to one line, then the
 * drafted answer, or Write my own when there is an email to answer. Every action is the lead page's.
 */
export function Thread({
  reply,
  data,
  agent,
  onBack,
  onLead,
  className,
}: {
  reply: Reply;
  data: LeadDetail | undefined;
  agent: string;
  onBack: () => void;
  onLead: () => void;
  className?: string;
}) {
  const [writing, setWriting] = useState(false);
  const msg = data?.conversation.find((m) => m.id === reply.id);
  const start = data && replyStart(data);
  const writeButton = start && (
    <Button variant="ghost" onClick={() => setWriting(true)}>
      <PenLine aria-hidden="true" />
      Write my own
    </Button>
  );
  const folded = data ? data.conversation.length - 2 : 0;

  return (
    <section aria-label="Conversation" className={cn("min-w-0 rounded-card border bg-surface", className)}>
      <header className="flex flex-wrap items-start gap-3 border-b border-rule px-5 py-4">
        <Button variant="ghost" size="sm" className="basis-full justify-start px-0 frame:hidden" onClick={onBack}>
          <ArrowLeft aria-hidden="true" />
          Replies
        </Button>
        <div className="min-w-0 flex-1 basis-60">
          <h2 className="text-section font-semibold wrap-anywhere">{msg?.subject || reply.lead}</h2>
          <p className="text-small text-muted wrap-anywhere">
            {reply.lead}
            {msg?.to && ` · to ${msg.to}`}
          </p>
        </div>
        <Pill tone={classTone(reply.class)}>{reply.class_label}</Pill>
        <Button size="sm" className="xl:hidden" onClick={onLead}>
          <UserRound aria-hidden="true" />
          Lead details
        </Button>
      </header>
      {data && (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 px-5 pt-4 pb-5">
          {data.conversation.map((m, i) =>
            i < folded ? <Folded key={m.id} m={m} lead={data.lead.name} /> : <Mail key={m.id} m={m} lead={data.lead.name} />,
          )}
          {writing && start ? (
            <WriteMyOwn data={data} agent={agent} start={start} onClose={() => setWriting(false)} />
          ) : data.answer ? (
            <DraftedAnswer answer={data.answer} agent={agent} writeButton={writeButton} />
          ) : (
            writeButton && <div className="flex justify-end">{writeButton}</div>
          )}
        </div>
      )}
    </section>
  );
}

const who = (m: Message, lead: string) =>
  m.direction === "out" ? (m.step_no ? `You, email ${m.step_no}` : "You") : m.from || lead;

function Folded({ m, lead }: { m: Message; lead: string }) {
  return (
    <details className="group rounded-control bg-raised text-muted">
      <summary className="flex cursor-pointer list-none items-center gap-2.5 px-3.5 py-2.5 [&::-webkit-details-marker]:hidden">
        <ChevronRight aria-hidden="true" className="size-4 flex-none group-open:rotate-90" />
        <b className="flex-none font-medium text-ink">{who(m, lead)}</b>
        <span className="min-w-0 flex-1 truncate">{m.subject}</span>
        <span className="flex-none text-small tabular-nums">{shortDate(m.at)}</span>
      </summary>
      <p className="px-3.5 pb-3 whitespace-pre-line text-ink">{m.body}</p>
    </details>
  );
}

function Mail({ m, lead }: { m: Message; lead: string }) {
  return (
    <article className="rounded-control border">
      <header className="flex flex-wrap justify-between gap-x-3 gap-y-1 px-4 pt-3 text-small text-muted">
        <span className="wrap-anywhere">
          <b className="text-body font-semibold text-ink">{who(m, lead)}</b> to {m.to}
        </span>
        <span className="tabular-nums">
          {shortDate(m.at)}, {new Date(m.at).toTimeString().slice(0, 5)}
        </span>
      </header>
      <div className="px-4 pt-2.5 pb-4">
        {m.subject && <p className="mb-1.5 border-b border-rule pb-2 font-medium">{m.subject}</p>}
        <p className="whitespace-pre-line">{m.body}</p>
      </div>
    </article>
  );
}
