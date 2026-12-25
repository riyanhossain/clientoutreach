import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";
import { scopePath } from "../../nav";
import { post, Result } from "../channels/parts";
import type { TestResult } from "../channels/types";
import { failure, text } from "../connections/parts";
import { Card, StepLinks } from "./parts";
import { stepPath, type WelcomeAgent, type WelcomeView } from "./steps";

/** MailboxStep is step 4: a mailbox to send from, tested before it is kept; the password is never shown again. */
export function MailboxStep({ v, agent }: { v: WelcomeView; agent: WelcomeAgent }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [way, setWay] = useState("gmail");
  const send = useMutation({
    mutationFn: (body: Record<string, unknown>) => post<TestResult>(`/api/agents/${agent.id}/connections/mailboxes`, body),
    onSuccess: async (r, body) => {
      await qc.invalidateQueries({ queryKey: ["agents", agent.id] });
      if (r.ok && !body.test_only) {
        await qc.invalidateQueries({ queryKey: ["welcome", agent.id] });
        navigate(stepPath(agent.id, v.next));
      }
    },
  });

  return (
    <Card title="Connect a way to send" desc="Pick the way that fits. The connection is tested before it is kept, and the password is never shown again.">
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          const testOnly = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "test";
          send.mutate({ way, address: text(f, "address"), password: text(f, "password"), login: text(f, "login"),
            imap_addr: text(f, "imap_addr"), smtp_addr: text(f, "smtp_addr"), test_only: testOnly });
        }}
      >
        <fieldset className="grid gap-3 md:grid-cols-3">
          <legend className="mb-1 font-medium">How it sends</legend>
          {v.ways.map((w) =>
            w.on_connections ? (
              <div key={w.way} className="flex flex-col gap-1 rounded-card border border-dashed border-control p-3">
                <b className="font-medium">{w.title}</b>
                <span className="text-small text-muted">{w.note}</span>
                <Link to={scopePath(agent.id, "connections")} className="mt-auto text-small underline">
                  {w.needs}
                </Link>
              </div>
            ) : (
              <label key={w.way}
                className="flex cursor-pointer flex-col gap-1 rounded-card border border-control p-3 has-checked:border-accent has-focus-visible:outline-2 has-focus-visible:outline-accent">
                <input type="radio" name="way" className="sr-only" checked={way === w.way} onChange={() => setWay(w.way)} />
                <b className="font-medium">{w.title}</b>
                <span className="text-small text-muted">{w.note}</span>
                <span className="mt-auto text-small">{w.needs}</span>
              </label>
            ),
          )}
        </fieldset>
        <div className="grid max-w-[620px] gap-4 md:grid-cols-2">
          <Field id="address" label="Address" type="email" autoComplete="off" spellCheck={false}
            placeholder={way === "gmail" ? "you@gmail.com" : "you@example.com"} />
          {way !== "gmail" && <Field id="login" label="Login" autoComplete="off" spellCheck={false} placeholder="Often the address itself" />}
          <Field id="password" label={way === "gmail" ? "App password" : "Password"} type="password" autoComplete="new-password"
            spellCheck={false} placeholder={way === "gmail" ? "Paste the 16-letter password" : ""} />
        </div>
        {way === "gmail" ? (
          <p className="max-w-[72ch] text-small text-muted">
            Gmail needs an app password, not your usual one: turn on 2-Step Verification, then create one at
            myaccount.google.com/apppasswords.
          </p>
        ) : (
          <div className="grid max-w-[620px] gap-4 md:grid-cols-2">
            <Field id="imap_addr" label="IMAP server, for reading replies" className="font-mono" spellCheck={false} placeholder="imap.example.com:993" />
            <Field id="smtp_addr" label="SMTP server, for sending" className="font-mono" spellCheck={false} placeholder="smtp.example.com:587" />
          </div>
        )}
        <Result result={send.isError ? failure : send.data} />
        <span className="text-small text-muted">The test signs in and sends nothing.</span>
        <StepLinks v={v} agent={agent.id}>
          <Button type="submit" value="test" disabled={send.isPending}>
            Test connection
          </Button>
          <Button type="submit" value="save" variant="primary" disabled={send.isPending}>
            Continue
          </Button>
        </StepLinks>
      </form>
    </Card>
  );
}
