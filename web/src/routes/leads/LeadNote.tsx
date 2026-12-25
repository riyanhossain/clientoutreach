import { useMutation, useQueryClient } from "@tanstack/react-query";
import { NotebookPen } from "lucide-react";
import { useState } from "react";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";
import { count } from "../../lib/format";

// The server's limit, in characters (architecture-r10 §9.2); the server decides.
const maxNote = 2000;

/** LeadNote keeps the owner's own note on the lead, shown on its timeline as "You noted". */
export function LeadNote({ leadID, agent }: { leadID: number; agent: string }) {
  const queryClient = useQueryClient();
  const [text, setText] = useState("");
  const save = useMutation({
    mutationFn: (note: string) =>
      api(`/api/agents/${agent}/leads/${leadID}/notes`, { method: "POST", body: JSON.stringify({ text: note }) }),
    onSuccess: () => {
      setText("");
      return queryClient.invalidateQueries({ queryKey: ["lead", agent] });
    },
  });
  const err = save.error instanceof ApiError ? save.error.fields.text : undefined;
  return (
    <Panel title="Note" icon={NotebookPen}>
      <form
        className="grid gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate(text);
        }}
      >
        <Label htmlFor="lead-note">Add a note</Label>
        <textarea
          id="lead-note"
          rows={4}
          value={text}
          onChange={(e) => setText(e.target.value)}
          aria-invalid={err ? true : undefined}
          aria-describedby="lead-note-left"
          className="w-full rounded-control border border-control bg-surface p-3"
        />
        <span id="lead-note-left" className="text-small text-muted tabular-nums">
          {/* characters, not UTF-16 units, as the server counts */}
          {count(maxNote - Array.from(text).length)} characters left
        </span>
        {err && (
          <p role="alert" className="text-small text-negative">
            {err}
          </p>
        )}
        <Button type="submit" disabled={save.isPending}>
          Save note
        </Button>
      </form>
      <p className="mt-2 text-small text-muted">A note is kept for good. It can't be changed or removed.</p>
    </Panel>
  );
}
