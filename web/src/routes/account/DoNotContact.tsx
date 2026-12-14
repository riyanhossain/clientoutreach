import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { api, ApiError } from "../../api/client";
import { FormError } from "../../components/AuthCard";
import { Button } from "../../components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "../../components/ui/dialog";
import { count } from "../../lib/format";

interface ImportResult {
  added: number;
  skipped: number;
  invalid: number;
}

const entriesOf = (n: number) => `${count(n)} ${n === 1 ? "entry" : "entries"}`;

/** AddToDoNotContact adds the owner's own addresses and domains to the shared list, after a dialog that says entries are permanent. */
export function AddToDoNotContact() {
  const [entries, setEntries] = useState("");
  const [open, setOpen] = useState(false);
  const add = useMutation({
    mutationFn: () => api<ImportResult>("/api/suppressions", { method: "POST", body: JSON.stringify({ entries, confirm: true }) }),
    onSuccess: () => setEntries(""),
    onSettled: () => setOpen(false),
  });
  // Counted only to word the dialog: the server decides what is valid.
  const lines = entries.split("\n").filter((line) => line.trim() !== "").length;
  const fields = add.error instanceof ApiError ? add.error.fields : {};

  return (
    <form
      className="mt-5 grid gap-4 border-t pt-5"
      onSubmit={(event) => {
        event.preventDefault();
        add.reset();
        setOpen(true);
      }}
    >
      <div className="grid gap-1.5 text-small">
        <label htmlFor="do-not-contact-entries" className="font-medium">One email address or domain per line</label>
        <textarea
          id="do-not-contact-entries"
          rows={6}
          value={entries}
          aria-describedby="do-not-contact-hint"
          onChange={(event) => setEntries(event.target.value)}
          className="w-full rounded-control border border-control bg-surface p-3 text-body text-ink"
        />
        <span id="do-not-contact-hint" className="text-muted">A domain covers every address at it. Up to 1,000 lines at a time.</span>
      </div>
      {add.isError && <FormError>{fields.entries ?? fields.confirm ?? "The entries could not be added. Try again."}</FormError>}
      {add.data && (
        <p className="text-small text-positive" role="status">
          {count(add.data.added)} added, {count(add.data.skipped)} already on the list, {count(add.data.invalid)} not an email
          address or domain.
        </p>
      )}
      <div>
        <Button type="submit" disabled={lines === 0}>Add to the do-not-contact list</Button>
      </div>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogTitle>Add {entriesOf(lines)} to the do-not-contact list?</DialogTitle>
          <DialogDescription>No agent will ever write to them. Entries are permanent: nobody can remove one.</DialogDescription>
          <DialogFooter>
            <Button variant="ghost" onClick={() => setOpen(false)}>Cancel</Button>
            <Button variant="primary" disabled={add.isPending} onClick={() => add.mutate()}>Add {entriesOf(lines)}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </form>
  );
}
