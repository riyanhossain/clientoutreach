import type { ReactNode } from "react";
import { NavLink, useLocation } from "react-router";
import { api } from "../../api/client";
import { agentOf, scopePath } from "../../nav";
import type { TestResult } from "./types";

// The pieces the Channels and Connections screens share.

/**
 * useAgent is the agent in the address, only as a valid ID (ag_ and 12
 * base32 characters), so no request path is ever built from anything else.
 */
export const useAgent = () => agentOf(useLocation().pathname);

/** NoAgent stands where the address names no agent. */
export const NoAgent = () => <p className="text-muted">There is no agent at this address.</p>;

/** post sends a POST with body as JSON and reads the answer; a 204 reads as undefined. */
export const post = <T,>(path: string, body?: unknown) =>
  api<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });

/** Result shows what a test, a save or a resume found, in the server's words. */
export function Result({ result }: { result?: TestResult | null }) {
  if (!result?.lines?.length) return null;
  return (
    <div
      role="status"
      className={result.ok ? "text-small text-positive" : "rounded-control bg-pill-negative px-3 py-2 text-pill-negative-ink"}
    >
      {result.lines.map((line, i) => (
        <p key={i}>{line}</p>
      ))}
    </div>
  );
}

/** PageHead is a screen's title, the sentence under it, its buttons, and the tabs between the two screens. */
export function PageHead({ agent, title, sub, actions }: { agent: string; title: string; sub: ReactNode; actions?: ReactNode }) {
  const tab =
    "-mb-px border-b-2 border-transparent pb-2 text-muted hover:text-ink aria-[current=page]:border-ink aria-[current=page]:font-medium aria-[current=page]:text-ink";
  return (
    <header className="mb-5 grid gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-title font-semibold">{title}</h1>
          <p className="mt-1 max-w-[72ch] text-muted">{sub}</p>
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </div>
      <nav aria-label="Channels and connections" className="flex gap-5 border-b">
        <NavLink to={scopePath(agent, "channels")} className={tab}>
          Channels
        </NavLink>
        <NavLink to={scopePath(agent, "connections")} className={tab}>
          Connections
        </NavLink>
      </nav>
    </header>
  );
}

/** Rows is a definition list of label and value, two columns wide. */
export function Rows({ items }: { items: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[132px_minmax(0,1fr)] gap-x-3 gap-y-2.5">
      {items.map(([label, value]) => (
        <div key={label} className="contents">
          <dt className="text-muted">{label}</dt>
          <dd className="min-w-0 tabular-nums">{value}</dd>
        </div>
      ))}
    </dl>
  );
}
