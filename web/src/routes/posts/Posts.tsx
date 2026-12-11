import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarDays, Check, ChevronLeft, ChevronRight } from "lucide-react";
import { useMemo, useState } from "react";
import { useLocation, useSearchParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { PostCard } from "./PostCard";
import { currentMonday, formatWeekLabel, groupPosts, isMonday, postIDPath, type Post } from "./posts-model";

interface WeekResponse {
  week: string;
  paused: boolean;
  networks: string[];
  network_states: Record<string, string>;
  posts: Post[];
}

function postError(error: unknown): string {
  if (error instanceof ApiError && error.status === 409) return "This post can no longer be changed.";
  return "The change could not be saved. Try again.";
}

export function Posts() {
  const { pathname } = useLocation();
  const id = agentOf(pathname) ?? "";
  const [search, setSearch] = useSearchParams();
  const requestedWeek = search.get("week") ?? "";
  const week = isMonday(requestedWeek) ? requestedWeek : currentMonday();
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState<number | null>(null);
  const [editBody, setEditBody] = useState("");
  const [rejecting, setRejecting] = useState<number | null>(null);
  const [reason, setReason] = useState("");
  const queryKey = ["posts", id, week];
  const postsQuery = useQuery({
    queryKey,
    enabled: id !== null,
    queryFn: () => {
      if (!id) throw new Error("Posts require an agent scope.");
      return api<WeekResponse>(`/api/agents/${id}/posts?week=${week}`);
    },
  });
  const refresh = () => queryClient.invalidateQueries({ queryKey });
  const approveWeek = useMutation({
    mutationFn: () => api(`/api/agents/${id}/posts/week/${week}/approve`, { method: "POST" }),
    onSuccess: refresh,
  });
  const editPost = useMutation({
    mutationFn: ({ postId, body }: { postId: number; body: string }) => {
      if (!id) throw new Error("Posts require an agent scope.");
      return api(`/api/agents/${id}/posts/${postIDPath(postId)}/edit`, {
        method: "POST",
        body: JSON.stringify({ body }),
      });
    },
    onSuccess: () => {
      setEditing(null);
      refresh();
    },
  });
  const rejectPost = useMutation({
    mutationFn: ({ postId, rejectionReason }: { postId: number; rejectionReason: string }) => {
      if (!id) throw new Error("Posts require an agent scope.");
      return api(`/api/agents/${id}/posts/${postIDPath(postId)}/reject`, {
        method: "POST",
        body: JSON.stringify({ reason: rejectionReason }),
      });
    },
    onSuccess: () => {
      setRejecting(null);
      setReason("");
      refresh();
    },
  });
  const cancelPost = useMutation({
    mutationFn: (postId: number) => {
      if (!id) throw new Error("Posts require an agent scope.");
      return api(`/api/agents/${id}/posts/${postIDPath(postId)}/cancel`, { method: "POST" });
    },
    onSuccess: refresh,
  });
  const sections = useMemo(() => groupPosts(postsQuery.data?.posts ?? []), [postsQuery.data?.posts]);
  const readyCount = sections.waiting.filter((post) => post.problems.length === 0 && post.missing.length === 0).length;
  const blockedCount = sections.waiting.length - readyCount;
  const count = (n: number) => <span className="ml-1 tabular-nums text-faint">{n}</span>;

  function changeWeek(next: string) {
    if (isMonday(next)) setSearch({ week: next });
  }

  function shiftWeek(delta: number) {
    const date = new Date(`${week}T12:00:00Z`);
    date.setUTCDate(date.getUTCDate() + delta * 7);
    changeWeek(date.toISOString().slice(0, 10));
  }

  return (
    <div className="grid gap-5">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-title font-semibold">Posts</h1>
          <p className="mt-1 text-muted">
            {sections.waiting.length > 0
              ? `${sections.waiting.length} ${sections.waiting.length === 1 ? "post" : "posts"} for the week of ${formatWeekLabel(week)} ${sections.waiting.length === 1 ? "is" : "are"} waiting for you. ${readyCount} ready to approve; ${blockedCount} need an edit or rejection first.`
              : "No posts are waiting for you. Weekly batches appear here before anything goes out."}
          </p>
        </div>
        <a
          href={`/agents/${id}/connections`}
          className="inline-flex h-8 items-center rounded-control border border-control px-3 text-small font-medium text-ink hover:bg-raised"
        >
          Publishing settings
        </a>
      </header>

      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-3">
        <div className="flex items-center gap-1">
          <Button aria-label="Previous week" size="icon" onClick={() => shiftWeek(-1)}><ChevronLeft /></Button>
          <Button aria-label="Next week" size="icon" onClick={() => shiftWeek(1)}><ChevronRight /></Button>
          <span className="ml-2 inline-flex items-center gap-2 font-medium">
            <CalendarDays className="size-4 text-muted" />
            Week of {formatWeekLabel(week)}
          </span>
        </div>
        <label className="flex items-center gap-2 text-small text-muted">
          <span>Week starting Monday</span>
          <input
            aria-label="Week starting Monday"
            className="h-8 rounded-control border bg-surface px-2 text-ink tabular-nums"
            type="date"
            value={week}
            onChange={(event) => changeWeek(event.target.value)}
          />
        </label>
      </div>

      {postsQuery.isLoading && <p className="text-muted" role="status">Loading posts…</p>}
      {postsQuery.isError && <p className="text-negative" role="alert">Posts could not be loaded. Try again.</p>}

      {postsQuery.data && (
        <>
          <nav aria-label="Post sections" className="flex flex-wrap gap-2 text-small">
            <a href="#waiting" className="rounded-control border px-3 py-1.5 hover:bg-raised">Waiting{count(sections.waiting.length)}</a>
            <a href="#upcoming" className="rounded-control border px-3 py-1.5 hover:bg-raised">To come{count(sections.upcoming.length)}</a>
            <a href="#past" className="rounded-control border px-3 py-1.5 hover:bg-raised">Past{count(sections.past.length)}</a>
            <span className="ml-auto self-center text-muted">Posts never mention or tag anyone.</span>
          </nav>

          <Panel title="Waiting for your approval" meta={`${sections.waiting.length} ${sections.waiting.length === 1 ? "post" : "posts"}`}>
            <div id="waiting" className="grid gap-4">
              <p className="text-small text-muted">
                {sections.waiting.length > 0
                  ? `Approving the week approves the ${readyCount} ready ${readyCount === 1 ? "post" : "posts"} and leaves the ${blockedCount} with a problem or missing fact waiting for you.`
                  : "Posts always wait for your approval and never mention anyone."}
              </p>
              {sections.waiting.length === 0 ? (
                postsQuery.data.networks.length === 0 ? (
                  <Empty>
                    No social networks are chosen yet. Choose networks on{" "}
                    <a className="underline" href={`/agents/${id}/connections`}>Publishing settings</a> so the agent can draft weekly posts.
                  </Empty>
                ) : <Empty>No posts are waiting for this week.</Empty>
              ) : (
                <div className="flex justify-end">
                  <Button variant="primary" disabled={approveWeek.isPending} onClick={() => approveWeek.mutate()}>
                    <Check /> Approve the week
                  </Button>
                </div>
              )}
              {approveWeek.isError && <p className="text-small text-negative" role="alert">{postError(approveWeek.error)}</p>}
              {sections.waiting.map((post) => (
                <PostCard
                  key={post.id}
                  agentId={id}
                  post={post}
                  editing={editing === post.id}
                  editBody={editBody}
                  rejecting={rejecting === post.id}
                  reason={reason}
                  mutationError={editPost.isError || rejectPost.isError ? postError(editPost.error ?? rejectPost.error) : ""}
                  disabled={editPost.isPending || rejectPost.isPending}
                  onStartEdit={() => { setEditing(post.id); setEditBody(post.body); setRejecting(null); }}
                  onChangeBody={setEditBody}
                  onSaveEdit={() => editPost.mutate({ postId: post.id, body: editBody })}
                  onCancelEdit={() => setEditing(null)}
                  onStartReject={() => { setRejecting(post.id); setReason(""); setEditing(null); }}
                  onChangeReason={setReason}
                  onReject={() => rejectPost.mutate({ postId: post.id, rejectionReason: reason })}
                  onCancelReject={() => setRejecting(null)}
                />
              ))}
            </div>
          </Panel>

          <Panel title="Approved posts to come" meta={`${sections.upcoming.length} ${sections.upcoming.length === 1 ? "post" : "posts"}`}>
            <div id="upcoming" className="grid scroll-mt-4 gap-4">
              <p className="text-small text-muted">
                Approved posts are handed to the publisher only at their scheduled time, during your working hours.
              </p>
              {sections.upcoming.length === 0 ? (
                <Empty>No approved posts are due this week.</Empty>
              ) : sections.upcoming.map((post) => (
                <PostCard
                  key={post.id}
                  agentId={id}
                  post={post}
                  paused={postsQuery.data.paused}
                  networkStates={postsQuery.data.network_states}
                  editing={editing === post.id}
                  editBody={editBody}
                  mutationError={editPost.isError || cancelPost.isError ? postError(editPost.error ?? cancelPost.error) : ""}
                  disabled={editPost.isPending || cancelPost.isPending}
                  onStartEdit={() => { setEditing(post.id); setEditBody(post.body); }}
                  onChangeBody={setEditBody}
                  onSaveEdit={() => editPost.mutate({ postId: post.id, body: editBody })}
                  onCancelEdit={() => setEditing(null)}
                  onCancelPost={() => cancelPost.mutate(post.id)}
                />
              ))}
            </div>
          </Panel>

          <Panel title="Published, failed and cancelled" meta="This week">
            <div id="past" className="grid scroll-mt-4 gap-4">
              <p className="text-small text-muted">
                Live links appear when the publisher confirms a post. A failed post stops that network until you resume it on Channels.
              </p>
              {sections.past.length === 0 ? (
                <Empty>No completed or cancelled posts this week.</Empty>
              ) : sections.past.map((post) => <PostCard key={post.id} agentId={id} post={post} />)}
            </div>
          </Panel>
        </>
      )}
    </div>
  );
}
