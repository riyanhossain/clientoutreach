import { useQuery } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { Link, useLocation, useParams } from "react-router";
import { api } from "../../api/client";
import { Meter } from "../../components/Meter";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { DoneStep } from "./DoneStep";
import { JobStep } from "./JobStep";
import { MailboxStep } from "./MailboxStep";
import { ModelStep } from "./ModelStep";
import { Card, Foot } from "./parts";
import { doneCount, stepParam, stepPath, type WelcomeView } from "./steps";

/**
 * Welcome is the first run, five skippable steps: the rules, the job, a
 * model, a way to send and the strategy. Without an agent in the address it
 * sets up a new one; with one, it finishes that agent's setup.
 */
export function Welcome() {
  const agent = agentOf(useLocation().pathname);
  const step = stepParam(useParams().step);
  const q = useQuery({
    queryKey: ["welcome", agent, step],
    queryFn: () => api<WelcomeView>(`/api/welcome/${step}${agent ? `?agent=${agent}` : ""}`),
  });
  const v = q.data;
  if (q.isError) return <p role="alert">The setup could not be read. {q.error.message}</p>;
  if (!v) return <p className="text-muted">Loading the setup…</p>;

  return (
    <>
      <div className="mb-6">
        <h1 className="text-title font-semibold">{v.title}</h1>
        <p className="mt-1 text-muted">About ten minutes in all. Any step can be skipped and finished later.</p>
      </div>
      <div className="grid items-start gap-6 xl:grid-cols-[300px_minmax(0,1fr)] xl:gap-8">
        <div className="grid gap-6">
          <Meter label="Setup" value={doneCount(v.steps)} max={v.steps.length} caption={`${doneCount(v.steps)} of ${v.steps.length} done`} />
          <ol aria-label="Steps" className="grid gap-0.5">
            {v.steps.map((s) => (
              <li key={s.n}>
                <Link
                  to={stepPath(agent, s.n)}
                  aria-current={s.now ? "step" : undefined}
                  className="flex items-center gap-2.5 rounded-control px-2 py-1.5 text-muted hover:bg-active hover:text-ink aria-[current=step]:bg-active aria-[current=step]:font-medium aria-[current=step]:text-ink"
                >
                  <span className="grid size-5 shrink-0 place-items-center rounded-full border border-control text-small tabular-nums">
                    {s.done ? <Check aria-label="Done" className="size-3" /> : s.n}
                  </span>
                  {s.title}
                </Link>
              </li>
            ))}
          </ol>
          {v.step !== 1 && <Rules rules={v.rules} />}
        </div>
        <StepPanel v={v} agent={agent} />
      </div>
    </>
  );
}

function Rules({ rules }: { rules: string[] }) {
  return (
    <section aria-labelledby="rules-h" className="grid gap-3 rounded-card border bg-surface p-5">
      <h2 id="rules-h" className="font-semibold">
        Always on, in every agent
      </h2>
      <ul className="grid gap-2.5">
        {rules.map((r) => (
          <li key={r} className="flex gap-2 text-muted">
            <Check aria-hidden className="mt-1 size-3.5 shrink-0" />
            <span>{r}</span>
          </li>
        ))}
      </ul>
      <p className="text-small text-muted">You answer for what your agents send. These rules can't be switched off.</p>
    </section>
  );
}

function StepPanel({ v, agent }: { v: WelcomeView; agent: string | null }) {
  // The server answers which step this is: steps 3 to 5 need an agent, and a created agent's job is done.
  switch (v.step) {
    case 1:
      return (
        <Card title="The rules every agent follows" desc="An agent finds people who may need what you offer, writes to them in your name and reads their replies. You decide what goes out.">
          <ul className="grid max-w-[620px] gap-3">
            {v.rules.map((r) => (
              <li key={r} className="flex gap-2">
                <Check aria-hidden className="mt-1 size-3.5 shrink-0 text-muted" />
                <span>{r}</span>
              </li>
            ))}
          </ul>
          <p className="text-small text-muted">You answer for what your agents send. These rules can't be switched off.</p>
          <Foot>
            <span />
            <Button asChild variant="primary">
              <Link to={stepPath(agent, v.next)}>Continue</Link>
            </Button>
          </Foot>
        </Card>
      );
    case 2:
      return <JobStep v={v} />;
    case 3:
      return v.agent && <ModelStep v={v} agent={v.agent} />;
    case 4:
      return v.agent && <MailboxStep v={v} agent={v.agent} />;
    default:
      return v.agent && <DoneStep agent={v.agent} />;
  }
}
