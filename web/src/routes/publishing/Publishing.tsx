import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import { useState } from "react";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { formatBytes, formatCpu } from "../resources/resources-model";

interface Network {
  name: "mastodon" | "linkedin";
  server?: string;
  set: boolean;
  set_at?: string;
}

interface PublishingData {
  installed: boolean;
  on: boolean;
  networks: Network[];
  containers: { name: string; state: string; cpu_milli: number; mem_bytes: number }[];
  agents_publishing: number;
  agent_count: number;
}

interface NetworkInput {
  network: Network["name"];
  server: string;
  client_id: string;
  client_secret: string;
}

const networkName: Record<Network["name"], string> = { mastodon: "Mastodon", linkedin: "LinkedIn" };

function networkStatus(networks: Network[], name: Network["name"]): Network | undefined {
  return networks.find((network) => network.name === name);
}

function NetworkForm({
  network,
  current,
  onSave,
}: {
  network: Network["name"];
  current?: Network;
  onSave: (input: NetworkInput) => Promise<void>;
}) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    setSaving(true);
    setError("");
    try {
      await onSave({
        network,
        server: String(fields.get("server") ?? ""),
        client_id: String(fields.get("client_id") ?? ""),
        client_secret: String(fields.get("client_secret") ?? ""),
      });
      form.reset();
    } catch {
      setError("The settings could not be saved. Check them and try again.");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Panel title={networkName[network]} meta={current?.set ? <Pill tone="positive">Configured</Pill> : <Pill>Not configured</Pill>}>
      <form className="grid gap-3" onSubmit={(event) => void submit(event)}>
        {network === "mastodon" && (
          <label className="grid gap-1.5 text-small font-medium">
            Server address
            <input
              name="server"
              type="url"
              defaultValue={current?.server ?? ""}
              placeholder="https://mastodon.example.com"
              autoComplete="url"
              required
              className="h-9 rounded-control border border-control bg-surface px-3 text-body font-normal text-ink"
            />
          </label>
        )}
        <label className="grid gap-1.5 text-small font-medium">
          Client ID {network === "mastodon" && <span className="font-normal text-muted">(optional; leave both credentials blank to register)</span>}
          <input
            name="client_id"
            autoComplete="off"
            className="h-9 rounded-control border border-control bg-surface px-3 text-body font-normal text-ink"
          />
        </label>
        <label className="grid gap-1.5 text-small font-medium">
          Client secret {network === "mastodon" && <span className="font-normal text-muted">(optional)</span>}
          <input
            name="client_secret"
            type="password"
            autoComplete="new-password"
            className="h-9 rounded-control border border-control bg-surface px-3 text-body font-normal text-ink"
          />
        </label>
        {error && <p className="text-small text-negative" role="alert">{error}</p>}
        <div className="flex items-center justify-between gap-3">
          {current?.set && <span className="text-small text-muted">Credentials are stored securely and never shown again.</span>}
          <Button className="ml-auto" disabled={saving}>
            {saving ? "Saving…" : "Save settings"}
          </Button>
        </div>
      </form>
    </Panel>
  );
}

