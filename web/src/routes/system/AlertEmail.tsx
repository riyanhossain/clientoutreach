import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";

interface AlertsData {
  alert_email: string;
}

function alertsApi(id: string) {
  return `/api/agents/${encodeURIComponent(id)}/system/alerts`;
}

/** fieldError is the server's message for the address, or a general one. */
function fieldError(error: unknown, fallback: string) {
  if (!error) return undefined;
  return error instanceof ApiError && error.fields.alert_email ? error.fields.alert_email : fallback;
}

/** AlertEmail sets the owner's own address for this agent's alert emails, and sends a test alert. */
export function AlertEmail({ id }: { id: string }) {
  const queryClient = useQueryClient();
  const queryKey = ["agent", id, "system", "alerts"];
  const { data, isPending, error } = useQuery({ queryKey, queryFn: () => api<AlertsData>(alertsApi(id)) });
  const save = useMutation({
    mutationFn: (address: string) =>
      api<AlertsData>(alertsApi(id), { method: "PUT", body: JSON.stringify({ alert_email: address }) }),
    onSuccess: (saved) => {
      queryClient.setQueryData(queryKey, saved);
      test.reset();
    },
  });
  const test = useMutation({
    mutationFn: () => api<{ sent: boolean }>(`${alertsApi(id)}/test`, { method: "POST" }),
  });

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    save.mutate(String(new FormData(event.currentTarget).get("alert_email") ?? "").trim());
  };

  return (
    <Panel title="Email me when something needs me">
      <p className="text-muted">
        When an alert is raised, this agent emails its title to your own address from its own mailbox, at most once an
        hour. While every mailbox is paused it cannot send, so alerts wait on Needs you.
      </p>
      {isPending ? (
        <p role="status" className="mt-4 text-muted">Loading…</p>
      ) : error || !data ? (
        <p role="alert" className="mt-4 text-negative">The alert address could not be loaded.</p>
      ) : (
        <form className="mt-4 grid gap-3" onSubmit={submit} noValidate>
          <Field
            id="alert_email"
            label="Your address"
            type="email"
            autoComplete="email"
            placeholder="you@example.com"
            defaultValue={data.alert_email}
            error={fieldError(save.error, "The address could not be saved.")}
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" variant="primary" disabled={save.isPending}>Save</Button>
            {data.alert_email && (
              <Button type="button" disabled={test.isPending} onClick={() => test.mutate()}>Send a test alert</Button>
            )}
            {save.isSuccess && <span role="status" className="text-small text-muted">Saved.</span>}
          </div>
          {test.data && (
            <p role="status" className="text-small text-muted">
              {test.data.sent
                ? `A test alert went to ${data.alert_email}. It is also on Needs you.`
                : "The test alert is on Needs you. It is emailed when an hour has passed since the last alert email and a mailbox can send."}
            </p>
          )}
          {test.error && (
            <p role="alert" className="text-small text-negative">
              {fieldError(test.error, "The test alert could not be sent. The server's log says why.")}
            </p>
          )}
        </form>
      )}
    </Panel>
  );
}
