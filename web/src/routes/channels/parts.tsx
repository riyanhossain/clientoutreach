import { KeyRound, Plug } from "lucide-react";
import { useLocation } from "react-router";
import { api } from "../../api/client";
import { Tabs } from "../../components/Tabs";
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

/** ScreenTabs are the links between the Channels and Connections screens. */
export function ScreenTabs({ agent, current }: { agent: string; current: "channels" | "connections" }) {
  return (
    <Tabs
      label="Channels and connections"
      current={current}
      items={[
        { id: "channels", label: "Channels", to: scopePath(agent, "channels"), icon: Plug },
        { id: "connections", label: "Connections", to: scopePath(agent, "connections"), icon: KeyRound },
      ]}
    />
  );
}
