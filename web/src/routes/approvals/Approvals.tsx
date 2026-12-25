import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { Link, useLocation, useSearchParams } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { PageHeader } from "../../components/PageHeader";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { agentOf, scopePath } from "../../nav";
import { type Kind, type Queue, summary } from "./items";
import { Detail } from "./Detail";

const filters: { kind: "all" | Kind; label: string }[] = [
  { kind: "all", label: "All" },
  { kind: "reply", label: "Replies" },
  { kind: "sequence", label: "Sequences" },
  { kind: "spot", label: "Spot checks" },
  { kind: "social", label: "Social" },
];

/**
 * Approvals is one agent's queue of items waiting for the owner, replies
 * first, beside the chosen item (?item=) or the first. Below 861 px it
 * shows the queue, or the chosen item with a way back.
 */
export function Approvals() {
  const agent = agentOf(useLocation().pathname);
  const [params] = useSearchParams();
  const kind = params.get("kind") ?? "all";
  // The item goes into an API path, so only a whole number is taken.
  const item = params.get("item") ?? "";
  const chosen = /^[1-9]\d*$/.test(item) ? Number(item) : null;
  const queue = useQuery({
    queryKey: ["approvals", agent, kind],
    queryFn: () => api<Queue>(`/api/agents/${agent}/approvals?kind=${kind}`),
    enabled: agent !== null,
  });
  if (!agent) return null;
  const q = queue.data;
  const rows = q?.groups.flatMap((g) => g.items) ?? [];
  const selected = chosen ?? rows[0]?.id ?? null;
  const social = kind === "social";

  const link = (next: Record<string, string | null>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v === null) p.delete(k);
      else p.set(k, v);
    }
    return `?${p}`;
  };

  return (
    <>
      <PageHeader
        title="Approvals"
        sub={<span className="tabular-nums">{q ? summary(q) : queue.isError ? "" : "Loading the queue…"}</span>}
        actions={
          <p className="hidden max-w-[360px] text-right text-small text-faint frame:block">
            {social
              ? "Every comment, connection request and message waits for you one at a time, beside the signal that allows it."
              : "Emails wait for you here unless you let trusted campaigns send without your review in Settings. Replies always wait for you."}
          </p>
        }
      />
      {queue.isError && <p role="alert">The queue could not be read. {queue.error.message}</p>}
      {q?.waiting_posts && (
        <section className="mb-4 flex flex-wrap items-center justify-between gap-4 rounded-card border px-4 py-3">
          <div>
            <b className="font-medium tabular-nums">{q.waiting_posts.text}</b>
            <p className="mt-0.5 text-small text-muted">
              Weekly social posts are reviewed together on Posts and never go out automatically.
            </p>
          </div>
          <Button asChild size="sm">
            <Link to={scopePath(agent, "posts")}>Open Posts</Link>
          </Button>
        </section>
      )}
      {q && (
        <div className="grid grid-cols-[minmax(0,1fr)] rounded-card border frame:grid-cols-[280px_minmax(0,1fr)] min-[1025px]:grid-cols-[340px_minmax(0,1fr)]">
          <div className={`${chosen ? "hidden" : "flex"} min-w-0 flex-col frame:flex frame:border-r`}>
            <div role="group" aria-label="Show" className="flex flex-wrap gap-1.5 border-b border-rule px-4 py-3">
              {filters
                .filter((f) => f.kind !== "social" || q.counts.social > 0 || social)
                .map((f) => (
                  <Link
                    key={f.kind}
                    to={link({ kind: f.kind === "all" ? null : f.kind, item: null })}
                    aria-pressed={kind === f.kind}
                    className="inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 whitespace-nowrap text-muted hover:text-ink aria-pressed:border-transparent aria-pressed:bg-active aria-pressed:font-medium aria-pressed:text-ink"
                  >
                    {f.label} <span className="tabular-nums">{q.counts[f.kind]}</span>
                  </Link>
                ))}
            </div>
            <nav aria-label="Waiting for a decision">
              {q.groups.map((g) => (
                <div key={g.kind}>
                  <div className="px-4 pt-2.5 pb-1.5 text-label font-medium text-faint">{g.title}</div>
                  {g.items.map((row) => (
                    <Link
                      key={row.id}
                      to={link({ item: String(row.id) })}
                      aria-current={row.id === selected ? "true" : undefined}
                      className="relative grid grid-cols-[minmax(0,1fr)_auto] gap-x-2 gap-y-0.5 border-t border-rule px-4 py-3 hover:bg-raised aria-[current]:bg-active aria-[current]:before:absolute aria-[current]:before:inset-y-0 aria-[current]:before:left-0 aria-[current]:before:w-0.5 aria-[current]:before:bg-accent"
                    >
                      <span className="truncate font-medium">{row.name}</span>
                      <span className="text-small text-muted tabular-nums">{row.when}</span>
                      <span className="col-span-full flex min-w-0 items-center gap-1.5 text-muted">
                        {row.urgent && <Pill tone="warning">Urgent</Pill>}
                        <span className="truncate">{row.line}</span>
                      </span>
                    </Link>
                  ))}
                </div>
              ))}
              {rows.length === 0 && (
                <div className="p-4">
                  <Empty>Nothing waits here.</Empty>
                </div>
              )}
            </nav>
          </div>
          <div className={`${chosen ? "block" : "hidden"} min-w-0 p-4 frame:block frame:px-6 frame:pt-5 frame:pb-6`}>
            {chosen && (
              <Button asChild variant="ghost" size="sm" className="mb-2 frame:hidden">
                <Link to={link({ item: null })}>
                  <ArrowLeft aria-hidden="true" />
                  Back to the queue
                </Link>
              </Button>
            )}
            {selected ? (
              <Detail key={selected} agent={agent} id={selected} next={link({ item: null })} />
            ) : (
              <Empty>Nothing to decide. New drafts appear here before anything is sent.</Empty>
            )}
          </div>
        </div>
      )}
    </>
  );
}
