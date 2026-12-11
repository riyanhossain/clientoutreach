import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, ApiError } from "../../api/client";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { approveLabel, type Item, sequenceLine, tabDate } from "./items";
import { Aside } from "./Aside";
import { Context, RejectRow, SnoozeMenu } from "./Context";
import { Email } from "./Email";

type Decision = { action: "approve" } | { action: "reject"; pick?: string; note?: string } | { action: "snooze"; for: string };

/** Detail is one item: the drafts as tabs with what they answer, the evidence beside them, and the decisions. */
export function Detail({ agent, id, next }: { agent: string; id: number; next: string }) {
  const qc = useQueryClient();
  const key = ["approval", agent, id];
  const item = useQuery({ queryKey: key, queryFn: () => api<Item>(`/api/agents/${agent}/approvals/${id}`) });
  const [tab, setTab] = useState(0);
  const [editing, setEditing] = useState(false);
  const [saved, setSaved] = useState<number | null>(null);
  const [rejecting, setRejecting] = useState(false);

  const decide = useMutation({
    mutationFn: ({ action, ...body }: Decision) =>
      api<{ text: string }>(`/api/agents/${agent}/approvals/${id}/${action}`, {
        method: "POST",
        body: action === "approve" ? undefined : JSON.stringify(body),
      }),
    onSettled: () => qc.invalidateQueries({ queryKey: ["approvals", agent] }),
  });
  const v = item.data;
  const m = v?.messages[Math.min(tab, (v?.messages.length ?? 1) - 1)];
  const edit = useMutation({
    mutationFn: (body: { subject: string; body: string }) =>
      api<Item>(`/api/agents/${agent}/messages/${m?.id}`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: (it) => {
      qc.setQueryData(key, it);
      setSaved(m?.id ?? null);
      setEditing(false);
    },
  });
  const err = decide.error instanceof ApiError ? decide.error : null;

  if (item.isError) return <p role="alert" className="p-6">This item could not be read. {item.error.message}</p>;
  if (!v || !m) return <p className="p-6 text-muted">Loading…</p>;
  if (decide.data || err?.code === "already_decided") {
    return (
      <div className="grid justify-items-start gap-3 p-6">
        <p role="status">{decide.data?.text ?? err?.message}</p>
        <Button asChild size="sm">
          <Link to={next}>Next item</Link>
        </Button>
      </div>
    );
  }

  const sub = [v.place, v.campaign && `Campaign ${v.campaign}${v.variant ? `, angle “${v.variant}”` : ""}`]
    .filter(Boolean)
    .join(" · ");
  return (
    <article aria-labelledby="item-h" className="min-w-0 px-0 py-0 frame:px-6 frame:pt-5 frame:pb-6">
      <div className="mb-5 flex flex-wrap items-start justify-between gap-4 border-b pb-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 id="item-h" className="text-[18px] leading-6 font-semibold">
              {v.name}
            </h2>
            {v.social && <Pill>{v.social.action_badge}</Pill>}
            {v.social?.reply_class && <Pill tone={v.social.reply_tone}>{v.social.reply_class}</Pill>}
          </div>
          <p className="mt-0.5 text-muted">{sub}</p>
        </div>
        {v.pending && (
          <div className="grid justify-items-start gap-2 frame:justify-items-end">
            <div className="flex flex-wrap gap-2">
              <Button variant="ghost" className="text-negative" onClick={() => setRejecting(!rejecting)}>
                Reject
              </Button>
              {v.kind !== "spot" && <SnoozeMenu onSnooze={(length) => decide.mutate({ action: "snooze", for: length })} />}
              <Button disabled={m.read_only || m.locked} onClick={() => setEditing(!editing)}>
                Edit
              </Button>
              <Button
                variant="primary"
                disabled={v.blocked || decide.isPending}
                title={v.blocked ? "Fix the problems first" : undefined}
                onClick={() => decide.mutate({ action: "approve" })}
              >
                {approveLabel(v)}
              </Button>
            </div>
            {v.kind === "sequence" && (
              <p className="max-w-[440px] text-small text-muted frame:text-right">{sequenceLine(v)}</p>
            )}
          </div>
        )}
      </div>
      {err && err.code !== "already_decided" && (
        <p role="alert" className="mb-4 text-negative">
          {err.fields.reason ?? err.fields.for ?? err.message}
        </p>
      )}
      {rejecting && <RejectRow picks={v.reject_picks} onReject={(pick, note) => decide.mutate({ action: "reject", pick, note })} />}

      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 min-[1181px]:grid-cols-[minmax(0,1fr)_300px]">
        <div className="grid min-w-0 gap-4">
          <Context v={v} />
          {v.messages.length > 1 && (
            <div role="tablist" aria-label="Emails in this sequence" className="flex gap-5 overflow-x-auto border-b">
              {v.messages.map((msg, i) => (
                <button
                  key={msg.id}
                  aria-selected={i === tab}
                  role="tab"
                  onClick={() => {
                    setTab(i);
                    setEditing(false);
                  }}
                  className="relative py-2 whitespace-nowrap text-muted aria-selected:font-medium aria-selected:text-ink aria-selected:after:absolute aria-selected:after:inset-x-[-4px] aria-selected:after:bottom-[-1px] aria-selected:after:h-0.5 aria-selected:after:bg-ink"
                >
                  Email {i + 1}
                  <span className="ml-1 font-normal text-muted tabular-nums">{tabDate(msg)}</span>
                </button>
              ))}
            </div>
          )}
          <Email
            key={`${m.id}-${editing}`}
            m={m}
            to={v.to}
            editing={editing}
            saving={edit.isPending}
            saved={saved === m.id}
            error={edit.error?.message}
            onSave={(b) => edit.mutate(b)}
            onCancel={() => setEditing(false)}
          />
        </div>
        <Aside agent={agent} v={v} />
      </div>
    </article>
  );
}
