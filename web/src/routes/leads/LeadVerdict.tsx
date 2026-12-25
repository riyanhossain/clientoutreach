import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { shortDate } from "./format";

/** VerdictFields are the lead's newest verdict and whether a first email may go to it (GET /api/agents/{id}/leads/{lid}). */
export interface VerdictFields {
  verification: {
    verdict: "verified" | "unsure" | "reject";
    decided_by: "agent" | "owner";
    reason: string;
    checked_at: string;
    sources: { title: string; url: string }[];
  } | null;
  contact: { contactable: boolean; reason: string; sentence: string };
}

const pills = {
  verified: { tone: "positive", label: "Verified" },
  unsure: { tone: "warning", label: "To check" },
  reject: { tone: "negative", label: "Rejected" },
} as const;

/** Verification is the lead's verdict, its reason and the pages it relied on, and the owner's decision on an unsure or rejected lead. */
export function Verification({ leadID, verdict: v, agent }: { leadID: number; verdict: VerdictFields["verification"]; agent: string }) {
  const queryClient = useQueryClient();
  const decide = useMutation({
    mutationFn: (verdict: "verified" | "reject") =>
      api(`/api/agents/${agent}/leads/${leadID}/verdict`, { method: "POST", body: JSON.stringify({ verdict, note: "" }) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["lead", agent] }),
  });
  if (!v) {
    return (
      <Panel title="Verification" icon={ShieldCheck}>
        <p className="text-muted">Not checked yet.</p>
      </Panel>
    );
  }
  const pill = pills[v.verdict];
  return (
    <Panel
      title="Verification"
      icon={ShieldCheck}
      meta={`${v.decided_by === "owner" ? "Your decision" : "Checked"}, ${shortDate(v.checked_at)}`}
    >
      <Pill tone={pill.tone} dot>
        {pill.label}
      </Pill>
      {v.reason && <p className="mt-2">{v.reason}</p>}
      {v.sources.length > 0 && (
        <ul className="mt-3 grid gap-2 text-small">
          {v.sources.map((s, i) => (
            <li key={i} className="grid min-w-0">
              {webAddress(s.url) ? (
                <a href={s.url} target="_blank" rel="noopener noreferrer" className="underline">
                  {s.title || s.url}
                </a>
              ) : (
                <span>{s.title || s.url}</span>
              )}
              {s.title && <span className="break-all text-muted">{s.url}</span>}
            </li>
          ))}
        </ul>
      )}
      {decide.isError && <p className="mt-2 text-small text-negative">{decide.error.message}</p>}
      {v.verdict !== "verified" && (
        <div className="mt-3 flex flex-wrap justify-end gap-2">
          {v.verdict === "unsure" && (
            <Button variant="ghost" disabled={decide.isPending} onClick={() => decide.mutate("reject")}>
              Skip it
            </Button>
          )}
          <Button
            variant={v.verdict === "unsure" ? "primary" : "outline"}
            disabled={decide.isPending}
            onClick={() => decide.mutate("verified")}
          >
            It's real
          </Button>
        </div>
      )}
    </Panel>
  );
}

// webAddress reports whether a source's address may be a link: it came from the web, so only http and https.
function webAddress(raw: string): boolean {
  try {
    const { protocol } = new URL(raw);
    return protocol === "http:" || protocol === "https:";
  } catch {
    return false;
  }
}
