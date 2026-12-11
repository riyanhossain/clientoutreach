import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation } from "react-router";
import { useState, type FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "../../components/ui/dialog";
import { agentOf } from "../../nav";
import { capLabel, taskLabels, weekdays, type SettingsData } from "./types";

function agentApi(id: string, page = "settings") {
  return `/api/agents/${encodeURIComponent(id)}/${page}`;
}

function FormError({ error }: { error: unknown }) {
  if (!error) return null;
  const message =
    error instanceof ApiError
      ? Object.values(error.fields).join(" ") || "Settings could not be saved."
      : "Settings could not be saved.";
  return <p role="alert" className="text-small text-negative">{message}</p>;
}

/** Settings edits this agent's sending hours, caps, ramp and model preferences. */
export function Settings() {
  const id = agentOf(useLocation().pathname) ?? "";
  const queryClient = useQueryClient();
  const queryKey = ["agent", id, "settings"];
  const { data, isPending, error } = useQuery({
    queryKey,
    queryFn: () => api<SettingsData>(agentApi(id)),
  });
  const save = useMutation({
    mutationFn: (body: object) => api(agentApi(id), { method: "PATCH", body: JSON.stringify(body) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });

  if (isPending) return <p role="status" className="text-muted">Loading settings…</p>;
  if (error || !data) return <p role="alert" className="text-negative">Settings could not be loaded.</p>;

  const submit = (event: FormEvent<HTMLFormElement>, body: object) => {
    event.preventDefault();
    save.mutate(body);
  };

  return (
    <div className="grid gap-5">
      <header>
        <h1 className="text-title font-semibold">Sending</h1>
        <p className="mt-1 text-muted">
          Sends between {String(data.working_hours.start_hour).padStart(2, "0")}:00 and{" "}
          {String(data.working_hours.end_hour).padStart(2, "0")}:00.{" "}
          {data.send_without_review ? "Replies and untrusted sequences wait for you." : "Every email waits for you in Approvals."}
        </p>
      </header>
      <SettingsTabs id={id} current="settings" />
      <FormError error={save.error} />
      <section className="grid gap-3 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
        <div>
          <h2 className="text-section font-semibold">Working hours</h2>
          <p className="mt-1 text-muted">The agent only sends inside these hours, spread through the day with uneven gaps. Hunting, checking and drafting run at any time.</p>
        </div>
        <Panel>
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              const form = new FormData(event.currentTarget);
              submit(event, {
                working_hours: {
                  timezone: String(form.get("timezone")),
                  start_hour: Number(form.get("start_hour")),
                  end_hour: Number(form.get("end_hour")),
                  weekdays: form.getAll("weekday").map(Number),
                },
              });
            }}
          >
            <div className="grid gap-4 sm:grid-cols-3">
              <Field id="timezone" label="Timezone" defaultValue={data.working_hours.timezone} required />
              <Field id="start_hour" label="From" type="number" min="0" max="23" defaultValue={data.working_hours.start_hour} required />
              <Field id="end_hour" label="Until" type="number" min="1" max="24" defaultValue={data.working_hours.end_hour} required />
            </div>
            <fieldset className="grid gap-2">
              <legend className="font-medium">Days</legend>
              <div className="flex flex-wrap gap-2">
                {weekdays.map((day) => (
                  <label key={day.value} className="flex min-h-9 items-center gap-2 rounded-control border px-3">
                    <input type="checkbox" name="weekday" value={day.value} defaultChecked={data.working_hours.weekdays.includes(day.value)} />
                    {day.label}
                  </label>
                ))}
              </div>
            </fieldset>
            <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save working hours</Button></div>
          </form>
        </Panel>
      </section>
      <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
        <div>
          <h2 className="text-section font-semibold">Daily caps</h2>
          <p className="mt-1 text-muted">New contacts start low and rise slowly. The ramp, mailbox and server limits continue to apply.</p>
        </div>
        <Panel>
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              const form = new FormData(event.currentTarget);
              submit(event, {
                caps: data.caps.map((cap) => ({
                  ...cap,
                  per_day: Number(form.get(`${cap.channel}/${cap.action}`)),
                })),
                email_ramp: {
                  start_per_day: Number(form.get("ramp_start")),
                  end_per_day: Number(form.get("ramp_end")),
                  days: Number(form.get("ramp_days")),
                },
              });
            }}
          >
            <div className="grid gap-4 sm:grid-cols-2 frame:grid-cols-3">
              {data.caps.map((cap) => (
                <Field
                  key={`${cap.channel}/${cap.action}`}
                  id={`${cap.channel}/${cap.action}`}
                  label={capLabel(cap)}
                  type="number"
                  min="0"
                  defaultValue={cap.per_day}
                  required
                />
              ))}
            </div>
            <div className="grid gap-4 sm:grid-cols-3">
              <Field id="ramp_start" label="Ramp starts at" type="number" min="0" defaultValue={data.email_ramp.start_per_day} required />
              <Field id="ramp_end" label="Ramp ends at" type="number" min="0" defaultValue={data.email_ramp.end_per_day} required />
              <Field id="ramp_days" label="Over this many days" type="number" min="0" defaultValue={data.email_ramp.days} required />
            </div>
            <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save caps and ramp</Button></div>
          </form>
        </Panel>
      </section>
      <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
        <div>
          <h2 className="text-section font-semibold">The model</h2>
          <p className="mt-1 text-muted">A cheap model sorts and scores; a stronger one writes anything a lead will read. When the daily budget is spent, drafting waits until tomorrow.</p>
        </div>
        <Panel>
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              const form = new FormData(event.currentTarget);
              const models = Object.fromEntries(Object.keys(taskLabels).map((task) => [task, String(form.get(`model.${task}`) ?? "")]));
              submit(event, {
                llm_daily_budget_micros: Math.round(Number(form.get("budget")) * 1_000_000),
                follow_up_not_now_days: Number(form.get("follow_up_days")),
                llm_models: models,
              });
            }}
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="budget" label="Daily budget ($)" type="number" min="0" step="0.01" defaultValue={(data.llm_daily_budget_micros / 1_000_000).toFixed(2)} required />
              <Field id="follow_up_days" label="After “not now”, remind me in (days)" type="number" min="0" defaultValue={data.follow_up_not_now_days} required />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              {Object.entries(taskLabels).map(([task, label]) => (
                <Field key={task} id={`model.${task}`} label={label} defaultValue={data.llm_models[task] ?? ""} placeholder="provider/model" />
              ))}
            </div>
            <div className="flex justify-end"><Button type="submit" disabled={save.isPending}>Save model settings</Button></div>
          </form>
        </Panel>
      </section>
      <Review data={data} saving={save.isPending} onSave={(on) => save.mutate({ send_without_review: on })} />
      <p className="text-small text-muted">
        Model keys and mailbox passwords are set under Connections. The dashboard never shows them again.
      </p>
    </div>
  );
}

