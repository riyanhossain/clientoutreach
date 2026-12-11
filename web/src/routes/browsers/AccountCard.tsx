import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api } from "../../api/client";
import { Meter } from "../../components/Meter";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import {
  accountState,
  actionsToday,
  clockOf,
  fullCapDate,
  stopReasonDetail,
  stopReasonShort,
  turnOf,
  when,
  type Account,
  type Environment,
} from "./environments";

const actions = [
  ["comment", "Comments"],
  ["connect", "Connection requests"],
  ["message", "Messages"],
] as const;

/**
 * AccountCard is one network's account in a browser, and its moves: Signed
 * out, then Reading only when "I've signed in" passes, then Live when the
 * owner presses Go live, and Stopped on any check or warning.
 */
export function AccountCard({
  env,
  account: a,
  now,
  onDone,
}: {
  env: Environment;
  account: Account;
  now: Date;
  onDone: (notice: string) => void;
}) {
  const client = useQueryClient();
  const base = `/api/environments/${env.slot}/accounts/${encodeURIComponent(a.network)}`;
  const check = useMutation({
    mutationFn: () => api<{ signed_in: boolean }>(`${base}/check`, { method: "POST" }),
    onSuccess: ({ signed_in }) =>
      onDone(
        signed_in
          ? `Sign-in confirmed. ${a.label} is in Reading only.`
          : `${a.label} does not look signed in yet. Open Sign in, wait for the home feed, press Done, then try again.`,
      ),
    onError: () => onDone("Checking the sign-in did not work. The service's log says why."),
    onSettled: () => client.invalidateQueries(),
  });
  const live = useMutation({
    mutationFn: () => api(`${base}/live`, { method: "POST" }),
    onSuccess: () => onDone(`${a.label} is live. The ${a.ramp_days}-day ramp starts at 2 actions a day.`),
    onError: () => onDone("Going live did not work. The account must be in Reading only first."),
    onSettled: () => client.invalidateQueries(),
  });
  const state = accountState(a);
  const turn = turnOf(env);
  const today = actionsToday(env);

  return (
    <Panel>
      <header className="mb-4 flex flex-wrap items-center gap-2">
        <h2 className="text-section font-semibold">{a.label}</h2>
        <Pill tone={state.tone}>{state.label}</Pill>
        {env.agents.length > 1 && <span className="text-small text-muted">Shared by {env.agents.length} agents</span>}
        <span className="grow" />
        {env.running && (
          <Button asChild size="sm">
            <Link to={`/browsers/${env.slot}/view`}>Sign in</Link>
          </Button>
        )}
        <Button size="sm" disabled={check.isPending} onClick={() => check.mutate()}>
          I've signed in
        </Button>
        {a.state === "read_only" && (
          <Button size="sm" disabled={live.isPending} onClick={() => live.mutate()}>
            Go live
          </Button>
        )}
      </header>

      {a.state === "stopped" && (
        <div className="mb-4 grid gap-2 rounded-control border border-negative/40 p-3">
          <p className="font-medium">
            What happened: {a.label} {stopReasonShort(a.stop_reason)}
            {a.stopped_at ? ` at ${clockOf(a.stopped_at)}` : ""}.
          </p>
          <p className="text-muted">{stopReasonDetail(a.label, a.stop_reason)}</p>
          <ol className="list-decimal pl-5 text-muted">
            <li>Press Sign in to open the browser view, and sign in to {a.label} yourself, or complete any check it asks for.</li>
            <li>
              Come back here and press I've signed in. Outreach checks the session in a fresh tab and returns the account to
              Reading only; pressing Go live again is then a separate choice.
            </li>
          </ol>
        </div>
      )}
      {a.state === "signed_out" && (
        <p className="mb-4 text-muted">
          Neither reading nor sending runs yet. Open Sign in, sign in to {a.label} yourself in the browser view, then press I've
          signed in.
        </p>
      )}
      {a.state === "read_only" && (
        <p className="mb-4 text-muted">
          Agents may search posts and read the inbox so you can inspect what they find first, while comments, connection
          requests and messages stay off until you press Go live.
        </p>
      )}

      <dl className="grid gap-x-6 gap-y-2 tabular-nums sm:grid-cols-[auto_minmax(0,1fr)]">
        <dt className="text-muted">State</dt>
        <dd>
          {a.state === "live" ? `Live since ${when(a.live_at, now)}` : state.label}
          {a.state === "stopped" && a.stopped_at && ` · stopped ${when(a.stopped_at, now)}`}
        </dd>
        <dt className="text-muted">Sign-in checked</dt>
        <dd>{when(a.signed_in_at, now)}</dd>
        <dt className="text-muted">Terms accepted</dt>
        <dd>{when(a.terms_accepted_at, now)}</dd>
        <dt className="text-muted">Turn right now</dt>
        <dd>
          {turn.label} <span className="text-muted">· {turn.note}</span>
        </dd>
      </dl>

      {a.state === "live" && (
        <div className="mt-5 grid gap-4">
          <h3 className="font-medium">Today's actions</h3>
          {actions.map(([key, label]) => (
            <div key={key} className="grid gap-1">
              <Meter label={label} value={today.used[key]} max={a.caps[key]} />
              <div className="text-small text-muted">
                {today.by[key] && `${today.by[key]} · `}
                {a.ramp_day <= a.ramp_days
                  ? `Ramp day ${a.ramp_day} of ${a.ramp_days} · starts at 2, reaches ${a.full_caps[key]} a day on ${fullCapDate(a)}`
                  : `Full cap · ${a.full_caps[key]} a day`}
              </div>
            </div>
          ))}
        </div>
      )}
      <p className="mt-4 text-small text-muted">
        Daily read limits: up to {a.read_limits.search} post searches and {a.read_limits.inbox} inbox checks. From the inbox,
        each agent receives only people it holds in the contact register; your personal conversations stay unread by agents.
      </p>
    </Panel>
  );
}
