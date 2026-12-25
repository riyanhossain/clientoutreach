// The first run's data (GET /api/welcome/{step}, GET /api/starts) and the
// little logic the screens need on top of it.

export interface WelcomeAgent {
  id: string;
  name: string;
  has_model: boolean;
  has_sender: boolean;
  budget_micros: number;
}

export interface WelcomeStep {
  n: number;
  title: string;
  done: boolean;
  now: boolean;
}

export interface ModelJob {
  label: string;
  note: string;
  tasks: string[];
}

export interface Way {
  way: string;
  title: string;
  note: string;
  needs: string;
  on_connections: boolean;
}

export interface WelcomeView {
  title: string;
  step: number;
  agent: WelcomeAgent | null;
  steps: WelcomeStep[];
  rules: string[];
  back: number;
  next: number;
  goals: { value: string; label: string; note: string }[];
  countries: { code: string; name: string; chosen: boolean }[];
  model_jobs: ModelJob[];
  ways: Way[];
}

export interface Start {
  id: string;
  title: string;
  description: string;
  goal: string;
  budget_micros: number;
  questions: string[];
  hint: string;
}

/** stepPath is the address of step n of the first run, for agent once it exists. */
export function stepPath(agent: string | null, n: number): string {
  return agent ? `/agents/${agent}/welcome/${n}` : `/welcome/${n}`;
}

/** stepParam is the step from the address as a whole number; anything else is 0, the first step to do. */
export function stepParam(raw: string | undefined): number {
  return raw && /^\d{1,2}$/.test(raw) ? Number(raw) : 0;
}

/** doneCount is how many steps are done. */
export const doneCount = (steps: WelcomeStep[]) => steps.filter((s) => s.done).length;

/** stepMark is how the list shows a step: its check once the server marks it done, and current while it is the step shown. */
export const stepMark = (s: WelcomeStep) => ({ check: s.done, current: s.now ? ("step" as const) : undefined });

/** modelsFor gives every task of each job the model typed for that job, in the settings' llm_models shape. */
export function modelsFor(jobs: ModelJob[], models: string[]): Record<string, string> {
  const out: Record<string, string> = {};
  jobs.forEach((job, i) => {
    for (const task of job.tasks) out[task] = models[i]?.trim() ?? "";
  });
  return out;
}

/** modelOf is the model the settings give job's first task, to fill its field in. */
export const modelOf = (job: ModelJob, models: Record<string, string> | undefined) => models?.[job.tasks[0]] ?? "";
