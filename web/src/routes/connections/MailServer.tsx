import { Server, ShieldCheck, TrendingUp } from "lucide-react";
import { Field } from "../../components/Field";
import { Meter } from "../../components/Meter";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Result } from "../channels/parts";
import { failure, text, usePost } from "./parts";
import type { ConnectionsView, DomainPanel } from "./types";

/** MailServer is the owner's own mail server, and today's emails to leads against its ceiling. */
export function MailServer({ agent, v }: { agent: string; v: ConnectionsView }) {
  const send = usePost(agent);
  return (
    <Panel title="Mail server" icon={Server}>
      <p className="mb-4 text-small text-muted">
        Only for mailboxes on your own server. You set it up from the mail server guide. Nothing in this product ever logs
        in to it.
      </p>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          send.mutate({ path: "/connections/server", body: { host: text(f, "host"), ipv4: text(f, "ipv4") } });
        }}
      >
        <Field id="host" label="Server name" className="font-mono" defaultValue={v.server.host} placeholder="mail.example.com"
          autoComplete="off" spellCheck={false} />
        <Field id="ipv4" label="Address (IPv4)" className="font-mono tabular-nums" defaultValue={v.server.ipv4}
          placeholder="203.0.113.10" inputMode="decimal" autoComplete="off" spellCheck={false} />
        <Result result={send.isError ? failure : send.data} />
        <div className="flex justify-end">
          <Button type="submit" disabled={send.isPending}>
            Save
          </Button>
        </div>
      </form>
      {v.domains.length > 0 && (
        <div className="mt-4 grid gap-1.5 border-t pt-4">
          <Meter label="Sent to leads today" value={v.server.sent_today} max={v.server.ceiling} />
          <span className="text-small text-muted">
            {v.server.ceiling} a day is the ceiling for each mail server, replies included, across all your agents. Past
            that, an email waits for the next day.
          </span>
        </div>
      )}
    </Panel>
  );
}

/** Ramp is how a new mailbox's cap rises, and where each mailbox is on it. */
export function Ramp({ v }: { v: ConnectionsView }) {
  return (
    <Panel title="The ramp" icon={TrendingUp}>
      <p>{v.ramp_note}</p>
      {v.mailboxes.length > 0 && (
        <div className="mt-3">
          <Rows items={v.mailboxes.map((m) => [m.address, m.sent_note] as [string, string])} />
        </div>
      )}
    </Panel>
  );
}

/** Domains is each own-server domain's authentication: its records and a test you send yourself. */
export function Domains({ agent, domains }: { agent: string; domains: DomainPanel[] }) {
  return (
    <Panel title="Domain authentication" icon={ShieldCheck}>
      <div className="grid gap-6">
        {domains.map((d) => (
          <Domain key={d.domain} agent={agent} d={d} />
        ))}
      </div>
      <p className="mt-3 text-small text-muted">
        A mailbox on your own server sends nothing until its domain passes. The agent looks up each record the guide asks
        you to add, then you send yourself a test and say whether it arrived. Fixed a record? Press Check again.
      </p>
    </Panel>
  );
}

/** Domain is one domain's preflight: check its records, send a test, say it arrived. */
function Domain({ agent, d }: { agent: string; d: DomainPanel }) {
  const send = usePost(agent);
  const path = `/connections/domains/${encodeURIComponent(d.domain)}`;
  const submit = (what: string, body?: unknown) => send.mutate({ path: `${path}/${what}`, body });
  return (
    <section aria-label={d.domain} className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2.5">
        <b className="font-medium wrap-anywhere">{d.domain}</b>
        <Pill tone={d.tone}>{d.state}</Pill>
        <span className="ml-auto text-small text-faint">{d.checked_at}</span>
      </div>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          submit("check", { dkim_selector: text(new FormData(e.currentTarget), "dkim_selector") });
        }}
      >
        <div className="min-w-[200px] flex-1">
          <Field id={`selector-${d.domain}`} name="dkim_selector" label="RSA selector, the DKIM name from the mail server guide"
            className="font-mono" defaultValue={d.selector} autoComplete="off" spellCheck={false} />
        </div>
        <Button type="submit" disabled={send.isPending}>
          {d.checked ? "Check again" : "Check"}
        </Button>
      </form>
      {d.checks.length > 0 && (
        <ul className="grid">
          {d.checks.map((c) => (
            <li key={c.record} className="flex items-start justify-between gap-3 border-t border-rule py-2.5">
              <span className="min-w-0">
                <b className="font-medium">{c.what}</b> <span className="text-muted">{c.record}</span>
                {c.problem && <span className="block text-small text-negative">{c.problem}</span>}
              </span>
              <Pill tone={c.ok ? "positive" : "negative"}>{c.ok ? "Found" : "Not found"}</Pill>
            </li>
          ))}
          {(d.arrived || d.waiting) && (
            <li className="flex flex-wrap items-center justify-between gap-3 border-t border-rule py-2.5">
              <span>
                <b className="font-medium">Test message</b> <span className="text-muted">{d.test_note}</span>
              </span>
              {d.arrived ? (
                <Pill tone="positive">Arrived</Pill>
              ) : (
                <Button size="sm" onClick={() => submit("arrived")}>
                  It arrived
                </Button>
              )}
            </li>
          )}
        </ul>
      )}
      {d.checked && !d.arrived && (
        <form
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            submit("test", { to: text(new FormData(e.currentTarget), "to") });
          }}
        >
          <div className="flex gap-2">
            <Input name="to" type="email" aria-label="Your address for the test" placeholder="An address of your own"
              autoComplete="off" spellCheck={false} className="flex-1" />
            <Button type="submit" disabled={send.isPending}>
              Send a test
            </Button>
          </div>
          <p className="text-small text-muted">
            One test an hour for each domain, outside the daily caps. It goes only to an address you can read, never to a
            lead or anyone who asked to stop.
          </p>
        </form>
      )}
      <Result result={send.isError ? failure : send.data} />
    </section>
  );
}
