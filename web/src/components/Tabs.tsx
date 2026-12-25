import type { LucideIcon } from "lucide-react";
import { Link } from "react-router";

/**
 * A Tab is one tab: a button, or a link when it has a to. count shows in a
 * pill beside its label; icon sits before it; error marks a tab holding a
 * field the screen could not save.
 */
export interface Tab {
  id: string;
  label: string;
  count?: number | string;
  to?: string;
  icon?: LucideIcon;
  error?: boolean;
}

const tab =
  "group -mb-px inline-flex h-10 items-center gap-2 border-b-2 border-transparent px-3 whitespace-nowrap text-muted hover:text-ink aria-selected:border-accent aria-selected:font-medium aria-selected:text-ink";

/** Tabs is a row of tabs with an orange underline on the current one. */
export function Tabs({
  label,
  items,
  current,
  onSelect,
}: {
  label: string;
  items: Tab[];
  current: string;
  onSelect?: (id: string) => void;
}) {
  return (
    <div role="tablist" aria-label={label} className="mb-5 flex gap-1 overflow-x-auto border-b">
      {items.map((t) => {
        const inner = (
          <>
            {t.icon && <t.icon aria-hidden="true" className="size-4" strokeWidth={1.75} />}
            {t.label}
            {t.count != null && (
              <span className="inline-grid h-4.5 min-w-5 place-items-center rounded-full bg-pill-neutral px-1.5 text-label font-semibold text-pill-neutral-ink tabular-nums group-aria-selected:bg-accent-tint group-aria-selected:text-accent">
                {t.count}
              </span>
            )}
            {t.error && (
              <>
                <span aria-hidden="true" className="size-1.5 rounded-full bg-negative" />
                {" "}
                <span className="sr-only">has an error</span>
              </>
            )}
          </>
        );
        const selected = t.id === current;
        return t.to ? (
          <Link key={t.id} role="tab" aria-selected={selected} to={t.to} className={tab}>
            {inner}
          </Link>
        ) : (
          <button key={t.id} type="button" role="tab" aria-selected={selected} onClick={() => onSelect?.(t.id)} className={tab}>
            {inner}
          </button>
        );
      })}
    </div>
  );
}