/** Publishing controls the shared Postiz services and their network setup. */
export function Publishing() {
  const client = useQueryClient();
  const { data, isLoading, isError } = useQuery({
    queryKey: ["publishing"],
    queryFn: () => api<PublishingData>("/api/publishing"),
  });
  const stateChange = useMutation({
    mutationFn: (action: "on" | "off") =>
      api<PublishingData>(`/api/publishing/${action}`, { method: "POST" }),
    onSuccess: (next) => client.setQueryData(["publishing"], next),
  });
  const saveNetwork = useMutation({
    mutationFn: ({ network, ...input }: NetworkInput) =>
      api(`/api/publishing/networks/${network}`, { method: "POST", body: JSON.stringify(input) }),
    onSuccess: () => client.invalidateQueries({ queryKey: ["publishing"] }),
  });
  const memoryBytes = data?.containers.reduce((sum, item) => sum + item.mem_bytes, 0) ?? 0;
  const cpuMilli = data?.containers.reduce((sum, item) => sum + item.cpu_milli, 0) ?? 0;
  const memoryPercent = Math.min(100, memoryBytes / (1200 * 1024 * 1024) * 100);

  if (isLoading) return <p className="text-muted" role="status">Loading publishing settings…</p>;

  return (
    <div className="grid gap-5">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold">Publishing</h1>
          <p className="mt-1 text-muted">
            {isError ? "Publishing status could not be loaded." : data?.installed
              ? data.on ? "Publishing services are running." : "Publishing is off and using no service resources."
              : "Social publishing is not installed in this setup."}
          </p>
        </div>
        {data?.installed && (
          <div className="flex flex-wrap gap-2">
            {data.on ? (
              <>
                <Button disabled={stateChange.isPending} onClick={() => stateChange.mutate("off")}>Turn off</Button>
                <a href="/api/publishing/open" className="inline-flex h-8 items-center gap-2 rounded-control bg-primary px-3 text-small font-medium text-primary-ink hover:opacity-90">
                  Open the publisher <ExternalLink className="size-3.5" />
                </a>
              </>
            ) : (
              <>
                <Button variant="primary" disabled={stateChange.isPending} onClick={() => stateChange.mutate("on")}>Turn on</Button>
                <a href="/api/publishing/open" className="inline-flex h-8 items-center gap-2 rounded-control border border-control px-3 text-small font-medium hover:bg-raised">
                  Open the publisher <ExternalLink className="size-3.5" />
                </a>
              </>
            )}
          </div>
        )}
      </header>

      {isError && <p className="text-negative" role="alert">Publishing status could not be loaded. Try again.</p>}
      {stateChange.isError && <p className="text-negative" role="alert">The publishing services could not be changed. Check the service log.</p>}

      {data?.installed ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <Panel title="Publishing">
              <div className="flex items-center gap-2">
                <Pill tone={data.on ? "positive" : undefined}>{data.on ? "On" : "Off"}</Pill>
                <span className="text-small text-muted">Optional and off by default</span>
              </div>
            </Panel>
            <Panel title="Services using resources" meta={`${data.containers.length} ${data.containers.length === 1 ? "service" : "services"}`}>
              <p className="text-kpi tabular-nums">{formatBytes(memoryBytes)}</p>
              <p className="text-small text-muted">Current memory · {formatCpu(cpuMilli)} CPU</p>
              <div className="mt-3 h-2 overflow-hidden rounded-full bg-raised" role="progressbar" aria-label="Publishing memory compared with a typical 1,200 MB" aria-valuenow={Math.min(100, Math.round(memoryPercent))} aria-valuemin={0} aria-valuemax={100}>
                <div className="h-full rounded-full bg-accent" style={{ width: `${memoryPercent}%` }} />
              </div>
              <p className="mt-2 text-small text-muted">About 1 to 1.2 GB when running. Turn it off when no agent is publishing to free this memory.</p>
            </Panel>
            <Panel title="Network settings">
              <p className="text-kpi tabular-nums">{data.networks.filter((network) => network.set).length}<small className="ml-1 text-body text-muted">of 2 configured</small></p>
              <p className="text-small text-muted">Bluesky is connected inside Postiz.</p>
            </Panel>
            <Panel title="Agents with networks selected">
              <p className="text-kpi tabular-nums">{data.agents_publishing}<small className="ml-1 text-body text-muted">of {data.agent_count}</small></p>
              <p className="text-small text-muted">Each agent has its own Postiz workspace key.</p>
            </Panel>
          </div>

          <Panel title="The publisher (Postiz)">
            <div className="grid gap-4 md:grid-cols-2">
              <p className="text-muted">
                Create one login in Postiz, then make one workspace for each agent that will post. Connect that agent’s social accounts in its workspace and save its workspace API key on that agent’s Connections screen. A key opens only its own workspace.
              </p>
              <div>
                <p className="text-muted">
                  The publisher holds nothing for later: an agent hands a post over only when its scheduled time arrives. Postiz is protected by your Outreach sign-in.
                </p>
                <p className="mt-2 text-small text-muted">Open the publisher to sign in to Bluesky, Mastodon or LinkedIn inside a workspace.</p>
              </div>
            </div>
          </Panel>

          <Panel title="Publishing services">
            {data.containers.length === 0 ? (
              <p className="text-muted">No publishing services were found.</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left tabular-nums">
                  <thead className="text-small text-muted">
                    <tr className="border-b">
                      <th className="py-2 pr-3 font-medium">Service</th>
                      <th className="px-3 py-2 font-medium">State</th>
                      <th className="px-3 py-2 text-right font-medium">CPU</th>
                      <th className="py-2 pl-3 text-right font-medium">Memory</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.containers.map((container) => (
                      <tr className="border-b last:border-0" key={container.name}>
                        <td className="py-2.5 pr-3 font-medium capitalize">{container.name.replaceAll("-", " ")}</td>
                        <td className="px-3 py-2.5">
                          <Pill tone={container.state === "running" ? "positive" : undefined}>
                            {container.state === "running" ? "Running" : "Stopped"}
                          </Pill>
                        </td>
                        <td className="px-3 py-2.5 text-right">{formatCpu(container.cpu_milli)}</td>
                        <td className="py-2.5 pl-3 text-right">{formatBytes(container.mem_bytes)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>

          <section>
            <div className="mb-3">
              <h2 className="text-section font-semibold">Network setup</h2>
              <p className="mt-1 text-small text-muted">
                Connect accounts inside Postiz. Bluesky needs no setup here; Mastodon and LinkedIn settings are stored here.
              </p>
            </div>
            <div className="grid gap-4 xl:grid-cols-2">
              {(["mastodon", "linkedin"] as const).map((network) => (
                <NetworkForm
                  key={network}
                  network={network}
                  current={networkStatus(data.networks, network)}
                  onSave={(input) => saveNetwork.mutateAsync(input)}
                />
              ))}
            </div>
            {saveNetwork.isError && <p className="mt-3 text-small text-negative" role="alert">Network settings were not saved.</p>}
          </section>

          <Panel title="What each network needs">
            <div className="grid gap-3">
              <div className="border-b pb-3">
                <p className="font-medium">Bluesky <Pill tone="positive">Offered</Pill></p>
                <p className="mt-1 text-small text-muted">Free. Use a Bluesky app password when connecting the account in Postiz; nothing to configure on this page.</p>
              </div>
              <div className="border-b pb-3">
                <p className="font-medium">Mastodon <Pill tone="positive">Offered</Pill></p>
                <p className="mt-1 text-small text-muted">Free. Uses one public HTTPS server for the whole installation, so each agent’s Mastodon account must be on that server.</p>
              </div>
              <div className="border-b pb-3">
                <p className="font-medium">LinkedIn <Pill>Optional</Pill></p>
                <p className="mt-1 text-small text-muted">Free in money. Needs your own developer app, a LinkedIn Page associated with it, and Advertising API access approved.</p>
              </div>
              <div className="border-b pb-3">
                <p className="font-medium">Facebook, Instagram and Threads <Pill>Not offered</Pill></p>
                <p className="mt-1 text-small text-muted">Meta requires app review before publishing; Facebook posts only to Pages and Instagram only from professional accounts.</p>
              </div>
              <div>
                <p className="font-medium">X <Pill>Not offered</Pill></p>
                <p className="mt-1 text-small text-muted">X charges for API access to publish posts.</p>
              </div>
            </div>
          </Panel>
        </>
      ) : data ? (
        <Panel title="Publishing is not installed">
          <p className="text-muted">
            Social publishing is not included in this installation. Run the Outreach install command again to create the publishing services; your agents, leads and emails stay untouched.
          </p>
        </Panel>
      ) : null}
    </div>
  );
}
