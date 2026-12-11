import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Field } from "../../components/Field";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { count } from "../../lib/format";
import { memory, processor } from "../overview/figures";
import { AgentBrowsers } from "./AgentBrowsers";
import {
  accountNote,
  accountState,
  agentsText,
  listFinding,
  listTotals,
  runningText,
  turnOf,
  type EnvironmentsData,
} from "./environments";

/** Browsers lists every browser environment, makes a new one, and sets which one each agent uses. */
export function Browsers() {
  const { data, isError } = useQuery({
    queryKey: ["environments"],
    queryFn: () => api<EnvironmentsData>("/api/environments"),
    refetchInterval: 30_000,
  });
  if (isError) return <p role="alert" className="text-negative">The browsers could not be read. Try again.</p>;
  if (!data) return null;

  const envs = data.environments;
  const t = listTotals(envs, data.max);
  const now = new Date(data.updated_at);

  return (
    <>
      <div className="mb-6">
        <h1 className="text-title font-semibold">Browsers</h1>
        <p className="mt-1 text-muted">{listFinding(envs, data.max)}</p>
      </div>

      <div className="grid gap-6">
        <Kpis
          label="Browsers now"
          items={[
            { label: "Browsers running", value: count(t.running), of: count(envs.length), note: t.freeNote },
            { label: "Memory used now", value: memory(t.mem), note: `${processor(t.cpu)} CPU across running browsers` },
            { label: "Accounts", value: `${count(t.live)} live`, note: t.accountsNote },
            { label: "Who is in a browser", value: t.turns ? `${count(t.turns)} active` : "All free", note: t.turnsNote },
          ]}
        />

        <Panel title="All browsers" meta="One operation at a time per browser · shared caps counted together">
          {envs.length === 0 ? (
            <Empty>No browsers yet. Create one below.</Empty>
          ) : (
            <div className="relative -mx-5 overflow-x-auto">
              <table className="w-full text-left tabular-nums">
                <thead className="text-small text-muted">
                  <tr className="border-b">
                    <th className="px-5 py-2.5 font-medium">Browser</th>
                    <th className="px-3 py-2.5 font-medium">Running and memory</th>
                    <th className="px-3 py-2.5 font-medium">Agents that use it</th>
                    <th className="px-3 py-2.5 font-medium">Accounts</th>
                    <th className="px-3 py-2.5 font-medium">Using it now</th>
                    <th className="px-5 py-2.5 font-medium">
                      <span className="sr-only">Open</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {envs.map((e) => {
                    const turn = turnOf(e);
                    const signIn = e.accounts.some((a) => a.state === "signed_out" || a.state === "stopped");
                    return (
                      <tr key={e.slot} className="border-b border-rule align-top last:border-0">
                        <td className="px-5 py-3">
                          <Link to={`/browsers/${e.slot}`} className="font-medium hover:underline">
                            {e.name}
                          </Link>
                          <div className="text-small text-muted">
                            {e.agents.length === 0 ? "Unused" : e.agents.length === 1 ? "1 agent" : `${e.agents.length} agents, shared`}
                          </div>
                        </td>
                        <td className="px-3 py-3 whitespace-nowrap">{runningText(e)}</td>
                        <td className="px-3 py-3">{agentsText(e)}</td>
                        <td className="min-w-64 px-3 py-3">
                          {e.accounts.length === 0 && <span className="text-muted">None yet</span>}
                          {e.accounts.map((a) => {
                            const s = accountState(a);
                            return (
                              <div key={a.network} className="grid gap-1">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span>{a.label}</span>
                                  <Pill tone={s.tone}>{s.label}</Pill>
                                </div>
                                <div className="text-small text-muted">{accountNote(a, e, now)}</div>
                              </div>
                            );
                          })}
                        </td>
                        <td className="px-3 py-3">
                          {turn.owner ? <Pill tone="warning">{turn.label}</Pill> : turn.label}
                          <div className="text-small text-muted">{turn.note}</div>
                        </td>
                        <td className="px-5 py-3 text-right">
                          <Button asChild size="sm">
                            <Link to={`/browsers/${e.slot}${signIn && e.running ? "/view" : ""}`}>
                              {signIn && e.running ? "Sign in" : "Open"}
                            </Link>
                          </Button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Panel>

        <AgentBrowsers data={data} />
        <NewBrowser data={data} />
      </div>
    </>
  );
}

/** NewBrowser takes the lowest free place for a new browser and opens it. */
function NewBrowser({ data }: { data: EnvironmentsData }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const create = useMutation({
    mutationFn: (name: string) =>
      api<{ slot: number; started: boolean }>("/api/environments", { method: "POST", body: JSON.stringify({ name }) }),
    onSuccess: async (created) => {
      await client.invalidateQueries();
      navigate(`/browsers/${created.slot}`, { state: { notStarted: !created.started } });
    },
  });
  const err = create.error instanceof ApiError ? create.error : null;
  const taken = new Set(data.environments.map((e) => e.slot));
  const free = Array.from({ length: data.max }, (_, i) => i + 1).find((slot) => !taken.has(slot));

  return (
    <Panel title="New browser">
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="grid content-start gap-2 text-muted">
          <p>
            A browser is one isolated browser running in the background on this machine, with its own saved sign-ins and daily
            caps. Nothing opens on your desktop.
          </p>
          <p>
            Give an agent its own browser to keep its accounts separate, or share one across agents so they take turns one
            action at a time. Each running browser uses about 280 to 320 MB of memory.
          </p>
        </div>
        <form
          noValidate
          className="grid content-start gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate(name);
          }}
        >
          <Field
            id="name"
            label="Browser name"
            placeholder="Texas clinics browser"
            autoComplete="off"
            value={name}
            onChange={(e) => setName(e.target.value)}
            disabled={!free}
            error={err?.fields.name}
          />
          <p className="text-small text-muted tabular-nums">
            {free
              ? `Place ${free} of ${data.max} free. It starts with no accounts; accept a network's terms and sign in next.`
              : `All ${data.max} places are in use. Archive an unused browser to free one.`}
          </p>
          {create.isError && !err?.fields.name && (
            <p role="alert" className="text-negative">
              {err?.message ?? "Creating the browser did not work. The service's log says why."}
            </p>
          )}
          <div>
            <Button type="submit" variant="primary" disabled={!free || create.isPending}>
              New browser
            </Button>
          </div>
        </form>
      </div>
    </Panel>
  );
}
