import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { relativeTime } from "../../lib/format";
import { classTone, plural, shortDate } from "./format";
import type { LeadDetail, Mark } from "./types";

/** MarkIcon is one sequence mark on its own, for the legend and the timeline; the owner's own action is drawn as planned. */
export function MarkIcon({ kind }: { kind: Mark }) {
  return (
    <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" className="flex-none">
      {kind === "sent" && <circle cx="6" cy="6" r="4.5" fill="var(--text)" />}
      {kind === "reply" && (
        <rect x="2" y="2" width="8" height="8" rx="1.5" transform="rotate(45 6 6)" fill="var(--chart-1)" />
      )}
      {kind === "cancelled" && (
        <path d="M3 3l6 6M9 3l-6 6" stroke="var(--muted)" strokeWidth="1.5" strokeLinecap="round" />
      )}
      {(kind === "planned" || kind === "you") && (
        <circle cx="6" cy="6" r="3.75" fill="var(--surface)" stroke="var(--text)" strokeWidth="1.5" />
      )}
    </svg>
  );
}

/** Timeline is everything that happened to the lead, newest first. */
export function Timeline({ entries }: { entries: LeadDetail["timeline"] }) {
  if (entries.length === 0) return <Empty>Nothing has happened yet.</Empty>;
  const now = new Date();
  return (
    <ol className="grid gap-3" aria-label="Everything that happened">
      {entries.map((e, i) => (
        <li key={i} className="grid grid-cols-[96px_12px_minmax(0,1fr)] items-baseline gap-x-3">
          <span className="text-small text-muted tabular-nums">{relativeTime(e.at, now)}</span>
          <span className="self-center">
            <MarkIcon kind={e.mark} />
          </span>
          <span>
            <b className="font-medium">{e.title}</b> {e.note && <span className="whitespace-pre-line text-muted">{e.note}</span>}{" "}
            {e.result && <span className="text-small text-muted">{e.result}</span>}
            {e.body && (
              <details className="mt-1">
                <summary className="cursor-pointer text-small text-muted">{e.show_label}</summary>
                <p className="mt-2 whitespace-pre-wrap">{e.body}</p>
              </details>
            )}
          </span>
        </li>
      ))}
    </ol>
  );
}

const linkProps = { target: "_blank", rel: "noopener noreferrer", className: "text-small text-muted underline" };

/** Evidence is the signals from the person, the quotes from their site, and the site check. */
export function Evidence({ data }: { data: LeadDetail }) {
  return (
    <>
      {data.signals.length > 0 && (
        <Panel
          title="Signals"
          meta={`${plural(data.signals.length, "signal", "signals")}${data.signal_network ? ` on ${data.signal_network}` : ""}`}
        >
          <ul className="grid gap-4">
            {data.signals.map((s, i) => (
              <li key={i} className="grid gap-1.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="flex flex-wrap gap-1.5">
                    <Pill>{s.label}</Pill>
                    {s.reply_label && <Pill tone={classTone(s.reply_class)}>{s.reply_label}</Pill>}
                  </span>
                  {s.at && <span className="text-small text-muted tabular-nums">{shortDate(s.at)}</span>}
                </div>
                <p className="text-small text-muted">
                  {s.note} · {s.allows}
                </p>
                {s.quote && <q>{s.quote}</q>}
                {s.url && (
                  <a href={s.url} {...linkProps}>
                    {s.url.replace(/^https?:\/\//i, "")}
                  </a>
                )}
              </li>
            ))}
          </ul>
          <p className="mt-4 border-t pt-3 text-small text-muted">
            Quoted word for word{data.signal_network && ` from ${data.signal_network}`}. Every browser action checks
            that a recorded signal allows it.
          </p>
        </Panel>
      )}
      {data.signal_rules.length > 0 && (
        <Panel title="What signals allow" meta="Always checked">
          <ul className="grid gap-3">
            {data.signal_rules.map((r) => (
              <li key={r.kind} className="grid justify-items-start gap-1">
                <Pill>{r.label}</Pill>
                <span className="text-small text-muted">{r.allows}</span>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      <Panel title="Evidence from their site" meta={plural(data.quotes.length, "quote", "quotes")}>
        {data.quotes.length === 0 ? (
          <p className="text-muted">No quotes gathered yet.</p>
        ) : (
          <>
            <ul className="grid gap-4">
              {data.quotes.map((q, i) => (
                <li key={i} className="grid gap-1.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Pill>{q.bears_label}</Pill>
                    {q.safe_url ? (
                      <a href={q.page_url} {...linkProps}>
                        {q.page_label}
                      </a>
                    ) : (
                      <span className="text-small text-muted">{q.page_label}</span>
                    )}
                  </div>
                  <q>{q.quote}</q>
                </li>
              ))}
            </ul>
            <p className="mt-4 border-t pt-3 text-small text-muted">
              Quoted word for word from {data.evidence_from} on{" "}
              {shortDate(data.quotes[data.quotes.length - 1].found_at)}. Never rewritten by the model.
            </p>
          </>
        )}
      </Panel>
      <Panel title="Site check">
        {!data.checked ? (
          <p className="text-muted">Not checked yet.</p>
        ) : data.findings.length === 0 ? (
          <p className="text-muted">No problems found.</p>
        ) : (
          <dl className="grid grid-cols-[150px_minmax(0,1fr)] gap-x-3 gap-y-2">
            {data.findings.map((f, i) => (
              <div key={i} className="contents">
                <dt className="text-muted">{f.label}</dt>
                <dd>{f.detail}</dd>
              </div>
            ))}
          </dl>
        )}
      </Panel>
    </>
  );
}