/** Review is the one switch that lets trusted campaigns send without the owner. Turning it on asks first, naming the campaigns that start at once; turning it off saves at once. */
function Review({ data, saving, onSave }: { data: SettingsData; saving: boolean; onSave: (on: boolean) => void }) {
  const [asking, setAsking] = useState(false);
  const starting = data.will_start;
  return (
    <section className="grid gap-3 border-t border-border pt-5 frame:grid-cols-[minmax(220px,340px)_minmax(0,1fr)] frame:gap-8">
      <div>
        <h2 className="text-section font-semibold">Approval</h2>
        <p className="mt-1 text-muted">Who presses send. Your caps, working hours and do-not-contact list hold either way.</p>
      </div>
      <Panel>
        <div className="flex items-start gap-3">
          <input
            id="send_without_review"
            type="checkbox"
            role="switch"
            aria-describedby="send_without_review_help"
            checked={data.send_without_review}
            disabled={saving}
            onChange={() => (data.send_without_review ? onSave(false) : setAsking(true))}
            className="relative mt-0.5 h-5 w-8 shrink-0 cursor-pointer appearance-none rounded-full bg-control transition-colors after:absolute after:top-0.5 after:left-0.5 after:size-4 after:rounded-full after:bg-surface after:transition-transform after:content-[''] checked:bg-ink checked:after:translate-x-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-default disabled:opacity-60"
          />
          <div>
            <label htmlFor="send_without_review" className="font-medium">Send without my review</label>
            <p id="send_without_review_help" className="mt-1 text-muted">
              Off: every email waits for you in Approvals. On: once a campaign has had 20 sequences in a row approved without an edit, its emails go out without waiting for you. Replies always wait for you.
            </p>
          </div>
        </div>
      </Panel>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent>
          <DialogTitle>Send without your review?</DialogTitle>
          <DialogDescription>
            {starting.length > 0
              ? `${starting.length === 1 ? "This campaign has" : "These campaigns have"} already earned trust, so ${starting.length === 1 ? "its" : "their"} emails start going out without waiting for you at once.`
              : "No campaign has earned trust yet, so nothing goes out without you at once."}{" "}
            Replies always wait for you.
          </DialogDescription>
          {starting.length > 0 && (
            <ul className="list-disc pl-5">
              {starting.map((c) => <li key={c.id}>{c.name}</li>)}
            </ul>
          )}
          <DialogFooter>
            <Button variant="ghost" onClick={() => setAsking(false)}>Keep reviewing</Button>
            <Button onClick={() => { setAsking(false); onSave(true); }}>Turn on</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}

export function SettingsTabs({ id, current }: { id: string; current: "settings" | "profile" | "countries" }) {
  const tabs = [
    { key: "settings", label: "Sending", path: "" },
    { key: "connections", label: "Connections", path: "/connections" },
    { key: "profile", label: "Your profile", path: "/profile" },
    { key: "countries", label: "Countries", path: "/countries" },
  ];
  return (
    <nav aria-label="Settings areas" className="flex gap-5 overflow-x-auto border-b border-border">
      {tabs.map((tab) => (
        <Link
          key={tab.key}
          to={`/agents/${encodeURIComponent(id)}/settings${tab.path}`}
          aria-current={current === tab.key ? "page" : undefined}
          className="shrink-0 border-b-2 border-transparent pb-2 text-muted aria-[current=page]:border-ink aria-[current=page]:text-ink"
        >
          {tab.label}
        </Link>
      ))}
    </nav>
  );
}
