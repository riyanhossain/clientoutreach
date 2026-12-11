import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../../api/client";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";
import { money } from "../../lib/format";
import { post, Result } from "../channels/parts";
import type { TestResult } from "../channels/types";
import { failure, SecretField, Select, text } from "../connections/parts";
import type { ConnectionsView } from "../connections/types";
import { Card, StepLinks } from "./parts";
import { modelOf, modelsFor, stepPath, type WelcomeAgent, type WelcomeView } from "./steps";

/** ModelStep is step 3: the provider, its key and a model for each job, tested before they are kept. */
export function ModelStep({ v, agent }: { v: WelcomeView; agent: WelcomeAgent }) {
  const base = `/api/agents/${agent.id}`;
  const conn = useQuery({ queryKey: ["agents", agent.id, "connections"], queryFn: () => api<ConnectionsView>(`${base}/connections`) });
  const settings = useQuery({
    queryKey: ["agent", agent.id, "settings"],
    queryFn: () => api<{ llm_models: Record<string, string> }>(`${base}/settings`),
  });
  if (conn.isError || settings.isError) return <p role="alert">The model's settings could not be read.</p>;
  if (!conn.data || !settings.data) return <p className="text-muted">Loading the model's settings…</p>;
  return <ModelForm v={v} agent={agent} model={conn.data.model} models={settings.data.llm_models} />;
}

function ModelForm({ v, agent, model, models }: {
  v: WelcomeView;
  agent: WelcomeAgent;
  model: ConnectionsView["model"];
  models: Record<string, string>;
}) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [provider, setProvider] = useState<string>(model.provider);
  const base = `/api/agents/${agent.id}`;
  const send = useMutation({
    // The models are chosen first, because the test asks each model in use one question.
    mutationFn: async ({ body, test }: { body: { models: Record<string, string>; model: unknown }; test: boolean }) => {
      await api(`${base}/settings`, { method: "PATCH", body: JSON.stringify({ llm_models: body.models }) });
      return post<TestResult>(`${base}/connections/model${test ? "/test" : ""}`, body.model);
    },
    onSuccess: async (r, { test }) => {
      await qc.invalidateQueries({ queryKey: ["agents", agent.id] });
      await qc.invalidateQueries({ queryKey: ["agent", agent.id, "settings"] });
      if (r.ok && !test) {
        await qc.invalidateQueries({ queryKey: ["welcome", agent.id] });
        navigate(stepPath(agent.id, v.next));
      }
    },
  });

  return (
    <Card
      title="Connect a model"
      desc="The model plans the strategy, scores leads and writes drafts for this agent. You pay the provider directly, and the agent stops for the day when its budget is spent."
    >
      <form
        className="grid max-w-[620px] gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const test = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
          const typed = v.model_jobs.map((_, i) => text(f, `model-${i}`));
          send.mutate({
            body: { models: modelsFor(v.model_jobs, typed), model: { provider, base_url: text(f, "base_url"), key: text(f, "key") } },
            test,
          });
        }}
      >
        <div className="grid gap-2">
          <Label htmlFor="provider">Provider</Label>
          <Select id="provider" value={provider} onChange={(e) => setProvider(e.target.value)}>
            <option value="openrouter">OpenRouter</option>
            <option value="other">Another provider, at the address below</option>
          </Select>
          <span className="text-small text-muted">
            Any provider that speaks the same interface works, including a model running on this server, which costs nothing.
          </span>
        </div>
        {provider === "other" && (
          <Field id="base_url" label="Address" className="font-mono" spellCheck={false} defaultValue={model.base_url}
            placeholder="http://localhost:11434/v1" required />
        )}
        <SecretField id="key" label="Key" noun="Key" state={model.key} placeholder="Paste your key" />
        <span className="-mt-2 text-small text-muted">Stored on this server, inside this agent only. It is never shown again, not even to you.</span>
        <div className="grid gap-4 md:grid-cols-2">
          {v.model_jobs.map((job, i) => (
            <div key={job.label} className="grid content-start gap-2">
              <Field id={`model-${i}`} label={job.label} className="font-mono" spellCheck={false} required
                defaultValue={modelOf(job, models)} placeholder="provider/model-name" />
              <span className="text-small text-muted">{job.note}</span>
            </div>
          ))}
        </div>
        <div className="grid gap-1">
          <span className="font-medium">Daily budget for this agent</span>
          <span className="tabular-nums">{money(agent.budget_micros / 1e6)}</span>
          <span className="text-small text-muted">Set when you described the job; change it under Settings.</span>
        </div>
        <Result result={send.isError ? failure : send.data} />
        <StepLinks v={v} agent={agent.id}>
          <Button type="submit" value="test" disabled={send.isPending}>
            Test
          </Button>
          <Button type="submit" value="save" variant="primary" disabled={send.isPending}>
            Continue
          </Button>
        </StepLinks>
      </form>
    </Card>
  );
}
