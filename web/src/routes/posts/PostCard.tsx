import { Check, ExternalLink, Pencil, X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Pill } from "../../components/Pill";
import { safePublishedURL, type Post } from "./posts-model";

const networkNames: Record<string, string> = {
  bluesky: "Bluesky",
  mastodon: "Mastodon",
  linkedin: "LinkedIn",
};

function networkName(network: string): string {
  return networkNames[network] ?? network;
}

function postTone(post: Post): "neutral" | "positive" | "negative" | "warning" {
  if (post.status === "draft") return post.problems.length || post.missing.length ? "warning" : "positive";
  if (post.status === "rejected") return "negative";
  if (post.status === "approved") return "positive";
  return "neutral";
}

function targetTone(status: string): "neutral" | "positive" | "negative" {
  if (status === "published") return "positive";
  if (status === "failed") return "negative";
  return "neutral";
}

function statusLabel(status: string): string {
  return status.replace("_", " ").replace(/\b\w/g, (letter) => letter.toUpperCase());
}

function postLabel(post: Post): string {
  if (post.status === "draft") {
    if (post.problems.length) return "Needs fixing";
    if (post.missing.length) return "Missing fact";
    return "Ready to approve";
  }
  return statusLabel(post.status);
}

function when(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(undefined, {
    weekday: "short",
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

function targetNote(target: Post["targets"][number], post: Post, paused: boolean, channelStatus: string): string {
  if (post.status !== "approved") return "";
  const name = networkName(target.network);
  if (target.status === "handed_over") {
    return `Handed to the publisher at ${when(target.updated_at)}; checking for the live link.`;
  }
  if (target.status !== "waiting") return "";
  if (channelStatus === "stopped") return `Held until ${name} is resumed on Channels.`;
  if (channelStatus !== "ok") return `Held until ${name} is turned on on Channels.`;
  if (paused) return "Held while the agent is paused.";
  return `Due ${when(post.scheduled_at)}.`;
}

function decisionText(post: Post): string {
  if (post.status === "rejected") {
    return post.reason ? `Rejected by you: ${post.reason}` : "Rejected by you.";
  }
  if (post.reason === "week_ended") {
    return `Week of ${post.week_of} ended before this draft went out; nothing is published after its week.`;
  }
  if (post.status === "cancelled" && post.decided_at) {
    return `Cancelled by you at ${when(post.decided_at)}.`;
  }
  return post.status === "cancelled" ? "Cancelled." : "";
}

export function PostCard({
  agentId,
  post,
  paused = false,
  networkStates = {},
  editing = false,
  editBody = "",
  rejecting = false,
  reason = "",
  mutationError = "",
  disabled = false,
  onStartEdit,
  onChangeBody,
  onSaveEdit,
  onCancelEdit,
  onStartReject,
  onChangeReason,
  onReject,
  onCancelReject,
  onCancelPost,
}: {
  agentId: string;
  post: Post;
  paused?: boolean;
  networkStates?: Record<string, string>;
  editing?: boolean;
  editBody?: string;
  rejecting?: boolean;
  reason?: string;
  mutationError?: string;
  disabled?: boolean;
  onStartEdit?: () => void;
  onChangeBody?: (body: string) => void;
  onSaveEdit?: () => void;
  onCancelEdit?: () => void;
  onStartReject?: () => void;
  onChangeReason?: (reason: string) => void;
  onReject?: () => void;
  onCancelReject?: () => void;
  onCancelPost?: () => void;
}) {
  const locked = post.targets.some((target) => target.status !== "waiting");
  return (
    <article className="grid gap-3 border-t pt-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-medium tabular-nums">{when(post.scheduled_at)}</h3>
        <Pill tone={postTone(post)}>{postLabel(post)}</Pill>
        {post.original_body && <span className="text-small text-muted">Edited by you</span>}
        <div className="flex flex-wrap gap-1">
          {post.targets.map((target) => (
            <Pill key={target.id} tone={targetTone(target.status)}>
              {networkName(target.network)} · {statusLabel(target.status)}
            </Pill>
          ))}
        </div>
      </div>
      {editing ? (
        <div className="grid gap-2">
          <label htmlFor={`post-${post.id}-body`} className="text-small font-medium">Edit post</label>
          <textarea
            id={`post-${post.id}-body`}
            className="min-h-28 w-full max-w-3xl rounded-control border bg-surface p-3 text-body"
            value={editBody}
            onChange={(event) => onChangeBody?.(event.target.value)}
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button disabled={disabled} onClick={onSaveEdit}><Check /> Save edit</Button>
            <Button disabled={disabled} onClick={onCancelEdit}><X /> Cancel edit</Button>
          </div>
        </div>
      ) : (
        <p className="max-w-3xl whitespace-pre-wrap break-words">{post.body}</p>
      )}
      {post.problems.map((problem) => <p key={problem} className="text-small text-negative" role="alert">{problem}</p>)}
      {post.missing.map((fact) => (
        <p key={fact} className="rounded-control border bg-raised p-3 text-small">
          <strong className="font-medium">Missing fact:</strong> {fact}. Editing this post clears the missing-fact hold.
        </p>
      ))}
      {decisionText(post) && <p className="text-small text-muted">{decisionText(post)}</p>}
      {post.lengths.length > 0 && (
        <div className="flex flex-wrap items-center gap-3">
          <div
            aria-label="Post length"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={post.width_percent}
            role="meter"
            className="h-1.5 w-28 overflow-hidden rounded-full bg-raised"
          >
            <div
              className={`h-full ${post.over_limit ? "bg-negative" : "bg-accent"}`}
              style={{ width: `${post.width_percent}%` }}
            />
          </div>
          <div className="flex flex-wrap items-center gap-1 text-small">
            {post.lengths.map((length, index) => (
              <span key={length.network} className={length.over ? "tabular-nums text-negative" : "tabular-nums text-muted"}>
                {index > 0 && <span className="mr-1 text-faint">·</span>}
                {length.count} / {length.limit} {networkName(length.network)}
              </span>
            ))}
          </div>
        </div>
      )}
      {post.targets.map((target) => {
        const url = safePublishedURL(target.url);
        const note = targetNote(target, post, paused, networkStates[target.network] ?? "disabled");
        return (
          <div key={target.id} className="flex min-w-0 flex-wrap items-center gap-2 text-small">
            {note && <span className="text-muted">{note}</span>}
            {url && (
              <a className="inline-flex min-w-0 items-center gap-1 break-all underline" href={url} target="_blank" rel="noopener noreferrer">
                {url} <ExternalLink aria-hidden="true" className="size-3 flex-none" />
              </a>
            )}
            {target.published_at && <time className="tabular-nums text-muted">{when(target.published_at)}</time>}
            {target.error && <span className="text-negative">{target.error}</span>}
            {target.status === "failed" && <a className="text-muted underline" href={`/agents/${agentId}/channels`}>Open Channels</a>}
          </div>
        );
      })}
      {mutationError && <p className="text-small text-negative" role="alert">{mutationError}</p>}
      {rejecting && (
        <div className="flex flex-wrap items-center gap-2">
          <label className="sr-only" htmlFor={`post-${post.id}-reason`}>Reason to reject (optional)</label>
          <input
            id={`post-${post.id}-reason`}
            className="h-8 min-w-48 rounded-control border bg-surface px-2"
            placeholder="Reason to reject (optional)"
            value={reason}
            onChange={(event) => onChangeReason?.(event.target.value)}
          />
          <Button disabled={disabled} onClick={onReject}>Confirm rejection</Button>
          <Button disabled={disabled} onClick={onCancelReject}>Keep post</Button>
        </div>
      )}
      {!editing && !rejecting && (onStartEdit || onStartReject || onCancelPost) && (
        <div className="flex flex-wrap items-center gap-2">
          {post.status === "draft" && <span className="mr-auto text-small text-muted">Included when you press Approve the week.</span>}
          {locked ? (
            <span className="mr-auto text-small text-muted">Already handed over; can no longer be edited or cancelled.</span>
          ) : (
            <>
              {onStartReject && <Button variant="ghost" disabled={disabled} onClick={onStartReject}>Reject</Button>}
              {onStartEdit && <Button disabled={disabled} onClick={onStartEdit}><Pencil /> Edit</Button>}
              {onCancelPost && <Button variant="ghost" disabled={disabled} onClick={onCancelPost}>Cancel</Button>}
            </>
          )}
        </div>
      )}
    </article>
  );
}
