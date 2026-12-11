import { useQuery } from "@tanstack/react-query";
import type RFB from "@novnc/novnc";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { joinNames, slotOf, type EnvironmentData } from "./environments";

/**
 * BrowserView is the remote view for signing in by hand: noVNC's client,
 * bundled in the app, on a websocket the service passes to the browser behind
 * the session, adding the browser's view key itself. While the view is open,
 * agents wait.
 */
export function BrowserView() {
  const slot = slotOf(useLocation().pathname);
  const { data, isError } = useQuery({
    queryKey: ["environment", slot],
    queryFn: () => api<EnvironmentData>(`/api/environments/${slot}`),
    enabled: slot !== null,
  });
  if (slot === null || (isError && !data)) {
    return <p role="alert" className="text-negative">There is no browser in this place.</p>;
  }
  if (!data) return null;

  const e = data.environment;
  const networks = joinNames(e.accounts.map((a) => a.label));
  const users = joinNames(e.agents.map((a) => a.name));
  const title = `Sign in${networks ? ` to ${networks}` : ""}`;

  return (
    <>
      <nav aria-label="Breadcrumb" className="mb-2 text-small text-muted">
        <Link to="/browsers" className="hover:underline">
          Browsers
        </Link>{" "}
        /{" "}
        <Link to={`/browsers/${e.slot}`} className="hover:underline">
          {e.name}
        </Link>{" "}
        / {title}
      </nav>
      <div className="mb-6 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-title font-semibold">
            {title} · {e.name}
          </h1>
          <p className="mt-1 text-muted">
            <b className="font-medium text-ink">Agents wait while this view is open, and your password goes only to the site.</b>{" "}
            Outreach passes this browser screen straight through and never sees, logs or stores what you type.
          </p>
        </div>
        <Button asChild variant="primary">
          <Link to={`/browsers/${e.slot}`}>Done</Link>
        </Button>
      </div>

      <section className="min-w-0 rounded-card border bg-surface">
        {e.running ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2 p-4">
              <div className="flex flex-wrap items-center gap-2">
                <Pill tone="warning">You're in the view</Pill>
                {users && (
                  <span className="text-small text-muted">
                    {users} {e.agents.length === 1 ? "waits" : "wait"} until you press Done.
                  </span>
                )}
              </div>
              <span className="text-small text-muted">After signing in below, press Done, then press "I've signed in"</span>
            </div>
            <div className="border-t bg-raised p-4">
              <Screen slot={e.slot} />
            </div>
            <div className="flex flex-wrap items-center gap-3 border-t p-4">
              <span className="grow text-small text-muted">
                Closing this page or pressing Done releases your hold on {e.name} so agents can take turns again.
              </span>
              <Button asChild>
                <Link to={`/browsers/${e.slot}`}>Done, back to {e.name}</Link>
              </Button>
            </div>
          </>
        ) : (
          <p className="p-5 text-muted">This browser is stopped.</p>
        )}
      </section>
    </>
  );
}

/** Screen connects noVNC to the browser's view; leaving the page closes it and releases the hold. */
function Screen({ slot }: { slot: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const [closed, setClosed] = useState(false);
  useEffect(() => {
    let rfb: RFB | null = null;
    let left = false;
    // Loaded with this screen only, so the other screens never carry it.
    import("@novnc/novnc")
      .then(({ default: Client }) => {
        if (left || !ref.current) return;
        const ws = `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/api/environments/${slot}/view/websockify`;
        rfb = new Client(ref.current, ws);
        rfb.scaleViewport = true;
        rfb.addEventListener("disconnect", () => setClosed(true));
      })
      .catch(() => setClosed(true));
    return () => {
      left = true;
      rfb?.disconnect();
    };
  }, [slot]);

  if (closed) return <p className="py-10 text-center text-muted">The view closed. Reload this page to open it again.</p>;
  return (
    <div
      ref={ref}
      aria-label="Live browser screen"
      className="mx-auto h-[min(72vh,800px)] max-w-[1280px] overflow-hidden rounded-card border border-control bg-surface"
    />
  );
}
