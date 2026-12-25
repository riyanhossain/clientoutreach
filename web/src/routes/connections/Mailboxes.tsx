import { Activity, Lock, Mail, Plug, Plus, Server } from "lucide-react";
import { type ReactNode, useState } from "react";
import { ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Field } from "../../components/Field";
import { MeterBar } from "../../components/Meter";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { count } from "../../lib/format";
import { Result } from "../channels/parts";
import { failure, text, usePost } from "./parts";
import { savedLabel } from "./secret";
import type { ConnectionsView, MailboxRow } from "./types";

/**
 * Mailboxes is the agent's pool: each mailbox a health card with its state,
 * today's sends against its cap, and its actions. onAdd opens the form below.
 */
export function Mailboxes({
  agent,
  rows,
  adding,
  onAdd,
}: {
  agent: string;
  rows: MailboxRow[];
  adding?: boolean;
  onAdd: () => void;
}) {
  const send = usePost(agent);
  const [last, setLast] = useState<number>();
  const act = (id: number, what: string) => {
    setLast(id);
    send.mutate({ path: `/connections/mailboxes/${id}/${what}` });
  };
  return (
    <section aria-label="Mailboxes" className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-section font-semibold">Mailboxes</h2>
        {rows.length > 0 && (
          <Button onClick={onAdd} aria-expanded={adding}>
            <Plus aria-hidden="true" strokeWidth={1.75} />
            Add a mailbox
          </Button>
        )}
      </div>
      {rows.length === 0 && <Empty>No mailbox yet. Add one below.</Empty>}
      {rows.map((m) => (
        <MailboxCard key={m.id} m={m} onAct={(what) => act(m.id, what)}>
          {last === m.id && (send.data || send.isError) && <Result result={send.isError ? failure : send.data} />}
        </MailboxCard>
      ))}
      <p className="max-w-[90ch] text-small text-muted">
        A mailbox pauses itself and tells you when, in the last 7 days or since you last resumed it, at least 3 of its sends
        bounced and they are over 5% of its sends; when at least 3 people asked it to stop and they are over 3% of those it
        wrote to; when a receiving server refused its mail as spam; or when its password is refused. If a refusal or a
        blocklist names your mail server, every mailbox on the server pauses.{" "}
        <b className="font-medium text-ink">A paused mailbox sends nothing, replies included, until you resume it.</b>{" "}
        Replies waiting for it stay in the Inbox. A pause for stop requests also sends this agent's campaigns back to review
        all.
      </p>
    </section>
  );
}

/** MailboxCard is one mailbox's health: its pills and actions, its rows, and today's sends. */
function MailboxCard({ m, onAct, children }: { m: MailboxRow; onAct: (what: string) => void; children: ReactNode }) {
  return (
    <section aria-label={m.address} className="grid min-w-0 gap-3.5 rounded-card border bg-surface p-5">
      <div className="flex flex-wrap items-center gap-2.5">
        <Mail aria-hidden="true" className="size-4 flex-none text-accent" strokeWidth={1.75} />
        <h3 className="text-section font-semibold wrap-anywhere">{m.address}</h3>
        <Pill tone={m.tone}>{m.state}</Pill>
        {m.password.set && (
          <Pill>
            <Plug aria-hidden="true" className="size-3.5" strokeWidth={1.75} />
            Connected
          </Pill>
        )}
        <span className="ml-auto flex gap-1">
          <Button size="sm" variant="ghost" onClick={() => onAct("test")}>
            Test sign-in
          </Button>
          {m.paused ? (
            <Button size="sm" onClick={() => onAct("resume")}>
              Resume
            </Button>
          ) : (
            <Button size="sm" variant="ghost" aria-label={`Remove ${m.address}`} onClick={() => onAct("remove")}>
              Remove
            </Button>
          )}
        </span>
      </div>
      <div className="grid gap-6 md:grid-cols-2">
        <Rows
          items={[
            ["How it sends", m.way, Server],
            ["Health", m.note, Activity],
            ["Password", savedLabel("Password", m.password, new Date()), Lock],
          ]}
        />
        <div className="grid content-start gap-1.5">
          <div className="flex justify-between gap-2 tabular-nums">
            <span className="text-muted">Sent today</span>
            <span>
              <b className="font-medium">{count(m.sent)}</b> <span className="text-muted">of {count(m.cap)}</span>
            </span>
          </div>
          <MeterBar label={`Sent today from ${m.address}`} value={m.sent} max={m.cap} />
          <span className="text-small text-muted">{m.sent_note}</span>
        </div>
      </div>
      {m.warning && <p className="text-small text-warning">{m.warning}</p>}
      {children}
    </section>
  );
}

