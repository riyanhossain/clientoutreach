import { cn } from "cn";
import { Sparkles } from "lucide-react";
import { Link } from "react-router";
import { Empty } from "../../components/Empty";
import { Pill } from "../../components/Pill";
import { relativeTime } from "../../lib/format";
import { classTone } from "../leads/format";
import { initials, type InboxPage, type Reply } from "./reply";

/**
 * Replies is the inbox's first pane: the class chips with their counts, then each reply, waiting ones first as
 * the server orders them, the chosen one filled.
 */
export function Replies({
  data,
  current,
  chosen,
  onClass,
  onChoose,
  onPick,
  className,
}: {
  data: InboxPage;
  current: string;
  chosen: Reply | undefined;
  onClass: (cls: string) => void;
  onChoose: (id: number) => string;
  onPick: () => void;
  className?: string;
}) {
  const chips = [{ class: "", label: "All", count: data.total }, ...data.classes];
  const now = new Date();
  return (
    <section aria-label="Replies" className={cn("min-w-0 rounded-card border bg-surface pb-2", className)}>
      <header className="flex items-center gap-2 px-4 pt-3.5">
        <h2 className="text-section font-semibold">Replies</h2>
        <span className="rounded-md bg-raised px-1.5 text-label font-medium tabular-nums">{data.total}</span>
        <span className="ml-auto text-small text-muted">Waiting first</span>
      </header>
      <div role="group" aria-label="Class" className="mb-2 flex flex-wrap gap-1.5 border-b border-rule px-4 py-3">
        {chips.map((c) => (
          <button
            key={c.class}
            type="button"
            aria-pressed={c.class === current}
            onClick={() => onClass(c.class)}
            className="inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 whitespace-nowrap text-muted aria-pressed:border-transparent aria-pressed:bg-active aria-pressed:font-medium aria-pressed:text-ink"
          >
            {c.label} <span className="tabular-nums">{c.count}</span>
          </button>
        ))}
      </div>
      {data.replies.length === 0 ? (
        <div className="px-4 py-2">
          <Empty>No replies of this class.</Empty>
        </div>
      ) : (
        <ul>
          {data.replies.map((r) => (
            <li key={r.id}>
              <Link
                to={onChoose(r.id)}
                onClick={onPick}
                aria-current={r.id === chosen?.id ? "true" : undefined}
                className="mx-2 mb-1 grid grid-cols-[32px_minmax(0,1fr)_auto] gap-x-2.5 gap-y-0.5 rounded-control px-2 py-2.5 hover:bg-raised aria-[current]:bg-active"
              >
                <span
                  aria-hidden="true"
                  className="row-span-3 grid size-8 place-items-center rounded-full bg-avatar text-label font-semibold text-avatar-ink"
                >
                  {initials(r.lead)}
                </span>
                <span className="truncate font-semibold">{r.lead}</span>
                <span className="text-small text-muted tabular-nums">{relativeTime(r.at, now)}</span>
                <span className="col-span-2 line-clamp-2 text-muted">{r.summary}</span>
                <span className="col-span-2 mt-1 flex flex-wrap gap-1.5">
                  <Pill tone={classTone(r.class)}>{r.class_label}</Pill>
                  {r.item_id > 0 && (
                    <Pill tone="accent">
                      <Sparkles aria-hidden="true" className="size-3.5" strokeWidth={1.75} />
                      Answer drafted
                    </Pill>
                  )}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
