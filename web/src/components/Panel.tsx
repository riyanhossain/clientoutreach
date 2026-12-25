import { cn } from "cn";
import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

/** Panel is a white card on the sheet, with an optional title, an orange icon beside it, and a quiet note on the right. */
export function Panel({
  title,
  icon: Icon,
  meta,
  className,
  children,
}: {
  title?: ReactNode;
  icon?: LucideIcon;
  meta?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={cn("min-w-0 rounded-card border bg-surface p-5", className)}>
      {title && (
        <header className="mb-3.5 flex items-center gap-2.5">
          {Icon && <Icon aria-hidden="true" className="size-4 flex-none text-accent" strokeWidth={1.75} />}
          <h2 className="text-section font-semibold">{title}</h2>
          {meta && <span className="ml-auto text-small text-faint">{meta}</span>}
        </header>
      )}
      {children}
    </section>
  );
}
