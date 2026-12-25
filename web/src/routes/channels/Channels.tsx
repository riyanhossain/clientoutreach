import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleAlert, CircleCheck, Clock, Gauge, Hand, Mail, MailX, RefreshCw, Send, ShieldCheck, TrendingUp } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { type ReactNode, useState } from "react";
import { api } from "../../api/client";
import { Kpis } from "../../components/Kpis";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Rows } from "../../components/Rows";
import { Button } from "../../components/ui/button";
import { count } from "../../lib/format";
import { BrowserCard, ProblemDays, SocialCard, Unresolved } from "./ChannelCards";
import { canTurnOnEmail, emailHeadline, emailPill } from "./headline";
import { NoAgent, post, Result, ScreenTabs, useAgent } from "./parts";
import type { ChannelsView, TestResult } from "./types";

type Row = [string, ReactNode, LucideIcon];

/**
 * Channels is one agent's channels (GET /api/agents/{id}/channels): email,
 * the browser channels, social publishing, the sends of unknown outcome, and
 * the last 14 days' bounces and stop requests.
 */
export function Channels() {
  const agent = useAgent();
  return agent ? <ChannelsScreen agent={agent} /> : <NoAgent />;
}

function ChannelsScreen({ agent }: { agent: string }) {
  const base = `/api/agents/${agent}`;
  const qc = useQueryClient();
  const { data: v, isError } = useQuery({
    queryKey: ["agents", agent, "channels"],
    queryFn: () => api<ChannelsView>(`${base}/channels`),
  });
  // The last action's answer; Turn on email follows a passing Test connection.
  const [last, setLast] = useState<{ path: string; result?: TestResult }>();
  const act = useMutation({
    mutationFn: (path: string) => post<TestResult | undefined>(base + path),
    onSuccess: (result, path) => {
      setLast({ path, result });
      return qc.invalidateQueries({ queryKey: ["agents", agent] });
    },
  });

  if (isError) return <p className="text-muted">The channels could not be loaded. Reload the page to try again.</p>;
  if (!v) return <p className="text-muted">Loading…</p>;
  const test = last?.path === "/channels/email/test" ? last.result : undefined;
  const h = emailHeadline(v, test);
  const [pill, tone] = emailPill(v, test);
  const run = (path: string) => act.mutate(path);

  return (
    <>
      <PageHeader
        title="Channels"
        pills={
          <>
            <Pill tone={tone}>{pill}</Pill>
            {v.email.ramp && (
              <Pill>
                <TrendingUp aria-hidden="true" className="size-3.5" strokeWidth={1.75} />
                Ramping up
              </Pill>
            )}
          </>
        }
        sub={
          <>
            <b>{h.lead}</b> {h.rest}
          </>
        }
        actions={
          <>
            {v.email.status === "stopped" && <Button onClick={() => run("/channels/email/resume")}>Resume email</Button>}
            {canTurnOnEmail(v, test) && (
              <Button variant="primary" onClick={() => run("/channels/email/resume")}>
                Turn on email
              </Button>
            )}
            <Button onClick={() => run("/channels/email/test")} disabled={act.isPending}>
              <RefreshCw aria-hidden="true" strokeWidth={1.75} />
              Test connection
            </Button>
          </>
        }
      />
      <ScreenTabs agent={agent} current="channels" />
      <div className="grid gap-4">
        <Result result={last?.result} />
        {act.isError && <Result result={{ ok: false, lines: ["That did not go through. Reload the page and try again."] }} />}
        <Unresolved rows={v.unresolved} onAnswer={run} />
        <Kpis
          label="Email today"
          items={[
            {
              label: "First contacts today",
              value: count(v.email.first_sent),
              of: count(v.email.first_cap),
              meter: { value: v.email.first_sent, max: v.email.first_cap },
              note: v.email.ramp,
              icon: Send,
            },
            {
              label: "Bounces, 14 days",
              value: count(v.bounce_total),
              note: "With stop requests, the only early warnings a mailbox gives",
              icon: MailX,
            },
            {
              label: "Stop requests, 14 days",
              value: count(v.stop_total),
              note: "Each one is on the do-not-contact list for good",
              icon: Hand,
            },
            { label: "Last send", value: v.email.last_success, icon: Clock },
          ]}
        />
        <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_360px]">
          <div className="grid min-w-0 gap-4">
            <ProblemDays v={v} />
            {v.browser_channels.map((bc) => (
              <BrowserCard key={bc.network} bc={bc} agent={agent} onTurnOn={() => run(`/channels/${bc.network}/resume`)} />
            ))}
            {v.show_social && <SocialCard agent={agent} networks={v.networks} onResume={(n) => run(`/channels/${n}/resume`)} />}
          </div>
          <div className="grid min-w-0 gap-4">
            <Panel title="Email" icon={Mail}>
              <Rows
                items={[
                  ["Status", <Pill tone={tone}>{pill}</Pill>, CircleCheck],
                  ...(v.email.reason ? [["Why", v.email.reason, CircleAlert] as Row] : []),
                  ["Last send", v.email.last_success, Clock],
                  [
                    "Today's cap",
                    <>
                      {count(v.email.first_cap)} <span className="text-small font-normal text-muted">{v.email.ramp}</span>
                    </>,
                    Gauge,
                  ],
                  ...v.email.today.map(
                    (t) => [t.label, `${count(t.sent)} of ${count(t.cap)}`, Mail] as Row,
                  ),
                ]}
              />
              <p className="mt-4 text-small text-muted">Passwords are kept in this agent's own store and are never shown.</p>
            </Panel>
            {v.browser_channels.length > 0 && (
              <Panel title="Browser channel rules" icon={ShieldCheck} meta="Always on">
                <ul className="grid gap-3">
                  {[
                    ["Every action waits for you", "Comments, connection requests and messages are approved one at a time on Approvals"],
                    ["Only after a signal", "The agent acts only when a matching post, comment reply, accepted request or message allows it"],
                    ["Stops on any check", "A sign-in prompt, verification step or warning stops the account at once"],
                  ].map(([rule, note]) => (
                    <li key={rule}>
                      <span className="font-medium">{rule}</span>
                      <span className="block text-small text-muted">{note}</span>
                    </li>
                  ))}
                </ul>
              </Panel>
            )}
          </div>
        </div>
      </div>
    </>
  );
}
