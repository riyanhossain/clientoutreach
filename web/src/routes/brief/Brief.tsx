import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { agentOf, scopePath } from "../../nav";
import { AreaField, Block } from "../strategy/Block";

interface BriefView {
  brief: string;
  saved: boolean;
  start_hint: string;
  speaks_as: string;
  postal_address: string;
  booking_url: string;
  proof_and_prices: string;
}

/** Brief is what one agent offers, to whom, and what it must never say, beside who it speaks as. */
export function Brief() {
  const agent = agentOf(useLocation().pathname);
  const qc = useQueryClient();
  const key = ["brief", agent];
  const q = useQuery({
    queryKey: key,
    queryFn: () => api<BriefView>(`/api/agents/${agent}/brief`),
    enabled: agent !== null,
  });
  const [text, setText] = useState<string | null>(null);
  const save = useMutation({
    mutationFn: (brief: string) => api<BriefView>(`/api/agents/${agent}/brief`, { method: "PUT", body: JSON.stringify({ brief }) }),
    onSuccess: async (b) => {
      qc.setQueryData(key, b);
      setText(null);
      await qc.invalidateQueries({ queryKey: ["strategy", agent] });
    },
  });
  if (!agent) return null;
  const b = q.data;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(text ?? b?.brief ?? "");
  };
  const facts: [string, string, string][] = b
    ? [
        ["Speaks as", b.speaks_as, "Not set yet"],
        ["Postal address", b.postal_address, "Not set yet"],
        ["Booking link", b.booking_url, "Not set yet"],
        ["Proof and prices", b.proof_and_prices, "None added yet"],
      ]
    : [];

  return (
    <>
      <div className="mb-2 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold">Brief</h1>
          <p className="mt-1 max-w-[80ch] text-muted">
            <b className="font-medium text-ink">What this agent offers, to whom, and what it must never say.</b> The agent
            plans its strategy from this page and your profile, and drafts may state only facts written here, on your
            profile, or quoted from a lead's own site.
          </p>
        </div>
        <Button asChild>
          <Link to={scopePath(agent, "strategy")}>Open strategy</Link>
        </Button>
      </div>
      {q.isError && <p role="alert">The brief could not be read. {q.error.message}</p>}
      {!b && !q.isError && <p className="text-muted">Loading the brief…</p>}
      {b && (
        <>
          <Block
            title="In your own words"
            desc={
              <>
                <p>
                  Describe the offer, the kind of business that buys it, where to look, the proof you can stand behind,
                  and anything the agent must never promise.
                </p>
                <p>
                  Saving changes what this agent reads the next time it proposes a strategy or writes a draft. Running
                  campaigns keep their approved strategy until you approve a new version.
                </p>
              </>
            }
          >
            <form onSubmit={submit} className="grid gap-4">
              <AreaField id="brief" label="The brief" rows={9} value={text ?? b.brief} onChange={setText} />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <span role="status" className="text-small text-muted">
                  {save.error
                    ? `Not saved: ${save.error.message}`
                    : text !== null && text !== b.brief
                      ? "Not saved yet."
                      : b.saved
                        ? "Saved for this agent only."
                        : "Not saved yet."}
                </span>
                <Button type="submit" variant="primary" disabled={save.isPending}>
                  Save brief
                </Button>
              </div>
            </form>
          </Block>
          <Block
            title="Starting point"
            desc="Set once when this agent was created, to give the first strategy proposal a sensible direction. It cannot be edited here; your brief above always wins when the two differ."
          >
            <div className="flex flex-wrap items-center justify-between gap-3">
              <span className="font-medium">Direction for the first proposal</span>
              <Pill>Read-only</Pill>
            </div>
            <p className="text-muted">{b.start_hint || "You choose the channel and direction in your brief above."}</p>
            <p className="text-small text-muted">When an agent starts from nothing, this line says only that you choose the channel.</p>
          </Block>
          <Block
            title="Who the agent speaks as"
            desc="Your name, business, postal address, booking link, services, past work and prices live on your profile under Settings. Every outbound email ends with that identity and the opt-out line."
          >
            <dl className="grid gap-x-4 gap-y-2 min-[521px]:grid-cols-[150px_minmax(0,1fr)]">
              {facts.map(([k, v, none]) => (
                <div key={k} className="contents">
                  <dt className="text-muted">{k}</dt>
                  <dd className={`min-w-0 break-words tabular-nums ${v ? "" : "text-muted"}`}>{v || none}</dd>
                </div>
              ))}
            </dl>
            <div className="flex justify-end">
              <Button asChild>
                <Link to={scopePath(agent, "settings/profile")}>Edit your profile</Link>
              </Button>
            </div>
          </Block>
        </>
      )}
    </>
  );
}
