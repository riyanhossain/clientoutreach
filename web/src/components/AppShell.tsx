import { useEffect, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { agentOf } from "../nav";
import { Sidebar } from "./Sidebar";
import { TopBar } from "./TopBar";

/**
 * AppShell is the frame every signed-in screen sits in: one white sheet on
 * the ground, holding the sidebar, then the top bar over the page. The
 * sidebar collapses to icons until the page is reloaded. Below 861 px the
 * sheet fills the screen and the sidebar is a drawer over a scrim, closed by
 * the scrim, by Escape and by moving to another page.
 */
export function AppShell() {
  const { pathname } = useLocation();
  const agent = agentOf(pathname);
  const [open, setOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open]);
  // the drawer always opens at full width, whatever the wide sidebar was left as
  const narrow = collapsed && !open;

  return (
    <div className="min-h-svh frame:p-(--sheet-inset)">
      <div className="flex min-h-svh bg-surface frame:min-h-[calc(100svh-2*var(--sheet-inset))] frame:overflow-clip frame:rounded-sheet frame:border">
        {open && (
          <button
            type="button"
            aria-label="Close menu"
            onClick={() => setOpen(false)}
            className="fixed inset-0 z-20 bg-scrim frame:hidden"
          />
        )}
        <aside
          aria-label="Navigation"
          className={`${open ? "fixed inset-y-0 left-0 z-30 w-72" : "hidden"} flex-none bg-surface frame:static frame:block frame:border-r ${narrow ? "frame:w-(--sidebar-collapsed-width)" : "frame:w-(--sidebar-width)"}`}
        >
          {/* one viewport tall, less the ground around the sheet and the sheet's two 1px borders */}
          <div className="h-full frame:sticky frame:top-(--sheet-inset) frame:h-[calc(100svh-2*var(--sheet-inset)-2px)]">
            <Sidebar agent={agent} collapsed={narrow} />
          </div>
        </aside>
        <div className="flex min-w-0 flex-1 flex-col">
          <TopBar
            agent={agent}
            menuOpen={open}
            collapsed={collapsed}
            onMenu={() => setOpen(true)}
            onToggle={() => setCollapsed((c) => !c)}
          />
          <main className="min-w-0 flex-1 px-4 pt-5 pb-8 frame:px-8 frame:pt-7 frame:pb-10">
            <Outlet />
          </main>
        </div>
      </div>
    </div>
  );
}
