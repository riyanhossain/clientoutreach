import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Link } from "react-router";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import type { CampaignDetail } from "./Campaign";

export function Trust({ agent, detail }: { agent: string; detail: CampaignDetail }) {
  const queryClient = useQueryClient();
  const [error, setError] = useState("");
  const trust = useMutation({
    mutationFn: () => api<CampaignDetail>(`/api/agents/${agent}/campaigns/${detail.id}`, { method: "PATCH", body: JSON.stringify({ trust: "review_all" }) }),
    onError: (err) => setError(err instanceof ApiError ? err.fields.trust ?? err.message : "Could not change trust."),
    onSuccess: (saved) => {
      setError("");
      queryClient.setQueryData(["campaign", agent, String(detail.id)], saved);
    },
  });
  const t = detail.trust;
  const trusted = t.level === "trusted";
  return (
    <TrustPanel meta={t.since && `since ${t.since}`}>
      {trusted && !t.send_without_review && (
        <p className="mt-3">Trusted, but every email still waits for you. You can change that in <Link className="underline" to={`/agents/${agent}/settings`}>Settings</Link>.</p>
      )}
      {trusted ? (
        <dl className="mt-4 grid grid-cols-[180px_1fr] gap-2 text-small">
          <dt className="text-muted">Sent on their own</dt><dd className="tabular-nums">{t.sent_alone} sequences</dd>
          <dt className="text-muted">Waited for you</dt><dd className="tabular-nums">{t.waited_for_you}</dd>
          <dt className="text-muted">Spot checks</dt>
          <dd className="tabular-nums">{t.spot_checks > 0 ? <>{t.spot_checks} to look at <Link className="underline" to={`/agents/${agent}/approvals?item=${t.first_spot_check_id}`}>Open</Link></> : "None to look at. One in ten is shown after it was sent."}</dd>
        </dl>
      ) : (
        <div className="mt-4">
          <div className="flex justify-between text-small"><span>Approved in a row without an edit</span><b className="font-medium tabular-nums">{t.streak} of 20</b></div>
          <div className="mt-2 h-2 overflow-hidden rounded-full bg-raised"><i className="block h-full bg-accent" style={{ width: `${Math.min(100, t.streak * 5)}%` }} /></div>
          <p className="mt-2 text-small text-muted">{t.streak_left > 0 ? `${t.streak_left} more` : "This campaign is ready"} and this campaign becomes trusted. An edit or rejection starts the count again.</p>
        </div>
      )}
      {trusted && (
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-rule pt-4">
          <span className="text-small text-muted">It goes back to review all on its own when you edit or reject a spot check, when a mailbox pauses for stop requests, or when you change the sequence or the angles.</span>
          <Button onClick={() => trust.mutate()} disabled={trust.isPending}>Back to review all</Button>
        </div>
      )}
      {error && <p className="mt-2 text-small text-negative">{error}</p>}
    </TrustPanel>
  );
}

/** TrustPanel is the Trust tab's panel; a campaign not yet saved shows it with only the rule. */
export function TrustPanel({ meta, children }: { meta?: ReactNode; children?: ReactNode }) {
  return (
    <Panel title="Trust" icon={ShieldCheck} meta={meta}>
      <p className="-mt-1.5 text-small text-muted">Every campaign starts at review all. After 20 approved sequences in a row, it becomes trusted.</p>
      {children}
    </Panel>
  );
}
