import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { NoAgent, PageHead, Result, useAgent } from "../channels/parts";
import { MailServer } from "./MailServer";
import { AddMailbox, Mailboxes } from "./Mailboxes";
import { failure, Section, SecretField, Select, text, usePost } from "./parts";
import { Publishing } from "./Publishing";
import type { ConnectionsView } from "./types";

/**
 * Connections is one agent's connections (GET /api/agents/{id}/connections):
 * the model, its mailboxes, the mail server and its domains, and publishing.
 * Secret fields are write-only.
 */
export function Connections() {
  const agent = useAgent();
  return agent ? <ConnectionsScreen agent={agent} /> : <NoAgent />;
}

function ConnectionsScreen({ agent }: { agent: string }) {
  const { data: v, isError } = useQuery({
    queryKey: ["agents", agent, "connections"],
    queryFn: () => api<ConnectionsView>(`/api/agents/${agent}/connections`),
  });
  if (isError) return <p className="text-muted">The connections could not be loaded. Reload the page to try again.</p>;
  if (!v) return <p className="text-muted">Loading…</p>;

  return (
    <>
      <PageHead
        agent={agent}
        title="Connections"
        sub={
          <>
            <b className="font-medium text-ink">{v.summary}</b> {v.cap_note}
          </>
        }
      />
      <Model agent={agent} v={v} />
      <Mailboxes agent={agent} rows={v.mailboxes} />
      <AddMailbox agent={agent} v={v} />
      <MailServer agent={agent} v={v} />
      <Publishing agent={agent} panel={v.publishing} />
    </>
  );
}

/** Model is the model provider: OpenRouter or another address, and its key. */
function Model({ agent, v }: { agent: string; v: ConnectionsView }) {
  const m = v.model;
  const [provider, setProvider] = useState(m.provider);
  const send = usePost(agent);
  return (
    <Section
      title="The model"
      desc={
        <>
          <p>Used for sorting, scoring and writing. Change which model does which job under Sending.</p>
          <p>Any provider that speaks the same interface as OpenRouter works, including a model on your own machine, which needs no key.</p>
        </>
      }
    >
      <Panel>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            const f = new FormData(e.currentTarget);
            const testOnly = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
            send.mutate({
              path: testOnly ? "/connections/model/test" : "/connections/model",
              body: { provider, base_url: text(f, "base_url"), key: text(f, "key") },
            });
          }}
        >
          <div className="grid gap-4 md:grid-cols-2">
            <div className="grid gap-2">
              <Label htmlFor="provider">Provider</Label>
              <Select id="provider" value={provider} onChange={(e) => setProvider(e.target.value as typeof provider)}>
                <option value="openrouter">OpenRouter</option>
                <option value="other">Other</option>
              </Select>
            </div>
            <SecretField
              key={m.key.updated_at}
              id="key"
              label="Key"
              noun="Key"
              state={m.key}
              placeholder={m.key.set ? "Paste a new key to replace it" : "Paste the key"}
            />
          </div>
          {provider === "other" && (
            <div className="grid gap-2">
              <Label htmlFor="base_url">Provider address</Label>
              <Input
                id="base_url"
                name="base_url"
                className="font-mono"
                defaultValue={m.base_url}
                spellCheck={false}
                placeholder="The address that ends in /v1, such as http://localhost:11434/v1 on this machine"
              />
            </div>
          )}
          <Result result={send.isError ? failure : send.data} />
          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-small text-muted tabular-nums">{m.note}</span>
            <span className="flex gap-2">
              <Button type="submit" value="test" disabled={send.isPending}>
                Test
              </Button>
              <Button type="submit" value="save" disabled={send.isPending}>
                Save
              </Button>
            </span>
          </div>
        </form>
      </Panel>
    </Section>
  );
}
