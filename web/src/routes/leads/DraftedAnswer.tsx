import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Send, Sparkles } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api } from "../../api/client";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { relativeTime } from "../../lib/format";
import type { LeadDetail } from "./types";

/**
 * DraftedAnswer is the answer waiting in Approvals (design/web-r11/inbox.html), approved here through the
 * Approvals route. writeButton is the screen's own "Write my own", or null when there is nothing to answer.
 */
export function DraftedAnswer({
  answer: a,
  agent,
  writeButton,
}: {
  answer: NonNullable<LeadDetail["answer"]>;
  agent: string;
  writeButton: ReactNode;
}) {
  const queryClient = useQueryClient();
  const approve = useMutation({
    // through the Approvals route (CO-157): approving still passes the safety guard there
    mutationFn: (item: number) => api(`/api/agents/${agent}/approvals/${item}/approve`, { method: "POST" }),
    // the inbox list shows "Answer drafted" from its own query
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: ["lead", agent] }),
        queryClient.invalidateQueries({ queryKey: ["inbox", agent] }),
      ]),
  });
  return (
    <article id="answer" className="overflow-hidden rounded-card border bg-surface">
      <header className="flex flex-wrap items-center gap-2.5 bg-accent-tint px-3.5 py-2.5 text-muted">
        <Pill tone="accent">
          <Sparkles aria-hidden="true" className="size-3.5" strokeWidth={1.75} />
          Drafted for you
        </Pill>
        <span>Waiting for your approval, drafted {relativeTime(a.since, new Date())}</span>
      </header>
      <div className="px-4 py-3.5">
        {a.subject && <p className="mb-1 font-medium">{a.subject}</p>}
        <p className="whitespace-pre-line">{a.body}</p>
        {approve.isError && <p className="mt-2 text-small text-negative">{approve.error.message}</p>}
      </div>
      <footer className="flex flex-wrap items-center justify-end gap-2 border-t border-rule px-3.5 py-3">
        <span className="mr-auto text-small text-muted">Nothing is sent until you approve it.</span>
        {writeButton}
        <Button asChild>
          <Link to={`/agents/${agent}/approvals?item=${a.item_id}`}>Edit or reject in Approvals</Link>
        </Button>
        <Button variant="primary" disabled={approve.isPending} onClick={() => approve.mutate(a.item_id)}>
          <Send aria-hidden="true" />
          Approve and send
        </Button>
      </footer>
    </article>
  );
}
