import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api, ApiError } from "../../api/client";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";
import { money } from "../../lib/format";
import { AreaField } from "../strategy/Block";
import { Card, StepLinks } from "./parts";
import { stepPath, type Start, type WelcomeView } from "./steps";

const radioCard =
  "flex cursor-pointer flex-col gap-1 rounded-card border border-control p-3 has-checked:border-accent has-focus-visible:outline-2 has-focus-visible:outline-accent";

/** JobStep is step 2: a starting point, then the job in the owner's words. Saving it creates the agent. */
export function JobStep({ v }: { v: WelcomeView }) {
  const starts = useQuery({ queryKey: ["starts"], queryFn: () => api<{ starts: Start[] }>("/api/starts") });
  const list = starts.data?.starts;
  if (starts.isError) return <p role="alert">The starting points could not be read. {starts.error.message}</p>;
  if (!list) return <p className="text-muted">Loading the starting points…</p>;
  return <JobForm v={v} starts={list} />;
}

function JobForm({ v, starts }: { v: WelcomeView; starts: Start[] }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const nothing = starts.find((s) => s.id === "nothing") ?? starts[0];
  const [start, setStart] = useState(nothing);
  const [goal, setGoal] = useState(nothing.goal || "book_calls");
  const [budget, setBudget] = useState(money(nothing.budget_micros / 1e6));
  const [answers, setAnswers] = useState<string[]>([]);
  const create = useMutation({
    mutationFn: (body: unknown) => api<{ id: string }>("/api/welcome/2", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: async (a) => {
      await qc.invalidateQueries({ queryKey: ["agents"] });
      navigate(stepPath(a.id, 3));
    },
  });
  const errors = create.error instanceof ApiError ? create.error.fields : {};
  const choose = (s: Start) => {
    setStart(s);
    setGoal(s.goal || "book_calls");
    setBudget(money(s.budget_micros / 1e6));
  };

  return (
    <Card title="Describe the job" desc="Choose a starting point, then say in your own words what the agent offers and to whom.">
      <form
        className="grid gap-6"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const text = (name: string) => String(f.get(name) ?? "");
          create.mutate({
            start: start.id, name: text("name"), goal, answers: start.questions.map((_, i) => answers[i] ?? ""),
            identity_name: text("identity_name"), business_name: text("business_name"),
            business_address: text("business_address"), booking_url: text("booking_url"), budget,
            countries: f.getAll("countries").map(String),
          });
        }}
      >
        <fieldset className="grid gap-3 md:grid-cols-3">
          <legend className="mb-1 font-medium">Start from</legend>
          {starts.map((s) => (
            <label key={s.id} className={radioCard}>
              <input type="radio" name="start" className="sr-only" checked={s.id === start.id} onChange={() => choose(s)} />
              <b className="font-medium">{s.title}</b>
              <span className="text-small text-muted">{s.description}</span>
            </label>
          ))}
        </fieldset>
        <div className="grid gap-4">
          <Field id="name" label="Name" placeholder="Clients for the pet clinic" error={errors.name} />
          <fieldset className="grid gap-3 md:grid-cols-3">
            <legend className="mb-1 font-medium">Goal</legend>
            {v.goals.map((g) => (
              <label key={g.value} className={radioCard}>
                <input type="radio" name="goal" className="sr-only" checked={goal === g.value} onChange={() => setGoal(g.value)} />
                <b className="font-medium">{g.label}</b>
                <span className="text-small text-muted">{g.note}</span>
              </label>
            ))}
            {errors.goal && <p className="text-small text-negative md:col-span-3">{errors.goal}</p>}
          </fieldset>
        </div>
        <div className="grid gap-4">
          <p className="text-muted">
            The brief, in your own words. The agent builds its strategy from this and may state nothing that is not here
            or on the lead's own site.
          </p>
          {start.questions.map((q, i) => (
            <AreaField key={`${start.id}-${q}`} id={`answer-${i}`} label={q} value={answers[i] ?? ""}
              error={i === 0 ? errors.answers : undefined}
              onChange={(a) => setAnswers((all) => Object.assign([...all], { [i]: a }))} />
          ))}
        </div>
        <div className="grid gap-4 md:grid-cols-2">
          <Field id="identity_name" label="Speaks as" error={errors.identity} />
          <Field id="business_name" label="Business" />
          <Field id="business_address" label="Business address" />
          <Field id="booking_url" label="Booking or signup link" spellCheck={false} />
        </div>
        <div className="grid items-start gap-4 md:grid-cols-2">
          <Field id="budget" label="Daily model budget" inputMode="decimal" className="tabular-nums" value={budget}
            onChange={(e) => setBudget(e.target.value)} error={errors.budget} />
          <div className="grid gap-2">
            <Label htmlFor="countries">Countries</Label>
            <select id="countries" name="countries" multiple size={6}
              defaultValue={v.countries.filter((c) => c.chosen).map((c) => c.code)}
              aria-invalid={errors.countries ? true : undefined}
              className="w-full rounded-control border border-control bg-surface px-2 py-1 text-ink">
              {v.countries.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.name}
                </option>
              ))}
            </select>
            {errors.countries && <p className="text-small text-negative">{errors.countries}</p>}
          </div>
        </div>
        {create.isError && !(create.error instanceof ApiError && create.error.status === 422) && (
          <p role="alert" className="text-negative">The agent could not be created. {create.error.message}</p>
        )}
        <StepLinks v={v} agent={null} skip={false}>
          <Button type="submit" variant="primary" disabled={create.isPending}>
            Create the agent
          </Button>
        </StepLinks>
      </form>
    </Card>
  );
}
