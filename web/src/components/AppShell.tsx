import { X } from "lucide-react";
import { useEffect, useState } from "react";
import { Outlet, useLocation } from "react-router";
import { agentOf } from "../nav";
import { Sidebar } from "./Sidebar";
import { TopBar } from "./TopBar";
import { Button } from "./ui/button";

/**
 * AppShell is the frame every signed-in screen sits in: a tinted frame with
 * the sidebar and top bar, and the page on a white sheet. Below 860 px the
 * sidebar folds away behind a menu button and opens as a full-screen sheet.
 */
export function AppShell() {
  const { pathname } = useLocation();
  const agent = agentOf(pathname);
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [pathname]);

  return (
    <div className="grid min-h-svh grid-cols-[minmax(0,1fr)] grid-rows-[var(--topbar-height)_minmax(0,1fr)] frame:grid-cols-[var(--sidebar-width)_minmax(0,1fr)]">
      <aside
        aria-label="Navigation"
        className={`${open ? "fixed" : "hidden"} inset-0 z-20 bg-surface frame:sticky frame:top-0 frame:row-span-2 frame:block frame:h-svh frame:bg-transparent`}
      >
        {open && (
          <Button variant="ghost" size="icon" aria-label="Close menu" onClick={() => setOpen(false)} className="absolute top-3 right-3">
            <X />
          </Button>
        )}
        <Sidebar agent={agent} />
      </aside>
      <TopBar agent={agent} onMenu={() => setOpen(true)} />
      <main className="min-w-0 bg-surface p-4 frame:mr-(--sheet-inset) frame:mb-(--sheet-inset) frame:rounded-sheet frame:border frame:p-6">
        <Outlet />
      </main>
    </div>
  );
}
