import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate } from "react-router";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { agentOf, scopePath } from "../../nav";
import { Decide, SectionRows } from "./SectionRows";
import { tones, versionIn, type VersionPage } from "./sections";

/** StrategyVersion is one version on its own: what it says, and the decision while it is proposed. */
export function StrategyVersion() {
  const { pathname } = useLocation();
  const agent = agentOf(pathname);
  const sid = versionIn(pathname);
  const navigate = useNavigate();
  const q = useQuery({
    queryKey: ["strategy", agent, sid],
    queryFn: () => api<VersionPage>(`/api/agents/${agent}/strategy/${sid}`),
    enabled: agent !== null && sid !== null,
    refetchInterval: (q) => (q.state.data?.status === "writing" ? 2000 : false),
  });
  if (!agent || !sid) return null;
  const v = q.data;
  const back = scopePath(agent, "strategy");
  if (!v) {
    return q.isError ? (
      <p role="alert">This version could not be read. {q.error.message}</p>
    ) : (
      <p className="text-muted">Loading…</p>
    );
  }
  return (
    <>
      <p className="mb-2 text-small text-muted">
        <Link className="underline" to={back}>
          Strategy
        </Link>{" "}
        / Version {v.version}
      </p>
      <div className="mb-5 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold tabular-nums">Version {v.version}</h1>
          <p className="mt-1 flex flex-wrap items-center gap-2 text-muted tabular-nums">
            <Pill tone={tones[v.status]}>{v.status_label}</Pill>
            {v.origin}. {v.summary}
          </p>
        </div>
        <Button asChild>
          <Link to={back}>Back to strategy</Link>
        </Button>
      </div>
      <div className="grid gap-4">
        {v.missing.length > 0 && (
          <section className="grid gap-2 rounded-card border bg-raised px-4 py-3">
            <b className="font-medium">What the agent didn't have for version {v.version}</b>
            <ul className="grid list-disc gap-1 pl-4">
              {v.missing.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
          </section>
        )}
        {v.status === "failed" && (
          <Panel title="Failed to write">
            <p className="text-negative">{v.fail_reason}</p>
          </Panel>
        )}
        {v.section && (
          <section className="min-w-0 overflow-hidden rounded-card border bg-surface">
            <header className="flex flex-wrap items-start justify-between gap-3 p-5 pb-3.5">
              <div>
                <h2 className="text-section font-semibold">Email strategy</h2>
                {v.dictated_text && <p className="mt-1 text-muted">Filed from what you wrote: "{v.dictated_text}"</p>}
              </div>
              <span className="text-small text-muted">Channel: Email</span>
            </header>
            <SectionRows versions={[v]} webSearch={v.web_search} />
            <Decide
              agent={agent}
              v={v}
              note={v.status === "proposed" ? "Waiting for your decision." : "Editing creates a new proposed version."}
              onDone={() => navigate(back)}
            />
          </section>
        )}
      </div>
    </>
  );
}
