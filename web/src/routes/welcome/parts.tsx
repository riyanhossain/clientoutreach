import type { ReactNode } from "react";
import { Link } from "react-router";
import { Button } from "../../components/ui/button";
import { stepPath, type WelcomeView } from "./steps";

// The pieces every step's panel shares.

/** Card is one step's panel: its title, what it is for, and its form. */
export function Card({ title, desc, children }: { title: string; desc: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby="step-h" className="grid min-w-0 gap-5 rounded-card border bg-surface p-5">
      <header>
        <h2 id="step-h" className="text-section font-semibold">
          {title}
        </h2>
        <p className="mt-1 max-w-[72ch] text-muted">{desc}</p>
      </header>
      {children}
    </section>
  );
}

/** Foot holds a step's Back link on the left and its other actions on the right. */
export function Foot({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">{children}</div>;
}

/** StepLinks are Back and, unless skip is false, Skip for now; next 0 means there is no step to skip to. */
export function StepLinks({ v, agent, skip = true, children }: {
  v: WelcomeView;
  agent: string | null;
  skip?: boolean;
  children: ReactNode;
}) {
  return (
    <Foot>
      {v.back > 0 ? (
        <Button asChild variant="ghost">
          <Link to={stepPath(agent, v.back)}>Back</Link>
        </Button>
      ) : (
        <span />
      )}
      <span className="flex flex-wrap gap-2">
        {skip && v.next > 0 && (
          <Button asChild>
            <Link to={stepPath(agent, v.next)}>Skip for now</Link>
          </Button>
        )}
        {children}
      </span>
    </Foot>
  );
}
