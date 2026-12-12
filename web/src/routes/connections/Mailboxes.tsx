import { useState } from "react";
import { ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { count } from "../../lib/format";
import { Result } from "../channels/parts";
import { failure, Section, text, usePost } from "./parts";
import type { ConnectionsView, MailboxRow } from "./types";

// Each mailbox is a row of four columns from the md width; on a phone its parts stack.
const cols = "md:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)_auto_auto] md:items-start md:gap-4";

/** Mailboxes is the agent's pool: each mailbox's state, today's sends, and its actions. */
export function Mailboxes({ agent, rows }: { agent: string; rows: MailboxRow[] }) {
  const send = usePost(agent);
  const [last, setLast] = useState<number>();
  const act = (id: number, what: string) => {
    setLast(id);
    send.mutate({ path: `/connections/mailboxes/${id}/${what}` });
  };
  return (
    <Section
      title="Mailboxes"
      desc={
        <>
          <p>
            Where this agent sends from and reads replies. New sequences go to the mailbox with the most room today, and a
            lead's whole conversation stays on the mailbox that started it.
          </p>
          <p>
            A mailbox pauses itself and tells you when, in the last 7 days or since you last resumed it, at least 3 of its
            sends bounced and they are over 5% of its sends; when at least 3 people asked it to stop and they are over 3% of
            those it wrote to; or when a receiving server refused its mail as spam. It also pauses when its password is
            refused.
          </p>
          <p>
            If a refusal or a blocklist names your mail server, every mailbox on the server pauses.{" "}
            <b className="font-medium text-ink">A paused mailbox sends nothing, replies included, until you resume it.</b>{" "}
            Replies waiting for it stay in the Inbox. A pause for stop requests also sends this agent's campaigns back to
            review all.
          </p>
        </>
      }
    >
      <Panel>
        {rows.length === 0 ? (
          <Empty>No mailbox yet. Add one below.</Empty>
        ) : (
          <ul className="grid">
            <li aria-hidden="true" className={`${cols} hidden pb-2 text-small font-medium text-muted md:grid`}>
              <span>Mailbox</span>
              <span>State</span>
              <span className="text-right">Sent today</span>
              <span />
            </li>
            {rows.map((m) => (
              <li key={m.id} className={`${cols} grid gap-2 border-t py-3 max-md:nth-2:border-t-0 max-md:nth-2:pt-0`}>
                <span className="min-w-0">
                  <span className="block font-medium wrap-anywhere">{m.address}</span>
                  <span className="block text-small text-muted">{m.way}</span>
                </span>
                <span className="min-w-0">
                  <Pill tone={m.tone}>{m.state}</Pill>
                  <span className="mt-1 block text-small text-muted">{m.note}</span>
                  {m.warning && <span className="mt-1 block text-small text-warning">{m.warning}</span>}
                </span>
                <span className="tabular-nums md:text-right">
                  {count(m.sent)} <span className="text-muted">
                    of {count(m.cap)}
                    <span className="md:hidden"> sent today</span>
                  </span>
                  <span className="block text-small text-muted">{m.sent_note}</span>
                </span>
                <span className="flex gap-1 md:justify-end">
                  <Button size="sm" variant="ghost" onClick={() => act(m.id, "test")}>
                    Test sign-in
                  </Button>
                  {m.paused ? (
                    <Button size="sm" onClick={() => act(m.id, "resume")}>
                      Resume
                    </Button>
                  ) : (
                    <Button size="sm" variant="ghost" aria-label={`Remove ${m.address}`} onClick={() => act(m.id, "remove")}>
                      Remove
                    </Button>
                  )}
                </span>
                {last === m.id && (send.data || send.isError) && (
                  <div className="md:col-span-4">
                    <Result result={send.isError ? failure : send.data} />
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </Section>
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
    <Section
      title="Add a mailbox"
      desc={
        <>
          <p>Pick the way that fits; you can mix them in one agent. The connection is tested before it is saved, and the password is never shown again.</p>
          <p>{v.ramp_note}</p>
          <p>To replace a mailbox's password, add it again with the same details and the new password.</p>
          <p>
            {v.company_domain ? (
              <>
                Your company's domain is <b className="font-medium text-ink">{v.company_domain}</b>, set at install.
                Outreach never sends from it or its subdomains.
              </>
            ) : (
              "No company domain is set at install, so nothing stops a mailbox at your company's own domain."
            )}
          </p>
        </>
      }
    >
      <Panel>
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
                className="flex cursor-pointer flex-col gap-1.5 rounded-card border border-control p-3 has-checked:border-ink has-focus-visible:outline-2 has-focus-visible:outline-accent"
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
    </Section>
  );
}
