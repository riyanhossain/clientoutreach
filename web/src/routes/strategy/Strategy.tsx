import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { Link, useLocation } from "react-router";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { agentOf, scopePath } from "../../nav";
import { AreaField, Block } from "./Block";
import { Decide, SectionRows, VersionHead } from "./SectionRows";
import { type Page, type Row, shown, tones } from "./sections";

/**
 * Strategy is one agent's strategy: the proposal beside the version running
 * now, the ways to make a new version, and every version so far. While a
 * version is being written it asks again every 2 s until it is done.
 */
export function Strategy() {
  const agent = agentOf(useLocation().pathname);
  const qc = useQueryClient();
  const page = useQuery({
    queryKey: ["strategy", agent],
    queryFn: () => api<Page>(`/api/agents/${agent}/strategy`),
    enabled: agent !== null,
    refetchInterval: (q) => (q.state.data?.candidate?.status === "writing" ? 2000 : false),
  });
  const done = () => qc.invalidateQueries({ queryKey: ["strategy", agent] });
  const propose = useMutation({
    mutationFn: () => api(`/api/agents/${agent}/strategy/propose`, { method: "POST" }),
    onSuccess: done,
  });
  const [words, setWords] = useState("");
  const dictate = useMutation({
    mutationFn: (text: string) =>
      api(`/api/agents/${agent}/strategy/dictate`, { method: "POST", body: JSON.stringify({ text }) }),
    onSuccess: async () => {
      setWords("");
      await done();
    },
  });
  if (!agent) return null;
  const p = page.data;
  const link = (to: string) => scopePath(agent, to);

  const header = (
    <div className="mb-5 flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-title font-semibold">Strategy</h1>
        <p className="mt-1 max-w-[80ch] text-muted tabular-nums">
          {p ? (
            <>
              <b className="font-medium text-ink">{p.lead}</b> {p.rest}
            </>
          ) : page.isError ? (
            ""
          ) : (
            "Loading the strategy…"
          )}
        </p>
      </div>
      {p && (
        <Button asChild>
          <Link to={link("brief")}>{p.has_brief ? "Read the brief" : "Write the brief"}</Link>
        </Button>
      )}
    </div>
  );
  if (!p) {
    return (
      <>
        {header}
        {page.isError && <p role="alert">The strategy could not be read. {page.error.message}</p>}
      </>
    );
  }

  const c = p.candidate;
  const cards = shown(p);
  const note =
    cards.length > 1
      ? `Approving version ${cards[0].version} supersedes version ${cards[1].version} for new leads. Sequences already approved finish as they were approved, and changed angles or steps return the campaign to review all.`
      : cards[0]?.status === "proposed"
        ? "Nothing hunts or drafts until you approve this version."
        : `Editing creates a new proposed version and leaves version ${cards[0]?.version} running until you approve the new one.`;
  const dictateError = dictate.error instanceof ApiError ? (dictate.error.fields.text ?? dictate.error.message) : "";
  const fileWords = (e: FormEvent) => {
    e.preventDefault();
    dictate.mutate(words);
  };

  return (
    <>
      {header}
      <div className="grid gap-4">
        {!p.web_search && (
          <p className="rounded-card border bg-raised px-4 py-3">
            <b className="font-medium">Web search is not set up on this agent.</b> Strategies here find leads through
            open map data (places and map categories) and specific listing pages you name, and do not offer search
            phrases.
          </p>
        )}
        {!p.has_brief && (
          <Panel title="No brief yet">
            <p className="text-muted">
              This agent has no brief yet, so it cannot propose a strategy or file one from your words. Write what you
              offer and who it is for first.
            </p>
            <div className="mt-3 flex justify-end">
              <Button asChild variant="primary">
                <Link to={link("brief")}>Write the brief</Link>
              </Button>
            </div>
          </Panel>
        )}
        {c?.status === "writing" && (
          <Panel title="Being written">
            <div role="status" className="grid gap-2">
              <VersionHead v={{ ...c, summary: "" }} />
              <p className="text-muted">
                The planning model is writing sections from your brief and profile (or filing your words into
                sections).{" "}
                {p.approved
                  ? `Version ${p.approved.version} keeps running unchanged while you wait.`
                  : "Nothing runs until you approve it."}{" "}
                This page updates by itself when it is done.
              </p>
            </div>
          </Panel>
        )}
        {c?.status === "failed" && (
          <Panel title="Failed to write">
            <VersionHead v={{ ...c, summary: "" }} />
            <p className="mt-2 text-negative">{c.fail_reason}</p>
            {p.has_brief && (
              <div className="mt-3 flex flex-wrap justify-end gap-2">
                <Button asChild size="sm">
                  <Link to={link("settings")}>Open Settings</Link>
                </Button>
                <Button asChild size="sm">
                  <Link to={link("channels")}>Open Channels</Link>
                </Button>
                <Button size="sm" disabled={propose.isPending} onClick={() => propose.mutate()}>
                  Propose again
                </Button>
              </div>
            )}
          </Panel>
        )}
        {c?.status === "proposed" && c.missing.length > 0 && (
          <section className="grid gap-2 rounded-card border bg-raised px-4 py-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <b className="font-medium">What the agent didn't have for version {c.version}</b>
              <span className="text-small text-muted">
                It used only your brief, your profile and countries with email on, and left these out rather than
                guessing
              </span>
            </div>
            <ul className="grid list-disc gap-1 pl-4">
              {c.missing.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
            <p className="text-small text-muted">
              Add them on{" "}
              <Link className="underline" to={link("brief")}>
                Brief
              </Link>{" "}
              or{" "}
              <Link className="underline" to={link("settings/profile")}>
                Your profile
              </Link>{" "}
              and propose again, or{" "}
              <Link className="underline" to={link(`strategy/${c.id}/edit`)}>
                edit version {c.version}
              </Link>{" "}
              directly.
            </p>
          </section>
        )}
        {cards.length > 0 && (
          <section className="min-w-0 overflow-hidden rounded-card border bg-surface">
            <header className="flex flex-wrap items-start justify-between gap-3 p-5 pb-3.5">
              <div>
                <h2 className="text-section font-semibold">Email strategy, section by section</h2>
                <p className="mt-1 text-muted">
                  Nothing runs from a version until you approve it, and the agent never changes its own strategy.
                </p>
              </div>
              <span className="text-small text-muted">Channel: Email</span>
            </header>
            <div className={`grid gap-4 border-t bg-raised px-5 py-3.5 ${cards.length > 1 ? "frame:grid-cols-2 frame:gap-6" : ""}`}>
              {cards.map((v) => (
                <VersionHead key={v.id} v={v} />
              ))}
            </div>
            <SectionRows versions={cards} webSearch={p.web_search} />
            <Decide agent={agent} v={cards[0]} note={note} />
          </section>
        )}
        {p.has_brief && !c && cards.length === 0 && (
          <Panel title="No strategy yet">
            <p className="text-muted">
              No strategy yet. Nothing hunts, scores or drafts until you approve a version. Ask the agent to propose one
              from your brief, or write one in plain words below.
            </p>
            <div className="mt-3 flex justify-end">
              <Button variant="primary" disabled={propose.isPending} onClick={() => propose.mutate()}>
                Propose a strategy
              </Button>
            </div>
          </Panel>
        )}
        {propose.error && (
          <p role="alert" className="text-negative">
            {propose.error.message}
          </p>
        )}
      </div>

      {p.has_brief && (
        <Block
          title="Make a new version"
          desc={
            <>
              <p>
                Three ways, freely mixed: let the agent propose from your brief and profile, edit any version field by
                field, or write the plan in your own words for the agent to file into sections.
              </p>
              <p>Every route produces a proposed version that waits for your approval before anything runs.</p>
            </>
          }
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <b className="font-medium">Ask the agent for a proposal</b>
              <p className="mt-0.5 text-small text-muted">
                Reads only your brief, your profile, the goal, the starting-point hint, and the countries where email is
                on.
              </p>
            </div>
            <Button disabled={propose.isPending} onClick={() => propose.mutate()}>
              Propose a strategy
            </Button>
          </div>
          <form onSubmit={fileWords} className="grid gap-3 border-t border-rule pt-4">
            <AreaField
              id="dictated_text"
              label="Write or paste a strategy in plain words"
              rows={4}
              value={words}
              onChange={setWords}
              error={dictateError}
            />
            <div className="flex flex-wrap items-center justify-between gap-3">
              <span className="text-small text-muted">Nothing is added beyond what you state here.</span>
              <Button type="submit" disabled={dictate.isPending}>
                File into sections
              </Button>
            </div>
          </form>
        </Block>
      )}

      {p.history.length > 0 && <History agent={agent} rows={p.history} />}
    </>
  );
}

function History({ agent, rows }: { agent: string; rows: Row[] }) {
  return (
    <section className="min-w-0 rounded-card border bg-surface">
      <header className="flex flex-wrap items-center justify-between gap-3 px-5 pt-5 pb-3">
        <h2 className="text-section font-semibold">Version history</h2>
        <span className="text-small text-faint">Newest first, superseded and discarded versions kept</span>
      </header>
      <div className="relative overflow-x-auto">
        <table className="w-full text-left">
          <thead className="text-small text-muted">
            <tr className="border-t">
              <th className="px-5 py-2 font-normal">Version</th>
              <th className="px-3 py-2 font-normal">Status</th>
              <th className="hidden px-3 py-2 font-normal frame:table-cell">How it was made</th>
              <th className="hidden px-3 py-2 font-normal frame:table-cell">Notes</th>
              <th className="px-5 py-2">
                <span className="sr-only">Open</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => {
              const note = r.status === "failed" ? r.fail_reason : r.note;
              return (
                <tr key={r.id} className="border-t border-rule align-top">
                  <td className="px-5 py-3">
                    <div className="font-medium tabular-nums">Version {r.version}</div>
                    <div className="text-small text-muted tabular-nums">{r.when}</div>
                    <div className="mt-0.5 text-small text-muted frame:hidden">{note}</div>
                  </td>
                  <td className="px-3 py-3">
                    <Pill tone={tones[r.status]}>{r.status_label}</Pill>
                  </td>
                  <td className="hidden px-3 py-3 text-muted frame:table-cell">{r.origin}</td>
                  <td className="hidden px-3 py-3 frame:table-cell">
                    <span className={r.status === "failed" ? "text-negative" : "text-muted"}>{note}</span>
                    {r.dictated_text && (
                      <span className="mt-0.5 block text-small text-muted">Your words: "{r.dictated_text}"</span>
                    )}
                  </td>
                  <td className="px-5 py-3 text-right">
                    {r.editable ? (
                      <Button asChild size="sm">
                        <Link to={scopePath(agent, `strategy/${r.id}/edit`)}>Edit</Link>
                      </Button>
                    ) : r.can_view ? (
                      <Button asChild size="sm" variant="ghost">
                        <Link to={scopePath(agent, `strategy/${r.id}`)}>View</Link>
                      </Button>
                    ) : (
                      <span className="text-muted">–</span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}