const ways = [
  {
    way: "gmail",
    name: "Gmail or Google Workspace",
    about: "For trying the product, and low volume. About 20 to 30 new contacts a day per mailbox. Google may suspend a mailbox used for heavier cold outreach.",
    needs: "Needs an app password",
    cap: 20,
  },
  {
    way: "other",
    name: "Any other mailbox",
    about: "For business email you already have elsewhere. Whatever that provider tolerates. The same per-mailbox caps apply.",
    needs: "Needs its IMAP and SMTP details",
    cap: 20,
  },
  {
    way: "own_server",
    name: "Your own mail server",
    about: "For volume. About 30 a day per mailbox, across as many mailboxes as your server and domains allow.",
    needs: "Needs a rented server and a domain, set up from the mail server guide",
    cap: 30,
  },
];

/** AddMailbox tests a mailbox before it joins the pool; the password is never shown again. */
export function AddMailbox({ agent, v }: { agent: string; v: ConnectionsView }) {
  const [way, setWay] = useState("gmail");
  const [address, setAddress] = useState("");
  const send = usePost(agent);
  const kept = v.mailboxes.some((m) => m.address === address.trim() && m.password.set);
  const host = v.server.host;
  // A refusal the server gives a field for shows under that field, not as a failed post.
  const addressError = send.error instanceof ApiError ? send.error.fields.address : undefined;
  return (
    <Panel title="Add a mailbox" icon={Plus}>
      <div className="mb-4 grid gap-1 text-small text-muted">
        <p>
          Pick the way that fits; you can mix them in one agent. The connection is tested before it is saved, and the
          password is never shown again. To replace a mailbox's password, add it again with the same details and the new
          password.
        </p>
        <p>
          {v.company_domain ? (
            <>
              Your company's domain is <b className="font-medium text-ink">{v.company_domain}</b>, set at install. Outreach
              never sends from it or its subdomains.
            </>
          ) : (
            "No company domain is set at install, so nothing stops a mailbox at your company's own domain."
          )}
        </p>
      </div>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const f = new FormData(form);
          const testOnly = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
          const cap = text(f, "cap").trim();
          const body = { way, address, password: text(f, "password"), cap: cap ? Number(cap) : 0, test_only: testOnly,
            login: text(f, "login"), imap_addr: text(f, "imap_addr"), smtp_addr: text(f, "smtp_addr") };
          send.mutate({ path: "/connections/mailboxes", body }, {
            onSuccess: (r) => {
              if (r.ok && !testOnly) {
                form.reset();
                setAddress("");
              }
            },
          });
        }}
      >
        <fieldset className="grid gap-3 md:grid-cols-3">
          <legend className="mb-2 font-medium">How it sends</legend>
          {ways.map((w) => (
            <label
              key={w.way}
              className="flex cursor-pointer flex-col gap-1.5 rounded-card border border-control p-3 has-checked:border-accent has-focus-visible:outline-2 has-focus-visible:outline-accent"
            >
              <input type="radio" name="way" value={w.way} checked={way === w.way} onChange={() => setWay(w.way)} className="sr-only" />
              <b className="font-medium">{w.name}</b>
              <span className="text-small text-muted">{w.about}</span>
              <span className="text-small">{w.needs}</span>
              <span className="mt-auto border-t pt-1.5 text-small tabular-nums">
                Cap it applies: <b className="font-medium">{w.cap} a day</b>
              </span>
            </label>
          ))}
        </fieldset>
        <div className="grid items-start gap-4 md:grid-cols-3">
          <Field id="address" label="Address" type="email" autoComplete="off" spellCheck={false} placeholder="you@example.com"
            value={address} onChange={(e) => setAddress(e.target.value)} error={addressError} />
          <div className="grid gap-2">
            <Label htmlFor="password">
              Password <span className="text-small font-normal text-muted">for Gmail, an app password</span>
            </Label>
            <Input id="password" name="password" type="password" autoComplete="new-password" spellCheck={false}
              placeholder={kept ? "Kept. Leave empty to keep it" : "Paste the password"} />
          </div>
          <Field id="cap" label="Daily cap" type="number" min={1} max={50} autoComplete="off" placeholder="The way's cap" />
        </div>
        {way !== "gmail" && (
          <div className="grid gap-4 md:grid-cols-3">
            <Field id="login" label="Login" autoComplete="off" spellCheck={false} placeholder="Often the address itself" />
            <Field id="imap_addr" label="IMAP server" className="font-mono" spellCheck={false}
              placeholder={host ? `${host}:993` : "imap.example.com:993"} />
            <Field id="smtp_addr" label="SMTP server" className="font-mono" spellCheck={false}
              placeholder={host ? `${host}:587` : "smtp.example.com:587"} />
          </div>
        )}
        <Result result={send.isError ? (addressError ? undefined : failure) : send.data} />
        <div className="flex flex-wrap items-center justify-between gap-3">
          <span className="text-small text-muted">
            {host
              ? `A mailbox on your own server connects to ${host} unless you name other servers, and sends only after its domain passes the checks below.`
              : "A mailbox on your own server needs the mail server below first."}
          </span>
          <span className="flex gap-2">
            <Button type="submit" value="test" disabled={send.isPending}>
              Test connection
            </Button>
            <Button type="submit" value="add" variant="primary" disabled={send.isPending}>
              Add mailbox
            </Button>
          </span>
        </div>
      </form>
    </Panel>
  );
}
