import { Activity, Globe, Megaphone } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { Empty } from "../../components/Empty";
import { Meter } from "../../components/Meter";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { Button } from "../../components/ui/button";
import { count } from "../../lib/format";
import { scopePath } from "../../nav";
import { plural } from "./headline";
import type { BrowserChannel, ChannelsView, SocialNetworkRow, UnresolvedRow } from "./types";

const th = "py-2 pr-3 text-left text-small font-medium text-muted";
const td = "border-t py-2.5 pr-3 align-top";

/** Unresolved lists the sends that may or may not have gone out, for the owner to answer. */
export function Unresolved({ rows, onAnswer }: { rows: UnresolvedRow[]; onAnswer: (path: string) => void }) {
  if (!rows.length) return null;
  return (
    <section aria-label="Sends of unknown outcome" className="rounded-card bg-pill-warning p-4 text-pill-warning-ink">
      <p>
        <b className="font-medium">{plural(rows.length, "send", "sends")} may or may not have gone out.</b> Check your Sent
        folder or the social network first, then say which. The agent never retries these on its own.
      </p>
      <ul className="mt-2 grid">
        {rows.map((u) => {
          const post = u.kind === "post";
          return (
            <li key={u.id} className="flex flex-wrap items-center justify-between gap-2 border-t border-current/20 py-2.5">
              <span className="min-w-0">
                <b className="font-medium">{post ? `${u.network} post` : u.kind === "browser" ? u.network : "Email"}</b>
                {" · "}
                {post && <>“{u.excerpt}”, attempted {u.at}</>}
                {u.kind === "browser" && (
                  <>
                    {u.action} to {u.lead}, “{u.excerpt}”, attempted {u.at}
                  </>
                )}
                {u.kind === "email" && (
                  <>
                    Step {u.step_no} to {u.lead}, “{u.subject}”, attempted {u.at}
                  </>
                )}
                {post && (
                  <span className="block text-small opacity-85">
                    "It went out" marks the post handed over so the agent checks for its link; "It did not" puts it back
                    in line to publish.
                  </span>
                )}
              </span>
              <span className="flex flex-none gap-2">
                <Button size="sm" onClick={() => onAnswer(`/channels/unresolved/${u.id}/sent`)}>
                  {post ? "It went out" : "It was sent"}
                </Button>
                <Button size="sm" onClick={() => onAnswer(`/channels/unresolved/${u.id}/not-sent`)}>
                  {post ? "It did not" : "It was not sent"}
                </Button>
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** BrowserCard is one network the agent acts on through its browser. */
export function BrowserCard({ bc, agent, onTurnOn }: { bc: BrowserChannel; agent: string; onTurnOn: () => void }) {
  const title = (
    <span className="flex flex-wrap items-center gap-2">
      {bc.label}
      <Pill tone={bc.head_tone}>{bc.head_pill}</Pill>
      {bc.channel_pill && <Pill tone={bc.channel_tone}>{bc.channel_pill}</Pill>}
      {bc.shared && <Pill>Shared with another agent</Pill>}
    </span>
  );
  return (
    <Panel title={title} icon={Globe} meta={bc.can_turn_on && <Button size="sm" onClick={onTurnOn}>Turn on</Button>}>
      <p className="mb-4 text-muted">{bc.summary}</p>
      <Rows
        items={[
          [
            "Account state",
            <>
              <Pill tone={bc.state_tone}>{bc.state_label}</Pill>{" "}
              <span className="text-small text-muted">
                as the browser service reports it{bc.last_inbox_read && ` · last inbox check ${bc.last_inbox_read}`}
              </span>
            </>,
          ],
          ...(bc.has_account
            ? [["Sharing", bc.shared ? "Shared with another agent; each sees only people it contacted" : "Used only by this agent"] as [string, string]]
            : []),
          ...(bc.waiting_drafts
            ? [
                [
                  "Waiting for you",
                  <Link className="underline" to={scopePath(agent, "approvals")}>
                    {plural(bc.waiting_drafts, `${bc.label} draft`, `${bc.label} drafts`)} on Approvals
                  </Link>,
                ] as [string, ReactNode],
              ]
            : []),
        ]}
      />
      <div className="mt-4 grid gap-3 border-t pt-4">
        {bc.actions.map((a) => (
          <div key={a.label} className="grid gap-1">
            <Meter label={a.label} value={a.used} max={a.cap} />
            <span className="text-small text-muted">
              {a.note} · {count(a.cap)} a day on this agent
            </span>
          </div>
        ))}
      </div>
    </Panel>
  );
}

const stopNotes = [
  ["Account needs signing in again:", "Sign in to the network again in the publisher, then press Resume."],
  ["The publisher refused a post:", "The publisher rejected the hand-off before sending it. Check the account in the publisher, then press Resume."],
  ["A post failed on the network:", "The network rejected a post or left it pending for more than 24 hours. Check the reason on Posts, then press Resume."],
];

/** SocialCard is the networks the agent publishes posts to. */
export function SocialCard({ agent, networks, onResume }: { agent: string; networks: SocialNetworkRow[]; onResume: (n: string) => void }) {
  const choose = (
    <Link className="text-small underline" to={scopePath(agent, "connections")}>
      Choose networks
    </Link>
  );
  if (!networks.length)
    return (
      <Panel title="Social publishing" icon={Megaphone} meta={choose}>
        <Empty>No social networks chosen yet. Choose networks on Connections to publish weekly posts.</Empty>
      </Panel>
    );
  return (
    <Panel title="Social publishing" icon={Megaphone} meta={choose}>
      <table className="w-full">
        <thead>
          <tr>
            <th className={th}>Network</th>
            <th className={th}>State and stop reason</th>
            <th className={`${th} text-right`}>Today's posts</th>
            <th className={th} aria-label="Action" />
          </tr>
        </thead>
        <tbody>
          {networks.map((n) => (
            <tr key={n.network}>
              <td className={`${td} font-medium`}>{n.label}</td>
              <td className={td}>
                <Pill tone={n.tone}>{n.pill}</Pill>
                <span className="mt-1 block text-small text-muted">{n.note}</span>
              </td>
              <td className={`${td} text-right tabular-nums`}>
                {count(n.sent)} <span className="text-muted">of {count(n.cap)}</span>
              </td>
              <td className={`${td} pr-0 text-right`}>
                {n.can_resume ? (
                  <Button size="sm" onClick={() => onResume(n.network)}>
                    {n.action_label}
                  </Button>
                ) : (
                  <span className="text-muted">–</span>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <ul className="mt-3 grid gap-1.5 rounded-control bg-raised p-3 text-small">
        {stopNotes.map(([what, why]) => (
          <li key={what}>
            <span className="font-medium">{what}</span> <span className="text-muted">{why}</span>
          </li>
        ))}
      </ul>
    </Panel>
  );
}

/** ProblemDays is the last 14 days' bounces and stop requests, the only early warnings a mailbox gives. */
export function ProblemDays({ v }: { v: ChannelsView }) {
  const row = (label: string, days: number[], total: number) => (
    <tr>
      <th scope="row" className={`${td} text-left font-normal`}>
        {label}
      </th>
      {days.map((n, i) => (
        <td key={i} className={`${td} px-1 text-right ${n ? "" : "text-muted"}`}>
          {n}
        </td>
      ))}
      <td className={`${td} pl-2 text-right font-medium`}>{total}</td>
    </tr>
  );
  return (
    <Panel title="Bounces and stop requests, last 14 days" icon={Activity} meta="The only early warnings a mailbox gives">
      <div className="overflow-x-auto">
        <table className="w-full tabular-nums">
          <thead>
            <tr>
              <th className={th} aria-label="Kind" />
              {v.days.map((d, i) => (
                <th key={i} className={`${th} px-1 text-right`}>
                  {d}
                </th>
              ))}
              <th className={`${th} pl-2 text-right`}>Total</th>
            </tr>
          </thead>
          <tbody>
            {row("Bounces", v.bounces, v.bounce_total)}
            {row("Stop requests", v.stops, v.stop_total)}
          </tbody>
        </table>
      </div>
    </Panel>
  );
}
