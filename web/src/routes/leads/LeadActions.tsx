import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, ApiError } from "../../api/client";
import { FormError } from "../../components/AuthCard";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "../../components/ui/dialog";
import { Label } from "../../components/ui/label";
import type { LeadDetail } from "./types";

/** StopContact asks before it puts the lead on the do-not-contact list for good, naming who and which address. */
export function StopContact({ data, agent }: { data: LeadDetail; agent: string }) {
  const [open, setOpen] = useState(false);
  const queryClient = useQueryClient();
  const stop = useMutation({
    mutationFn: () => api(`/api/agents/${agent}/leads/${data.lead.id}/stop`, { method: "POST" }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["lead", agent] });
      setOpen(false);
    },
  });
  const emails = data.contacts.filter((c) => c.label === "Email").map((c) => c.value);
  return (
    <>
      <Button onClick={() => setOpen(true)}>Stop contact</Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogTitle>Stop all contact with {data.lead.name}?</DialogTitle>
          <DialogDescription>
            {emails.length > 0 ? emails.join(", ") : "This lead"} goes on the do-not-contact list for every agent,
            and every planned email is cancelled. This can't be undone.
          </DialogDescription>
          {stop.isError && <FormError>{stop.error.message}</FormError>}
          <DialogFooter>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              Keep in contact
            </Button>
            <Button variant="primary" disabled={stop.isPending} onClick={() => stop.mutate()}>
              Stop contact
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

/** WriteMyOwn is the owner's own answer: it replaces the drafted one, or answers the last email, and waits in Approvals. */
export function WriteMyOwn({
  data,
  agent,
  start,
  onClose,
}: {
  data: LeadDetail;
  agent: string;
  start: { subject: string; body: string };
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const send = useMutation({
    mutationFn: (body: { subject: string; body: string }) =>
      api<{ item_id: number }>(`/api/agents/${agent}/leads/${data.lead.id}/reply`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["lead", agent] }),
  });
  const fields = send.error instanceof ApiError ? send.error.fields : {};

  if (send.data) {
    return (
      <p role="status" className="rounded-card border p-4">
        Your answer is waiting for your approval.{" "}
        <Link to={`/agents/${agent}/approvals?item=${send.data.item_id}`} className="underline">
          Open it in Approvals
        </Link>
      </p>
    );
  }
  return (
    <form
      aria-label="Your own answer"
      noValidate
      className="grid gap-3 rounded-card border p-4"
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        send.mutate({ subject: String(f.get("subject")), body: String(f.get("body")) });
      }}
    >
      <Field id="subject" label="Subject" defaultValue={start.subject} autoComplete="off" error={fields.subject} />
      <div className="grid gap-2">
        <Label htmlFor="body">Your answer</Label>
        <textarea
          id="body"
          name="body"
          rows={8}
          defaultValue={start.body}
          aria-invalid={fields.body ? true : undefined}
          className="w-full rounded-control border border-control bg-surface p-3"
        />
        {fields.body && <p className="text-small text-negative">{fields.body}</p>}
      </div>
      {send.isError && !fields.subject && !fields.body && <FormError>{send.error.message}</FormError>}
      <p className="text-small text-muted">
        {data.answer ? "It takes the drafted answer's place. " : ""}Nothing is sent until you approve it in Approvals.
      </p>
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" disabled={send.isPending}>
          Queue for approval
        </Button>
      </div>
    </form>
  );
}
