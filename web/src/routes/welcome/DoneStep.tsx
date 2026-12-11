import { Link } from "react-router";
import { Button } from "../../components/ui/button";
import { scopePath } from "../../nav";
import { Card, Foot } from "./parts";
import { stepPath, type WelcomeAgent } from "./steps";

/** DoneStep is step 5: what the agent still lacks, and the way to its proposed strategy. */
export function DoneStep({ agent }: { agent: WelcomeAgent }) {
  const ready = agent.has_model && agent.has_sender;
  return (
    <Card
      title="Read the proposed strategy"
      desc={
        ready
          ? `${agent.name} is set up and proposing its first strategy from your brief.`
          : `${agent.name} is created. It still needs what is listed below before it can work.`
      }
    >
      <div className="grid max-w-[620px] gap-3">
        {!agent.has_model && (
          <Missing to={stepPath(agent.id, 3)} action="Connect a model">
            No model is connected yet, so it cannot read or write anything.
          </Missing>
        )}
        {!agent.has_sender && (
          <Missing to={stepPath(agent.id, 4)} action="Connect a way to send">
            No way to send is connected yet, so nothing can go out.
          </Missing>
        )}
        <p>
          The planning model reads your brief and profile and proposes who to reach, where to find them, which evidence
          to look for, and the sequence to send. Nothing hunts, drafts or sends until you approve that strategy.
        </p>
        <p>On the Strategy screen you can approve the proposal as it stands, edit any field, or write the strategy yourself in plain words.</p>
        <p className="text-small text-muted">
          Skipped a connection? Without a model yet, the Strategy screen asks you to connect one first so it can write a
          proposal. Without a mailbox yet, you can still review and approve the strategy before connecting a way to send.
        </p>
      </div>
      <Foot>
        <Button asChild variant="ghost">
          <Link to="/">Go to the overview</Link>
        </Button>
        <Button asChild variant="primary">
          <Link to={scopePath(agent.id, "strategy")}>Open its strategy</Link>
        </Button>
      </Foot>
    </Card>
  );
}

function Missing({ to, action, children }: { to: string; action: string; children: string }) {
  return (
    <div role="status" className="flex flex-wrap items-center justify-between gap-3 rounded-control bg-pill-warning px-3 py-2 text-pill-warning-ink">
      <span>{children}</span>
      <Button asChild size="sm">
        <Link to={to}>{action}</Link>
      </Button>
    </div>
  );
}
