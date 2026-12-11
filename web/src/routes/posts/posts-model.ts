export interface PostTarget {
  id: number;
  network: string;
  status: string;
  url?: string;
  error?: string;
  published_at?: string;
  updated_at: string;
}

export interface Post {
  id: number;
  week_of: string;
  body: string;
  original_body?: string;
  status: "draft" | "approved" | "rejected" | "cancelled";
  scheduled_at: string;
  decided_at?: string;
  missing: string[];
  problems: string[];
  lengths: { network: string; count: number; limit: number; over: boolean }[];
  width_percent: number;
  over_limit: boolean;
  reason?: string;
  targets: PostTarget[];
}

export interface PostSections {
  waiting: Post[];
  upcoming: Post[];
  past: Post[];
}

export function postIDPath(id: number): string {
  if (!Number.isSafeInteger(id) || id < 1) throw new RangeError("Post ID must be a positive whole number.");
  return String(id);
}

export function groupPosts(posts: Post[]): PostSections {
  const sections: PostSections = { waiting: [], upcoming: [], past: [] };
  for (const post of posts) {
    if (post.status === "draft") {
      sections.waiting.push(post);
    } else if (
      post.status === "approved" &&
      post.targets.some((target) => target.status === "waiting" || target.status === "handed_over")
    ) {
      sections.upcoming.push(post);
    } else {
      sections.past.push(post);
    }
  }
  return sections;
}

export function formatWeekLabel(week: string): string {
  const date = new Date(`${week}T12:00:00Z`);
  if (Number.isNaN(date.getTime())) return week;
  const weekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  return `${weekdays[date.getUTCDay()]} ${date.getUTCDate()} ${months[date.getUTCMonth()]}`;
}

export function currentMonday(now = new Date()): string {
  const monday = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  monday.setDate(monday.getDate() - ((monday.getDay() + 6) % 7));
  const year = monday.getFullYear();
  const month = String(monday.getMonth() + 1).padStart(2, "0");
  const day = String(monday.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

export function isMonday(week: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(week)) return false;
  const date = new Date(`${week}T12:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === week && date.getUTCDay() === 1;
}

export function isLocked(post: Post): boolean {
  return post.targets.some((target) => target.status !== "waiting");
}

export function safePublishedURL(raw: string | undefined): string | null {
  if (!raw) return null;
  try {
    const url = new URL(raw);
    return url.protocol === "http:" || url.protocol === "https:" ? raw : null;
  } catch {
    return null;
  }
}
