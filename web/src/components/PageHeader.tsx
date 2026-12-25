import type { ReactNode } from "react";

/**
 * PageHeader is a screen's title with its status pills beside it, a
 * one-line explanation under it, and the screen's buttons on the right.
 */
export function PageHeader({
  title,
  pills,
  sub,
  actions,
}: {
  title: ReactNode;
  pills?: ReactNode;
  sub?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="mb-5 flex flex-wrap items-start justify-between gap-4 frame:mb-6">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2.5">
          <h1 className="text-title font-semibold">{title}</h1>
          {pills}
        </div>
        {sub && <p className="mt-1 text-muted [&_b]:font-medium [&_b]:text-ink">{sub}</p>}
      </div>
      {actions && <div className="flex w-full flex-wrap items-center gap-2 frame:w-auto">{actions}</div>}
    </header>
  );
}
