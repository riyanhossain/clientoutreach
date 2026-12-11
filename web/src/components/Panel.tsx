import { cn } from "cn";
import type { ReactNode } from "react";

/** Panel is a white card on the sheet, with an optional title and a quiet note beside it. */
export function Panel({
  title,
  meta,
  className,
  children,
}: {
  title?: ReactNode;
  meta?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={cn("min-w-0 rounded-card border bg-surface p-5", className)}>
      {title && (
        <header className="mb-4 flex items-center justify-between gap-3">
          <h2 className="text-section font-semibold">{title}</h2>
          {meta && <span className="text-small text-faint">{meta}</span>}
        </header>
      )}
      {children}
    </section>
  );
}
