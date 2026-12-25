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
    <header className="mb-5 flex flex-wrap items-start justify-between gap-x-2 gap-y-4 frame:mb-6 frame:gap-4">
      <div className="w-full min-w-0 frame:w-auto frame:flex-1">
        <div className="flex flex-wrap items-center gap-2.5">
          <h1 className="text-title font-semibold">{title}</h1>
          {pills}
        </div>
        {sub && <p className="mt-1 text-muted [&_b]:font-medium [&_b]:text-ink">{sub}</p>}
      </div>
      {/* On a phone the buttons join the header's own rows, so actions hidden there leave no empty row behind. */}
      {actions && <div className="contents frame:flex frame:flex-wrap frame:items-center frame:gap-2">{actions}</div>}
    </header>
  );
}
