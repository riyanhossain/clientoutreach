import { useState } from "react";
import { Pill } from "../../components/Pill";
import { Input } from "../../components/ui/input";
import { Button } from "../../components/ui/button";
import type { Message } from "./items";

/**
 * Email shows one drafted message as it will be sent: the part the owner
 * may edit, then the footer the agent adds, which cannot be edited. While
 * editing, it is a form whose save calls onSave. A threaded follow-up's
 * subject is email 1's, so it is shown, never edited.
 */
export function Email({
  m,
  to,
  editing,
  saving,
  saved,
  error,
  onSave,
  onCancel,
}: {
  m: Message;
  to?: string;
  editing: boolean;
  saving: boolean;
  saved: boolean;
  error?: string;
  onSave: (v: { subject: string; body: string }) => void;
  onCancel: () => void;
}) {
  const [subject, setSubject] = useState(m.subject);
  const [body, setBody] = useState(m.body);
  const social = !!m.rule;

  return (
    <div className="rounded-card border">
      <dl className="grid grid-cols-[64px_minmax(0,1fr)] gap-x-3 gap-y-1.5 border-b border-rule px-4 py-3.5">
        {social ? (
          <>
            <dt className="text-muted">Draft</dt>
            <dd className="min-w-0">
              {m.heading} <span className="text-small text-muted tabular-nums">· {m.rule}</span>
            </dd>
          </>
        ) : (
          <>
            {to && (
              <>
                <dt className="text-muted">To</dt>
                <dd className="min-w-0 truncate">{to}</dd>
              </>
            )}
            <dt className="text-muted">Subject</dt>
            <dd className="min-w-0 font-medium">
              {editing && !m.threaded ? (
                <Input
                  aria-label={`Subject of ${m.heading}`}
                  value={subject}
                  onChange={(e) => setSubject(e.target.value)}
                  className="h-8"
                />
              ) : (
                m.subject
              )}
              {m.threaded && <p className="text-small font-normal text-muted">Sent as a reply in email 1's thread</p>}
            </dd>
          </>
        )}
      </dl>
      <div className="grid max-w-[64ch] gap-3 p-4 text-[15px] leading-6">
        {m.locked && (
          <p role="status" className="rounded-control bg-pill-warning px-3 py-2 text-body text-pill-warning-ink">
            The profile changed after this was drafted. Reject it so it's redrafted.
          </p>
        )}
        {m.sent && (
          <span>
            <Pill tone="positive">Sent</Pill>
          </span>
        )}
        {editing ? (
          <textarea
            aria-label={`Body of ${m.heading}`}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            rows={9}
            className="w-full rounded-control border border-control bg-surface px-3 py-2 text-body outline-none focus-visible:outline-2 focus-visible:outline-accent"
          />
        ) : (
          <p className="whitespace-pre-line">{m.body}</p>
        )}
        {m.footer && <p className="text-[13px] leading-5 whitespace-pre-line text-muted">{m.footer}</p>}
        {m.problems.map((p) => (
          <p key={p} role="alert" className="text-small text-negative">
            {p}
          </p>
        ))}
        {editing && (
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" disabled={saving} onClick={() => onSave({ subject, body })}>
              Save changes
            </Button>
            <Button size="sm" variant="ghost" onClick={onCancel}>
              Cancel
            </Button>
            {error && (
              <span role="alert" className="text-small text-negative">
                {error}
              </span>
            )}
          </div>
        )}
      </div>
      <div className="flex flex-wrap justify-between gap-3 border-t border-rule px-4 py-3 text-small text-muted">
        <span className="tabular-nums">
          {m.words} {m.words === 1 ? "word" : "words"}
          {saved && <span role="status">. Saved.{m.problems.length === 0 && " No problems found."}</span>}
        </span>
        {m.footer && <span>The last lines go on every email and can't be removed.</span>}
        {m.same_footer && <span>Ends with the same name, address and opt-out line.</span>}
      </div>
    </div>
  );
}
