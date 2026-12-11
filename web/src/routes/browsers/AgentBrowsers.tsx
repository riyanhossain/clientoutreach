import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { joinNames, type EnvironmentsData } from "./environments";

type Choice = { agent: { id: string; name: string }; slot: number | "own" };

/**
 * AgentBrowsers sets which browser each agent uses: its own new one, one it
 * shares, or none. An agent takes the change up at its next turn.
 */
export function AgentBrowsers({ data }: { data: EnvironmentsData }) {
  const client = useQueryClient();
  const full = data.environments.length >= data.max;
  const use = useMutation({
    mutationFn: async ({ agent, slot }: Choice) => {
      let target = slot;
      if (target === "own") {
        const created = await api<{ slot: number }>("/api/environments", {
          method: "POST",
          body: JSON.stringify({ name: agent.name }),
        });
        target = created.slot;
      }
      return api(`/api/agents/${agent.id}/environment`, { method: "PUT", body: JSON.stringify({ slot: target }) });
    },
    onSettled: () => client.invalidateQueries(),
  });
  const err = use.error instanceof ApiError ? use.error : null;

  return (
    <Panel title="Which browser each agent uses" meta="Agents that share a browser take turns and share its daily caps">
      {data.agents.length === 0 ? (
        <Empty>No agents yet.</Empty>
      ) : (
        <ul className="grid">
          {data.agents.map((a) => {
            const others = (slot: number) =>
              data.agents.filter((o) => o.env_slot === slot && o.id !== a.id).map((o) => o.name);
            const id = `browser-of-${a.id}`;
            return (
              <li key={a.id} className="grid grid-cols-[minmax(0,1fr)] gap-2 border-b border-rule py-3 first:pt-0 last:border-0 last:pb-0 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] sm:items-center">
                <label htmlFor={id} className="font-medium">
                  {a.name}
                </label>
                <div className="grid min-w-0 gap-1">
                  <select
                    id={id}
                    value={a.env_slot}
                    disabled={use.isPending}
                    onChange={(e) => {
                      const v = e.target.value;
                      use.mutate({ agent: a, slot: v === "own" ? "own" : Number(v) });
                    }}
                    className="h-8 w-full min-w-0 rounded-control border border-control bg-surface px-2"
                  >
                    <option value="own" disabled={full}>
                      Its own new browser{full ? " (all places in use)" : ""}
                    </option>
                    {data.environments.map((e) => {
                      const sharing = others(e.slot);
                      return (
                        <option key={e.slot} value={e.slot}>
                          {sharing.length ? `${e.name}, shared with ${joinNames(sharing)}` : e.name}
                        </option>
                      );
                    })}
                    <option value={0}>None: email and social publishing keep working</option>
                  </select>
                  {use.variables?.agent.id === a.id && use.isError && (
                    <p role="alert" className="text-small text-negative">
                      {err?.fields.name ?? err?.fields.slot ?? err?.message ?? "That did not work. The service's log says why."}
                    </p>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
