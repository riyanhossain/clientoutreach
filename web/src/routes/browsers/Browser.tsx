import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { api, ApiError } from "../../api/client";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { count } from "../../lib/format";
import { memory, processor } from "../overview/figures";
import { AccountCard } from "./AccountCard";
import { AddNetwork } from "./AddNetwork";
import { actionsToday, agentsText, envFinding, joinNames, slotOf, turnOf, type EnvironmentData } from "./environments";

/** Browser is one browser environment: its reading, its accounts and their moves, adding a network, archiving. */
export function Browser() {
  const { pathname, state } = useLocation();
  const slot = slotOf(pathname);
  const [notice, setNotice] = useState<string | null>(state?.notStarted ? "The browser was saved, but it did not start. The service's log says why." : null);
  const { data, isError } = useQuery({
    queryKey: ["environment", slot],
    queryFn: () => api<EnvironmentData>(`/api/environments/${slot}`),
    enabled: slot !== null,
    refetchInterval: 30_000,
  });
  if (slot === null || (isError && !data)) {
    return <p role="alert" className="text-negative">There is no browser in this place.</p>;
  }
  if (!data) return null;

  const e = data.environment;
  const now = new Date(data.updated_at);
  const turn = turnOf(e);
  const today = actionsToday(e);
  const total = today.used.comment + today.used.connect + today.used.message;
  const first = e.accounts[0];

  return (
    <>
      <nav aria-label="Breadcrumb" className="mb-2 text-small text-muted">
        <Link to="/browsers" className="hover:underline">
          Browsers
        </Link>{" "}
        / {e.name}
      </nav>
      <div className="mb-6 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-title font-semibold">{e.name}</h1>
          <p className="mt-1 text-muted">{envFinding(e)}</p>
        </div>
        {e.running && (
          <Button asChild variant="primary">
            <Link to={`/browsers/${e.slot}/view`}>Open browser view</Link>
          </Button>
        )}
      </div>
      {notice && (
        <p role="status" className="mb-4 rounded-control border px-3 py-2">
          {notice}
        </p>
      )}

      <div className="grid gap-6">
        <Kpis
          label="This browser now"
          items={[
            { label: "Browser", value: e.running ? "Running" : "Stopped", note: turn.label },
            {
              label: "Memory and CPU",
              value: !e.running ? "0 MB" : e.sample ? memory(e.sample.mem_bytes) : "—",
              note: !e.running
                ? "Browser is stopped"
                : e.sample
                  ? `${processor(e.sample.cpu_milli)} CPU · ${memory(e.rx_bytes)} in, ${memory(e.tx_bytes)} out today`
                  : "Waiting for a reading",
            },
            {
              label: e.agents.length > 1 ? "Agents sharing it" : "Agents using it",
              value: count(e.agents.length),
              note: agentsText(e),
            },
            {
              label: "Actions today",
              value: count(total),
              note: first
                ? `Daily read limits: up to ${first.read_limits.search} searches, ${first.read_limits.inbox} inbox checks`
                : "No accounts yet",
            },
          ]}
        />

        {e.accounts.map((a) => (
          <AccountCard key={a.network} env={e} account={a} now={now} onDone={setNotice} />
        ))}

        {data.add_networks.length > 0 && <AddNetwork slot={e.slot} networks={data.add_networks} />}
        <Archive slot={e.slot} name={e.name} users={e.agents.map((a) => a.name)} />
      </div>
    </>
  );
}

/** Archive stops the browser and frees its place, once no agent uses it. */
function Archive({ slot, name, users }: { slot: number; name: string; users: string[] }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const archive = useMutation({
    mutationFn: () => api(`/api/environments/${slot}/archive`, { method: "POST" }),
    onSuccess: async () => {
      await client.invalidateQueries();
      navigate("/browsers");
    },
  });
  const err = archive.error instanceof ApiError ? archive.error : null;
  return (
    <Panel title="Archive browser">
      <p className="text-muted">
        Archiving stops this browser and frees its place for a new one. A browser cannot be archived while any agent uses it.
      </p>
      <div className="mt-4 flex flex-wrap items-center gap-3">
        <Button disabled={users.length > 0 || archive.isPending} onClick={() => archive.mutate()}>
          Archive
        </Button>
        <span className="text-small text-muted">
          {users.length > 0
            ? `${name} is in use by ${users.length === 1 ? "1 agent" : `${users.length} agents`}. Switch ${joinNames(users)} to another browser or none on the Browsers screen first.`
            : `${name} is not used by any agent.`}
        </span>
      </div>
      {archive.isError && (
        <p role="alert" className="mt-3 text-negative">
          {err?.message ?? "Archiving did not work. The service's log says why."}
        </p>
      )}
    </Panel>
  );
}
