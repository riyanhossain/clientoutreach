import type { RouteObject } from "react-router";
import { AppShell } from "./components/AppShell";
import { Setup } from "./routes/setup/Setup";
import { SignIn } from "./routes/sign-in/SignIn";
import { Campaigns } from "./routes/campaigns/Campaigns";
import { Campaign } from "./routes/campaigns/Campaign";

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
      { path: "agents/:id/campaigns", element: <Campaigns /> },
      { path: "agents/:id/campaigns/:cid", element: <Campaign /> },
      { path: "*", element: <NotFound /> },
    ],
  },
];
