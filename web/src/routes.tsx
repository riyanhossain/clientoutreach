import type { RouteObject } from "react-router";
import { AppShell } from "./components/AppShell";
import { AgentOverview } from "./routes/agent-overview/AgentOverview";
import { Agents } from "./routes/agents/Agents";
import { Needs } from "./routes/needs/Needs";
import { Overview } from "./routes/overview/Overview";
import { Setup } from "./routes/setup/Setup";
import { SignIn } from "./routes/sign-in/SignIn";
import { Approvals } from "./routes/approvals/Approvals";

function NotFound() {
  return (
    <>
      <h1 className="text-title font-semibold">Not found</h1>
      <p className="mt-1 text-muted">There is nothing at this address.</p>
    </>
  );
}

/**
 * routes is the app's route list. Shared and append-only: each slice adds its
 * screens to the shell's children, above the "Not found" catch-all, and never
 * reorders or removes another's.
 */
export const routes: RouteObject[] = [
  { path: "/sign-in", element: <SignIn /> },
  { path: "/setup", element: <Setup /> },
  {
    element: <AppShell />,
    children: [
      { path: "agents/:agent/approvals", element: <Approvals /> },
      { index: true, element: <Overview /> },
      { path: "needs", element: <Needs /> },
      { path: "agents", element: <Agents /> },
      { path: "agents/:id", element: <AgentOverview /> },
      { path: "*", element: <NotFound /> },
    ],
  },
];
