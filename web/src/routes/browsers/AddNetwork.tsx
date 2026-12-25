import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Label } from "../../components/ui/label";

// What the owner accepts before a network is added (R6-10), by network.
const terms: Record<string, string[]> = {
  linkedin: [
    "LinkedIn's User Agreement (effective 3 November 2025, sections 3.4 and 8.2) forbids using bots, scripts or other automated software to access LinkedIn, scrape or copy posts and profiles, add contacts, comment on posts, or send messages. Using a LinkedIn account through Outreach breaks those terms, and LinkedIn may restrict, suspend or close the account.",
    "Outreach keeps daily limits low, sends nothing until you approve each item one by one, and stops the account at once on any sign-in prompt, verification check, warning or unrecognised page. That lowers the chance of restriction without removing it. Whether to use an account here is your decision. This is not legal advice.",
  ],
};

const genericTerms = [
  "This network's terms may forbid automated use. Using an account through Outreach may get it restricted, suspended or closed. Whether to use an account here is your decision. This is not legal advice.",
];

/** AddNetwork adds an account, signed out, only once the owner accepts the network's terms and risk. */
export function AddNetwork({ slot, networks }: { slot: number; networks: { name: string; label: string }[] }) {
  const client = useQueryClient();
  const [network, setNetwork] = useState(networks[0].name);
  const [accepted, setAccepted] = useState(false);
  const add = useMutation({
    mutationFn: () =>
      api(`/api/environments/${slot}/accounts`, {
        method: "POST",
        body: JSON.stringify({ network, accept_terms: accepted }),
      }),
    onSuccess: async () => {
      setAccepted(false);
      await client.invalidateQueries();
    },
  });
  const err = add.error instanceof ApiError ? add.error : null;
  const label = networks.find((n) => n.name === network)?.label ?? network;

  return (
    <Panel title="Add a network">
      <form
        noValidate
        className="grid max-w-3xl gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          add.mutate();
        }}
      >
        <p className="text-muted">
          Adding a network creates an account in Signed out state. You then sign in yourself through the browser view, run the
          sign-in check to start in Reading only, and press Go live only after you have seen what the agent reads.
        </p>
        <div className="grid max-w-xs gap-2">
          <Label htmlFor="network">Network</Label>
          <select
            id="network"
            value={network}
            onChange={(e) => setNetwork(e.target.value)}
            className="h-8 rounded-control border border-control bg-surface px-2"
          >
            {networks.map((n) => (
              <option key={n.name} value={n.name}>
                {n.label}
              </option>
            ))}
          </select>
          {err?.fields.network && <p className="text-small text-negative">{err.fields.network}</p>}
        </div>
        <section aria-label="Platform terms and account risk" className="grid gap-2 rounded-control border p-4">
          <h3 className="font-medium">Platform terms and account risk</h3>
          {(terms[network] ?? genericTerms).map((p) => (
            <p key={p} className="text-muted">
              {p}
            </p>
          ))}
          <label className="mt-1 flex items-start gap-2">
            <input
              type="checkbox"
              checked={accepted}
              onChange={(e) => setAccepted(e.target.checked)}
              aria-describedby={err?.fields.accept_terms ? "accept-error" : undefined}
              className="mt-1 accent-(--primary)"
            />
            <span>
              I accept this risk: {label}'s terms forbid automated use, and this account may be restricted, suspended or closed.
            </span>
          </label>
          <p className="text-small text-muted">The time you accept is recorded with this account. Adding is refused if the box is unticked.</p>
          {err?.fields.accept_terms && (
            <p id="accept-error" className="text-small text-negative">
              {err.fields.accept_terms}
            </p>
          )}
        </section>
        {add.isError && !err?.fields.network && !err?.fields.accept_terms && (
          <p role="alert" className="text-negative">
            Adding the network did not work. The service's log says why.
          </p>
        )}
        <div>
          <Button type="submit" disabled={add.isPending}>
            Add network
          </Button>
        </div>
      </form>
    </Panel>
  );
}
