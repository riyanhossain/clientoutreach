import type { ReactNode } from "react";

/** Empty stands where a list or chart has nothing yet, and says so plainly. */
export function Empty({ children }: { children: ReactNode }) {
  return (
    <div className="col-span-full grid min-h-24 w-full place-items-center rounded-control border border-dashed border-control p-4 text-center text-muted">
      {children}
    </div>
  );
}
