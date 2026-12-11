import { Field } from "../../components/Field";
import { Meter } from "../../components/Meter";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Result } from "../channels/parts";
import { failure, Section, text, usePost } from "./parts";
import type { ConnectionsView, DomainPanel } from "./types";

/** MailServer is the owner's own mail server and the checks of each domain its mailboxes send from. */
export function MailServer({ agent, v }: { agent: string; v: ConnectionsView }) {
  const send = usePost(agent);
  return (
    <>
      <Section
        title="Your mail server"
        desc={
          <>
            <p>Only for mailboxes on your own server. You set it up from the mail server guide. Nothing in this product ever logs in to it.</p>
            <p>
              All its mailboxes share one address, so together they send at most {v.server.ceiling} emails to leads a day,
              replies included, across all your agents. Past that, an email waits for the next day.
            </p>
          </>
        }
      >
        <Panel>
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              send.mutate({ path: "/connections/server", body: { host: text(f, "host"), ipv4: text(f, "ipv4") } });
            }}
          >
            <div className="grid gap-4 md:grid-cols-2">
              <Field id="host" label="Server name" className="font-mono" defaultValue={v.server.host} placeholder="mail.example.com"
                autoComplete="off" spellCheck={false} />
              <Field id="ipv4" label="Address (IPv4)" className="font-mono tabular-nums" defaultValue={v.server.ipv4}
                placeholder="203.0.113.10" inputMode="decimal" autoComplete="off" spellCheck={false} />
            </div>
            <Result result={send.isError ? failure : send.data} />
            <div className="flex justify-end">
              <Button type="submit" disabled={send.isPending}>
                Save
              </Button>
            </div>
          </form>
          {v.domains.length > 0 && (
            <div className="mt-4 border-t pt-4">
              <Meter label="Emails to leads today" value={v.server.sent_today} max={v.server.ceiling} />
            </div>
          )}
        </Panel>
      </Section>
      {v.domains.length > 0 && (
        <Section
          title="Domain checks"
          desc={
            <>
              <p>
                A mailbox on your own server sends nothing until its domain passes. The agent looks up each record the guide
                asks you to add, then you send yourself a test and say whether it arrived.
              </p>
              <p>Fixed a record? Press Check again.</p>
            </>
          }
        >
          <div className="grid gap-4">
            {v.domains.map((d) => (
              <Domain key={d.domain} agent={agent} d={d} />
            ))}
          </div>
        </Section>
      )}
    </>
  );
}

/** Domain is one domain's preflight: check its records, send a test, say it arrived. */
function Domain({ agent, d }: { agent: string; d: DomainPanel }) {
  const send = usePost(agent);
  const path = `/connections/domains/${encodeURIComponent(d.domain)}`;
  const submit = (what: string, body?: unknown) => send.mutate({ path: `${path}/${what}`, body });
  return (
    <Panel
      title={
        <span className="flex flex-wrap items-center gap-2">
          {d.domain} <Pill tone={d.tone}>{d.state}</Pill>
        </span>
      }
      meta={d.checked_at}
    >
      <div className="grid gap-4">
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
              <li key={c.record} className="flex items-start justify-between gap-3 border-t py-2.5">
                <span className="min-w-0">
                  {c.what} <span className="text-small text-muted">{c.record}</span>
                  {c.problem && <span className="block text-small text-negative">{c.problem}</span>}
                </span>
                <Pill tone={c.ok ? "positive" : "negative"}>{c.ok ? "Found" : "Not found"}</Pill>
              </li>
            ))}
            {(d.arrived || d.waiting) && (
              <li className="flex flex-wrap items-center justify-between gap-3 border-t py-2.5">
                <span>
                  Test message <span className="text-small text-muted">{d.test_note}</span>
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
      </div>
    </Panel>
  );
}
