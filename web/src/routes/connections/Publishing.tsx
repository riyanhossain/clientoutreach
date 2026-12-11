import { useState } from "react";
import { Link } from "react-router";
import { Empty } from "../../components/Empty";
import { Field } from "../../components/Field";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import { Result } from "../channels/parts";
import { failure, Section, SecretField, text, usePost } from "./parts";
import type { PublishingAnswer, PublishingPanel } from "./types";

/**
 * Publishing is this agent's publisher workspace: its key, posts per week,
 * and the networks it posts to, each choosable only with exactly one account
 * there, as the last test found.
 */
export function Publishing({ agent, panel }: { agent: string; panel: PublishingPanel }) {
  const send = usePost<PublishingAnswer>(agent);
  const shown = send.data?.publishing ?? panel;
  const [chosen, setChosen] = useState(() => panel.networks.filter((n) => n.chosen).map((n) => n.network));
  return (
    <Section
      title="Publishing"
      desc={
        <>
          <p>
            Short social posts go out through the publisher, from a workspace dedicated to this agent. Create a workspace for
            this agent in the publisher, connect its social accounts there, and paste that workspace's key here.
          </p>
          <p>
            A network can be chosen only when the test finds one connected account for it in this workspace. Every post goes
            to all chosen networks, fits the shortest character limit among them, and waits for your approval on Posts.
          </p>
        </>
      }
    >
      {!panel.on ? (
        <Empty>
          Social publishing is not set up on this install yet. Turn it on and connect your networks on the{" "}
          <Link className="underline" to="/publishing">
            Publishing
          </Link>{" "}
          screen, then paste this agent's workspace key here.
        </Empty>
      ) : (
        <Panel>
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              const testOnly = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
              const body = { key: text(f, "postiz_key"), posts_per_week: Number(text(f, "posts_per_week")), networks: chosen };
              send.mutate(
                { path: testOnly ? "/connections/publishing/test" : "/connections/publishing", body },
                { onSuccess: (a) => setChosen(a.publishing.networks.filter((n) => n.chosen).map((n) => n.network)) },
              );
            }}
          >
            <div className="grid gap-4 md:grid-cols-2">
              <SecretField key={panel.key.updated_at} id="postiz_key" label="Publisher key" noun="Key" state={panel.key}
                placeholder={panel.key.set ? "Paste a new key to replace it" : "Paste this agent's workspace key"} />
              <div className="grid gap-2">
                <Field id="posts_per_week" label="Posts per week" type="number" min={0} max={14} className="tabular-nums"
                  defaultValue={panel.posts_per_week} autoComplete="off" />
                <span className="text-small text-muted">0 to 14 posts a week, spread across working days (0 turns weekly drafting off)</span>
              </div>
            </div>
            <Result result={send.isError ? failure : send.data} />
            <div
              className={`flex flex-wrap items-center justify-between gap-3 rounded-control px-3 py-2 ${shown.tested_at ? "bg-pill-positive text-pill-positive-ink" : "bg-raised"}`}
            >
              <span>
                {shown.tested_at ? (
                  <>
                    <b className="font-medium">Workspace tested at {shown.tested_at}.</b> {shown.found}
                  </>
                ) : (
                  "Press Test to see the accounts in this agent's workspace."
                )}
              </span>
              <Button type="submit" value="test" size="sm" disabled={send.isPending}>
                Test
              </Button>
            </div>
            <p className="text-small text-muted">
              The key is kept inside this agent only and is never shown again. Testing with the key left as it is reuses the
              saved key, only with this install's publisher.
            </p>
            <fieldset className="grid">
              <legend className="font-medium">Accounts found, and which networks this agent posts to</legend>
              <p className="mt-1 mb-2 text-small text-muted">
                A network with no account connected, or with more than one account in the same workspace, cannot be chosen
                until this workspace has one active account for it.
              </p>
              {shown.networks.map((n) => (
                <div key={n.network} className="flex items-start justify-between gap-3 border-t py-3">
                  <div className="min-w-0">
                    <span className="flex flex-wrap items-center gap-2">
                      <b className="font-medium">{n.name}</b>
                      {n.pill && <Pill tone={n.tone}>{n.pill}</Pill>}
                    </span>
                    <p className="mt-1 text-small text-muted">{n.note}</p>
                  </div>
                  <label className="flex flex-none items-center gap-2 has-disabled:opacity-45">
                    <span className="text-small text-muted">{n.unavailable ? "Unavailable" : "Posting"}</span>
                    <input
                      type="checkbox"
                      aria-label={`Post to ${n.name}`}
                      className="size-4 accent-(--primary)"
                      disabled={n.unavailable}
                      checked={!n.unavailable && chosen.includes(n.network)}
                      onChange={(e) =>
                        setChosen((c) => (e.target.checked ? [...c, n.network] : c.filter((x) => x !== n.network)))
                      }
                    />
                  </label>
                </div>
              ))}
            </fieldset>
            <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-3">
              <span className="text-small text-muted">
                Need to connect or remove an account? Open{" "}
                <Link className="underline" to="/publishing">
                  Publishing
                </Link>
                .
              </span>
              <Button type="submit" value="save" disabled={send.isPending}>
                Save
              </Button>
            </div>
          </form>
        </Panel>
      )}
    </Section>
  );
}
