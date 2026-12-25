import { cn } from "cn";
import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

/**
 * Rows is a list of keys and values split by light rules, with an optional
 * icon by each key. Stacked puts each value under its key, for narrow panes.
 */
export function Rows({ items, stacked }: { items: [string, ReactNode, LucideIcon?][]; stacked?: boolean }) {
  return (
    <dl className="grid">
      {items.map(([label, value, Icon]) => (
        <div
          key={label}
          className={cn(
            "flex min-w-0 border-t border-rule py-2.75 first:border-t-0 first:pt-0.5",
            stacked ? "flex-col gap-0.5" : "items-center justify-between gap-4",
          )}
        >
          <dt className="flex flex-none items-center gap-2.5 text-muted">
            {Icon && <Icon aria-hidden="true" className="size-4 text-faint" strokeWidth={1.75} />}
            {label}
          </dt>
          <dd className={cn("min-w-0 font-medium tabular-nums wrap-anywhere", !stacked && "text-right")}>{value}</dd>
        </div>
      ))}
    </dl>
  );
}
