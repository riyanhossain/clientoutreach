import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { api } from "../../api/client";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { Empty } from "../../components/Empty";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { scopePath } from "../../nav";
import { CreateDialog, DeleteDialog, RenameDialog } from "./AgentDialogs";
import { goalLabel, type Agent } from "./agent";

const created = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });

/** Agents lists every agent, oldest first, to create, rename, pause, resume and delete. */
export function Agents() {
  const client = useQueryClient();
  // The same key and shape as the sidebar's switcher, so both share one answer.
  const { data: agents, isError } = useQuery({
    queryKey: ["agents"],
    queryFn: async () => (await api<{ agents: Agent[] }>("/api/agents")).agents,
  });
  const [creating, setCreating] = useState(false);
  const [renaming, setRenaming] = useState<Agent | null>(null);
  const [deleting, setDeleting] = useState<Agent | null>(null);
  const pause = useMutation({
    mutationFn: ({ id, action }: { id: string; action: "pause" | "resume" }) =>
      api(`/api/agents/${id}/${action}`, { method: "POST" }),
    onSuccess: () => client.invalidateQueries(),
  });

  return (
    <>
      <PageHeader
        title="Agents"
        sub={`${agents?.length === 1 ? "1 agent" : `${agents?.length ?? 0} agents`}, oldest first. Each keeps its own leads, mailboxes, budget and keys.`}
        actions={
          <Button variant="primary" onClick={() => setCreating(true)}>
            <Plus />
            New agent
          </Button>
        }
      />

      {isError && <p role="alert" className="mb-4 text-negative">The agents could not be read. Try again.</p>}
      {pause.isError && <p role="alert" className="mb-4 text-negative">That did not work. The service's log says why.</p>}
      {agents?.length === 0 ? (
        <Empty>No agents yet. Create one to start finding clients.</Empty>
      ) : (
        <Panel className="p-0">
          <div className="relative overflow-x-auto">
            <table className="w-full text-left tabular-nums">
              <thead className="text-small text-muted">
                <tr className="border-b">
                  <th className="px-5 py-2.5 font-medium">Agent</th>
                  <th className="px-3 py-2.5 font-medium">Goal</th>
                  <th className="px-3 py-2.5 font-medium">State</th>
                  <th className="px-3 py-2.5 font-medium">Created</th>
                  <th className="px-5 py-2.5 text-right font-medium">
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {agents?.map((a) => (
                  <tr key={a.id} className="border-b border-rule last:border-0">
                    <td className="px-5 py-3">
                      <Link to={scopePath(a.id, "")} className="font-medium hover:underline">
                        {a.name}
                      </Link>
                      <div className="font-mono text-small text-muted">{a.id}</div>
                    </td>
                    <td className="px-3 py-3 whitespace-nowrap">{goalLabel(a.goal)}</td>
                    <td className="px-3 py-3">
                      {a.state === "running" ? (
                        <Pill tone="positive" dot>
                          Running
                        </Pill>
                      ) : (
                        <Pill dot>Paused</Pill>
                      )}
                    </td>
                    <td className="px-3 py-3 whitespace-nowrap text-muted">{created.format(new Date(a.created_at))}</td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-2">
                        <Button
                          size="sm"
                          disabled={pause.isPending}
                          onClick={() => pause.mutate({ id: a.id, action: a.state === "running" ? "pause" : "resume" })}
                        >
                          {a.state === "running" ? "Pause" : "Resume"}
                        </Button>
                        <Button size="sm" onClick={() => setRenaming(a)}>
                          Rename
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => setDeleting(a)}>
                          Delete
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Panel>
      )}
      <p className="mt-3 text-small text-muted">
        Paused, an agent keeps reading replies and opt-outs, and its screens keep working, but it sends nothing new.
      </p>

      <CreateDialog open={creating} onOpenChange={setCreating} />
      <RenameDialog agent={renaming} onClose={() => setRenaming(null)} />
      <DeleteDialog agent={deleting} onClose={() => setDeleting(null)} />
    </>
  );
}
