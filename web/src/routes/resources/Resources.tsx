import { useQuery } from "@tanstack/react-query";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { formatBytes, formatCpu, formatMicros, resourcePath, type ResourceMetric, type ResourceSample } from "./resources-model";
import { useSearchParams } from "react-router";

interface Sample extends ResourceSample {
  rx_bytes: number;
  tx_bytes: number;
}

interface ContainerResource {
  container: string;
  name: string;
  state: string;
  current: Sample | null;
  samples: Sample[];
}

interface AgentResource {
  id: string;
  name: string;
  state: string;
  spend_micros: number;
  tokens_in: number;
  tokens_out: number;
  jobs_run: number;
}

interface ResourcesData {
  window: "24h" | "7d";
  since: string;
  updated_at: string;
  containers: ContainerResource[];
  agents: AgentResource[];
}

function ResourceChart({
  label,
  samples,
  since,
  updatedAt,
  window,
  metric,
}: {
  label: string;
  samples: Sample[];
  since: string;
  updatedAt: string;
  window: "24h" | "7d";
  metric: ResourceMetric;
}) {
  const path = resourcePath(samples, metric, since, updatedAt);
  return (
    <div className="min-w-0">
      <div className="mb-1 flex justify-between gap-2 text-small">
        <span className="text-muted">{label}</span>
        <span className="tabular-nums">{samples.length ? metric === "cpu_milli"
          ? formatCpu(samples.at(-1)?.cpu_milli ?? 0)
          : formatBytes(samples.at(-1)?.mem_bytes ?? 0)
          : "No samples"}</span>
      </div>
      {samples.length ? (
        <svg viewBox="0 0 100 30" preserveAspectRatio="none" className="h-16 w-full overflow-visible text-chart-1" role="img" aria-label={`${label} over ${window}`}>
          <path d={path} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
        </svg>
      ) : (
        <div className="grid h-16 place-items-center rounded-control border border-dashed border-control text-small text-faint">No samples in this period</div>
      )}
    </div>
  );
}

/** Resources shows service and container samples, and per-agent model and job usage. */
export function Resources() {
  const [search, setSearch] = useSearchParams();
  const window = search.get("window") === "7d" ? "7d" : "24h";
  const query = useQuery({
    queryKey: ["resources", window],
    queryFn: () => api<ResourcesData>(`/api/resources?window=${window}`),
    refetchInterval: 30_000,
  });

  return (
    <div className="grid gap-5">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold">Resources</h1>
          <p className="mt-1 text-muted">CPU and memory are sampled every 15 seconds and kept for 7 days. Model totals reset daily; jobs are counted across each agent’s lifetime.</p>
        </div>
        <div className="flex gap-1 rounded-control bg-raised p-1" aria-label="Resource history">
          {(["24h", "7d"] as const).map((value) => (
            <Button
              key={value}
              size="sm"
              variant={window === value ? "outline" : "ghost"}
              aria-pressed={window === value}
              onClick={() => setSearch(value === "24h" ? {} : { window: value })}
            >
              {value === "24h" ? "24 hours" : "7 days"}
            </Button>
          ))}
        </div>
      </header>

      {query.isLoading && <p className="text-muted" role="status">Loading resource samples…</p>}
      {query.isError && <p className="text-negative" role="alert">Resources could not be loaded. Try again.</p>}

      {query.data && (
        <>
          <div className="grid gap-4 xl:grid-cols-2">
            {query.data.containers.map((container) => (
              <Panel
                key={container.container}
                title={container.name}
                meta={container.state ? (
                  <Pill tone={container.state === "running" ? "positive" : undefined}>
                    {container.state === "running" ? "Running" : "Stopped"}
                  </Pill>
                ) : null}
              >
                {container.current ? (
                  <p className="mb-4 text-small text-muted">
                    Now: <span className="tabular-nums text-ink">{formatBytes(container.current.mem_bytes)}</span> memory ·{" "}
                    <span className="tabular-nums text-ink">{formatCpu(container.current.cpu_milli)}</span> CPU
                  </p>
                ) : (
                  <p className="mb-4 text-small text-muted">No current sample</p>
                )}
                <div className="grid gap-4 sm:grid-cols-2">
                  <ResourceChart label="CPU" samples={container.samples} since={query.data.since} updatedAt={query.data.updated_at} window={query.data.window} metric="cpu_milli" />
                  <ResourceChart label="Memory" samples={container.samples} since={query.data.since} updatedAt={query.data.updated_at} window={query.data.window} metric="mem_bytes" />
                </div>
              </Panel>
            ))}
          </div>

          <Panel title="Agent usage" meta="Today’s model totals · all-time jobs">
            {query.data.agents.length === 0 ? (
              <Empty>No agents have been created yet.</Empty>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left tabular-nums">
                  <thead className="text-small text-muted">
                    <tr className="border-b">
                      <th className="py-2 pr-3 font-medium">Agent</th>
                      <th className="px-3 py-2 text-right font-medium">Model spend</th>
                      <th className="px-3 py-2 text-right font-medium">Input tokens</th>
                      <th className="px-3 py-2 text-right font-medium">Output tokens</th>
                      <th className="py-2 pl-3 text-right font-medium">Jobs run</th>
                    </tr>
                  </thead>
                  <tbody>
                    {query.data.agents.map((agent) => (
                      <tr key={agent.id} className="border-b last:border-0">
                        <td className="py-2.5 pr-3">
                          <span className="block font-medium">{agent.name}</span>
                          <span className="font-mono text-small text-muted">{agent.id}</span>
                        </td>
                        <td className="px-3 py-2.5 text-right">{formatMicros(agent.spend_micros)}</td>
                        <td className="px-3 py-2.5 text-right">{agent.tokens_in.toLocaleString("en-US")}</td>
                        <td className="px-3 py-2.5 text-right">{agent.tokens_out.toLocaleString("en-US")}</td>
                        <td className="py-2.5 pl-3 text-right">{agent.jobs_run.toLocaleString("en-US")}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>
        </>
      )}
    </div>
  );
}
