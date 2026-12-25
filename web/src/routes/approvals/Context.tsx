import { ChevronDown } from "lucide-react";
import { useState } from "react";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../../components/ui/dropdown-menu";
import { Input } from "../../components/ui/input";
import type { Item } from "./items";

/** Context is what an item answers or why it was not held: a spot check's note, their reply, or the signal. */
export function Context({ v }: { v: Item }) {
  return (
    <>
    {v.kind === "spot" && (
      <p className="rounded-card border bg-raised px-4 py-3">
        <b className="font-medium">Spot check: this sequence was not held for you.</b>{" "}
        {v.first_sent ? `Its first email went out at ${v.first_sent}, because` : "It was approved without waiting because"}{" "}
        {v.campaign} {v.trusted_since ? "is" : "was"} trusted. One trusted sequence in ten is shown to you like this.
      </p>
    )}
    {v.inbound && (
      <section aria-label="Their reply" className="grid gap-2 rounded-card border bg-raised px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <b className="font-medium">Their reply</b>
          <Pill tone={v.inbound.class_tone}>{v.inbound.class_label}</Pill>
          <span className="text-small text-muted tabular-nums">
            {v.inbound.when}, from {v.inbound.from}
          </span>
        </div>
        {v.inbound.summary && <p className="text-muted">{v.inbound.summary}</p>}
        <p className="whitespace-pre-line">{v.inbound.body}</p>
      </section>
    )}
    {v.social?.signal && <Signal s={v.social.signal} />}
    </>
  );
}

/** RejectRow asks why before rejecting: a quick pick, or the owner's own words. */
export function RejectRow({ picks, onReject }: { picks: string[]; onReject: (pick: string, note: string) => void }) {
  const [note, setNote] = useState("");
  return (
    <div className="mb-5 flex flex-wrap items-center gap-2 rounded-card border p-3">
      <span className="text-small text-muted">Why reject?</span>
      {picks.map((p) => (
        <Button key={p} size="sm" onClick={() => onReject(p, note)}>
          {p}
        </Button>
      ))}
      <Input
        aria-label="Or say why"
        placeholder="Or say why"
        value={note}
        onChange={(e) => setNote(e.target.value)}
        className="h-7 w-48"
      />
      <Button size="sm" variant="ghost" className="text-negative" onClick={() => onReject("", note)}>
        Reject
      </Button>
    </div>
  );
}

/** SnoozeMenu offers the three snoozes the server accepts. */
export function SnoozeMenu({ onSnooze }: { onSnooze: (length: string) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button>
          Snooze
          <ChevronDown aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {[
          ["1d", "1 day"],
          ["3d", "3 days"],
          ["1w", "1 week"],
        ].map(([length, label]) => (
          <DropdownMenuItem key={length} onSelect={() => onSnooze(length)}>
            {label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Signal({ s }: { s: NonNullable<NonNullable<Item["social"]>["signal"]> }) {
  return (
    <section aria-label="Signal" className="grid gap-2 rounded-card border bg-raised px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex flex-wrap items-center gap-2">
          <span className="text-small text-muted">Signal that allows this action</span>
          <Pill tone={s.tone}>{s.label}</Pill>
        </span>
        {s.when && <span className="text-small text-muted tabular-nums">{s.when}</span>}
      </div>
      {s.context && <p className="text-small text-muted">{s.context}</p>}
      {s.quote ? <p>“{s.quote}”</p> : s.summary && <p className="text-muted">{s.summary}</p>}
      <div className="flex flex-wrap items-center justify-between gap-2 text-small text-muted">
        <span>{s.allows}</span>
        {s.url && (
          <a href={s.url} target="_blank" rel="noopener noreferrer" className="underline">
            {s.short_url}
          </a>
        )}
      </div>
    </section>
  );
}
