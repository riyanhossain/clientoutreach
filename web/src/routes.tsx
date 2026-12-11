import type { RouteObject } from "react-router";
import { AppShell } from "./components/AppShell";
import { AgentOverview } from "./routes/agent-overview/AgentOverview";
import { Agents } from "./routes/agents/Agents";
import { Needs } from "./routes/needs/Needs";
import { Overview } from "./routes/overview/Overview";
import { Channels } from "./routes/channels/Channels";
import { Connections } from "./routes/connections/Connections";
import { Costs } from "./routes/costs/Costs";
import { System } from "./routes/system/System";
import { Countries } from "./routes/settings/Countries";
import { Profile } from "./routes/settings/Profile";
import { Settings } from "./routes/settings/Settings";
import { Setup } from "./routes/setup/Setup";
import { SignIn } from "./routes/sign-in/SignIn";
import { Approvals } from "./routes/approvals/Approvals";
import { Inbox } from "./routes/inbox/Inbox";
import { Lead } from "./routes/leads/Lead";
import { Leads } from "./routes/leads/Leads";
import { Campaigns } from "./routes/campaigns/Campaigns";
import { Campaign } from "./routes/campaigns/Campaign";
import { Posts } from "./routes/posts/Posts";
import { Brief } from "./routes/brief/Brief";
import { Strategy } from "./routes/strategy/Strategy";
import { StrategyEdit } from "./routes/strategy/StrategyEdit";
import { StrategyVersion } from "./routes/strategy/StrategyVersion";
import { Browsers } from "./routes/browsers/Browsers";
import { Browser } from "./routes/browsers/Browser";
import { BrowserView } from "./routes/browsers/BrowserView";
import { Experiments } from "./routes/experiments/Experiments";
import { Quality } from "./routes/quality/Quality";
import { Suggestions } from "./routes/suggestions/Suggestions";
import { Publishing } from "./routes/publishing/Publishing";
import { Resources } from "./routes/resources/Resources";
import { Account } from "./routes/account/Account";
import { Welcome } from "./routes/welcome/Welcome";
import { NewAgent } from "./routes/new-agent/NewAgent";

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
      { path: "/agents/:agent/inbox", element: <Inbox /> },
      { path: "/agents/:agent/leads", element: <Leads /> },
      { path: "/agents/:agent/leads/:lead", element: <Lead /> },
      { path: "agents/:id/campaigns", element: <Campaigns /> },
      { path: "agents/:id/campaigns/:cid", element: <Campaign /> },
      { path: "agents/:agent/posts", element: <Posts /> },
      { path: "agents/:agent/channels", element: <Channels /> },
      { path: "agents/:agent/connections", element: <Connections /> },
      { path: "agents/:agent/brief", element: <Brief /> },
      { path: "agents/:agent/strategy", element: <Strategy /> },
      { path: "agents/:agent/strategy/:sid", element: <StrategyVersion /> },
      { path: "agents/:agent/strategy/:sid/edit", element: <StrategyEdit /> },
      { path: "browsers", element: <Browsers /> },
      { path: "browsers/:slot", element: <Browser /> },
      { path: "browsers/:slot/view", element: <BrowserView /> },
      { path: "agents/:agent/experiments", element: <Experiments /> },
      { path: "agents/:agent/quality", element: <Quality /> },
      { path: "agents/:agent/suggestions", element: <Suggestions /> },
      { path: "agents/:agent/costs", element: <Costs /> },
      { path: "agents/:agent/system", element: <System /> },
      { path: "agents/:agent/settings", element: <Settings /> },
      { path: "agents/:agent/settings/profile", element: <Profile /> },
      { path: "agents/:agent/settings/countries", element: <Countries /> },
      { path: "publishing", element: <Publishing /> },
      { path: "resources", element: <Resources /> },
      { path: "account", element: <Account /> },
      { path: "welcome/:step", element: <Welcome /> },
      { path: "agents/:agent/welcome/:step", element: <Welcome /> },
      { path: "new-agent", element: <NewAgent /> },
      { path: "*", element: <NotFound /> },
    ],
  },
];
