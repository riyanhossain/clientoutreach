/** An agent as GET /api/agents lists it, oldest first. */
export interface Agent {
  id: string;
  name: string;
  goal: string;
  state: "running" | "paused";
  created_at: string;
}

/** goals are what an agent can work towards, in the owner's words. */
export const goals: Record<string, string> = {
  book_calls: "Book calls",
  get_signups: "Get signups",
  grow_audience: "Grow audience",
};

/** goalLabel names a goal, or shows an unknown one as it is. */
export const goalLabel = (goal: string) => goals[goal] ?? goal;

/** canDelete says whether the typed confirmation is the agent's name exactly, as the server requires. */
export const canDelete = (typed: string, name: string) => typed === name;
