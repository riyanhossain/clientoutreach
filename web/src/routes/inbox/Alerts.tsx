import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bell } from "lucide-react";
import { Link } from "react-router";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { relativeTime } from "../../lib/format";

interface Alert {
  id: number;
  kind: string;
  title: string;
  body: string;
  at: string;
  read: boolean;
  leadId: number;
}

/** Alerts is the agent's unread alerts, newest first, each marked read by the owner; nothing when none is unread. */
export function Alerts({ agent }: { agent: string }) {
  const queryClient = useQueryClient();
  const { data } = useQuery({
    queryKey: ["alerts", agent],
    queryFn: () => api<{ alerts: Alert[] }>(`/api/agents/${agent}/alerts`),
  });
  const markRead = useMutation({
    mutationFn: (id: number) => api(`/api/agents/${agent}/alerts/${id}/read`, { method: "POST" }),
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: ["alerts", agent] }),
        queryClient.invalidateQueries({ queryKey: ["needs"] }),
      ]),
  });
  const unread = data?.alerts.filter((a) => !a.read) ?? [];
  if (unread.length === 0) return null;
  const now = new Date();

  return (
    <Panel title="Alerts" icon={Bell} meta={`${unread.length} unread`} className="mb-4">
      <ul className="divide-y divide-rule">
        {unread.map((a) => (
          <li key={a.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
            <div className="min-w-0 flex-1 basis-70">
              <h3 className="font-medium">{a.title}</h3>
              {a.body && <p className="whitespace-pre-line text-muted">{a.body}</p>}
              {a.leadId > 0 && (
                <Link to={`/agents/${agent}/leads/${a.leadId}`} className="text-small text-accent">
                  Open the lead
                </Link>
              )}
            </div>
            <span className="text-small text-muted tabular-nums">{relativeTime(a.at, now)}</span>
            <Button size="sm" disabled={markRead.isPending} onClick={() => markRead.mutate(a.id)}>
              Mark read
            </Button>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
