import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";
import { api, ApiError } from "../../api/client";
import { FormError } from "../../components/AuthCard";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "../../components/ui/dialog";
import { Label } from "../../components/ui/label";
import { canDelete, goals, type Agent } from "./agent";

/** useChange sends one change to the API and refetches every screen's data once it is made. */
function useChange<T>(send: (body: T) => Promise<unknown>, done: () => void) {
  const client = useQueryClient();
  const change = useMutation({
    mutationFn: send,
    onSuccess: async () => {
      await client.invalidateQueries();
      done();
    },
  });
  const err = change.error instanceof ApiError ? change.error : null;
  return { change, fields: err?.fields ?? {}, failed: change.isError && !err?.fields };
}

function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  onSubmit,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: ReactNode;
  onSubmit: (e: FormEvent<HTMLFormElement>) => void;
  children: ReactNode;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <form noValidate onSubmit={onSubmit} className="grid gap-4">
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
          {children}
        </form>
      </DialogContent>
    </Dialog>
  );
}

const failedNote = <FormError>Something went wrong. The service's log says what.</FormError>;

/** CreateDialog adds an agent with a name and a goal; the full first run is its own screen (CO-168). */
export function CreateDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { change, fields, failed } = useChange(
    (body: { name: string; goal: string }) => api("/api/agents", { method: "POST", body: JSON.stringify(body) }),
    () => onOpenChange(false),
  );
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New agent"
      description="It starts at once, with its own leads, mailboxes, budget and keys."
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        change.mutate({ name: String(f.get("name")), goal: String(f.get("goal")) });
      }}
    >
      <Field id="name" label="Name" placeholder="Web clients, Austin" autoComplete="off" error={fields.name} />
      <div className="grid gap-2">
        <Label htmlFor="goal">Goal</Label>
        <select
          id="goal"
          name="goal"
          defaultValue="book_calls"
          className="h-8 rounded-control border border-control bg-surface px-2"
          aria-invalid={fields.goal ? true : undefined}
        >
          {Object.entries(goals).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
        {fields.goal && <p className="text-small text-negative">{fields.goal}</p>}
      </div>
      {failed && failedNote}
      <DialogFooter>
        <Button type="submit" variant="primary" disabled={change.isPending}>
          Create the agent
        </Button>
      </DialogFooter>
    </FormDialog>
  );
}

/** RenameDialog changes an agent's name, which need not be unique. */
export function RenameDialog({ agent, onClose }: { agent: Agent | null; onClose: () => void }) {
  const { change, fields, failed } = useChange(
    (name: string) => api(`/api/agents/${agent?.id}`, { method: "PATCH", body: JSON.stringify({ name }) }),
    onClose,
  );
  return (
    <FormDialog
      open={agent !== null}
      onOpenChange={(o) => !o && onClose()}
      title="Rename the agent"
      description="The name is only your label; the agent's ID stays the same."
      onSubmit={(e) => {
        e.preventDefault();
        change.mutate(String(new FormData(e.currentTarget).get("name")));
      }}
    >
      <Field id="name" label="Name" defaultValue={agent?.name} autoComplete="off" error={fields.name} />
      {failed && failedNote}
      <DialogFooter>
        <Button type="submit" variant="primary" disabled={change.isPending}>
          Save the name
        </Button>
      </DialogFooter>
    </FormDialog>
  );
}

/** DeleteDialog asks for the agent's name typed exactly before the agent and its data go. */
export function DeleteDialog({ agent, onClose }: { agent: Agent | null; onClose: () => void }) {
  const [typed, setTyped] = useState("");
  const close = () => {
    setTyped("");
    onClose();
  };
  const { change, fields, failed } = useChange(
    (confirm_name: string) =>
      api(`/api/agents/${agent?.id}`, { method: "DELETE", body: JSON.stringify({ confirm_name }) }),
    close,
  );
  const name = agent?.name ?? "";
  return (
    <FormDialog
      open={agent !== null}
      onOpenChange={(o) => !o && close()}
      title={`Delete ${name}?`}
      description={
        <>
          This stops the agent and removes its data: its leads, messages, settings and keys. Its entries in the shared
          do-not-contact lists stay. Type <b className="font-medium text-ink">{name}</b> to confirm.
        </>
      }
      onSubmit={(e) => {
        e.preventDefault();
        change.mutate(typed);
      }}
    >
      <Field
        id="confirm_name"
        label="Agent name"
        autoComplete="off"
        value={typed}
        onChange={(e) => setTyped(e.target.value)}
        error={fields.confirm_name}
      />
      {failed && failedNote}
      <DialogFooter>
        <Button type="submit" variant="primary" disabled={!canDelete(typed, name) || change.isPending}>
          Delete the agent
        </Button>
      </DialogFooter>
    </FormDialog>
  );
}
