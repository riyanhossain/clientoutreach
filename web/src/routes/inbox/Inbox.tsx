import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useSearchParams } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { relativeTime } from "../../lib/format";
import { agentOf } from "../../nav";
import { classTone, plural } from "../leads/format";
import { Alerts } from "./Alerts";

interface InboxPage {
  total: number;
  waiting: number;
  classes: { class: string; label: string; count: number }[];
  replies: {
    id: number;
    lead_id: number;
    lead: string;
    class: string;
    class_label: string;
    summary: string;
    at: string;
    body: string;
    item_id: number;
    answered: boolean;
    pinned: boolean;
  }[];
}

/** Inbox is one agent's replies, newest first, with the ones waiting for an answer pinned on top. */
export function Inbox() {
  // from the raw path: useParams decodes %2F, which would let a link put ../ into the API path
  const agent = agentOf(useLocation().pathname) ?? "";
  const [params, setParams] = useSearchParams();
  const current = params.get("class") ?? "";
  const { data } = useQuery({
    queryKey: ["inbox", agent, current],
    queryFn: () =>
      api<InboxPage>(`/api/agents/${agent}/inbox${current ? `?class=${encodeURIComponent(current)}` : ""}`),
    enabled: agent !== "",
  });
  if (!data) return null;
  const tabs = [{ class: "", label: "All", count: data.total }, ...data.classes];
  const now = new Date();

  return (
    <>
      <div className="mb-5">
        <h1 className="text-title font-semibold">Inbox</h1>
        <p className="mt-1 text-muted tabular-nums">
          {data.total ? (
            <>
              <b className="font-medium text-ink">{plural(data.total, "reply", "replies")}.</b> {data.waiting}{" "}
              {data.waiting === 1 ? "is" : "are"} waiting for your answer.
            </>
          ) : (
            <>
              <b className="font-medium text-ink">No replies yet.</b> Replies to the agent's emails appear here.
            </>
          )}
        </p>
      </div>

      <Alerts agent={agent} />

      {data.total > 0 && (
        <div role="group" aria-label="Class" className="mb-4 flex flex-wrap gap-1.5">
          {tabs.map((t) => (
            <Button
              key={t.class}
              size="sm"
              variant={t.class === current ? "outline" : "ghost"}
              aria-pressed={t.class === current}
              onClick={() => setParams(t.class ? { class: t.class } : {})}
            >
              {t.label} <span className="tabular-nums">{t.count}</span>
            </Button>
          ))}
        </div>
      )}

      {data.replies.length === 0 ? (
        data.total > 0 && <Empty>No replies of this class.</Empty>
      ) : (
        <div className="divide-y rounded-card border">
          {data.replies.map((r) => (
            <article key={r.id} className="grid gap-2 p-4">
              <header className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="flex flex-wrap items-center gap-2 font-medium">
                  <Link to={`../leads/${r.lead_id}`} relative="path" className="hover:underline">
                    {r.lead}
                  </Link>
                  <Pill tone={classTone(r.class)}>{r.class_label}</Pill>
                  {r.pinned && <Pill tone="warning">Waiting for you</Pill>}
                </h2>
                <span className="text-small text-muted tabular-nums">{relativeTime(r.at, now)}</span>
              </header>
              {r.summary && <p>{r.summary}</p>}
              {r.item_id > 0 ? (
                <div>
                  <Button size="sm" asChild>
                    <Link to={`../leads/${r.lead_id}#answer`} relative="path">
                      See the drafted answer
                    </Link>
                  </Button>
                </div>
              ) : (
                r.answered && (
                  <p className="text-small text-muted">
                    An answer was drafted and decided. It is on the{" "}
                    <Link to={`../leads/${r.lead_id}`} relative="path" className="underline">
                      lead's page
                    </Link>
                    .
                  </p>
                )
              )}
              <details>
                <summary className="cursor-pointer text-small text-muted">Show the reply</summary>
                <p className="mt-2 whitespace-pre-line">{r.body}</p>
              </details>
            </article>
          ))}
        </div>
      )}
    </>
  );
}
