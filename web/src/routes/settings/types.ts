export interface WorkingHours {
  timezone: string;
  start_hour: number;
  end_hour: number;
  weekdays: number[];
}

export interface Cap {
  channel: string;
  action: string;
  per_day: number;
}

export interface EmailRamp {
  start_per_day: number;
  end_per_day: number;
  days: number;
}

export interface SettingsData {
  working_hours: WorkingHours;
  caps: Cap[];
  email_ramp: EmailRamp;
  llm_daily_budget_micros: number;
  follow_up_not_now_days: number;
  llm_models: Record<string, string>;
  send_without_review: boolean;
  // will_start are the campaigns that send without review at once when it is turned on.
  will_start: { id: number; name: string }[];
}

export const taskLabels: Record<string, string> = {
  score: "Scoring leads",
  classify: "Classifying replies",
  extract: "Reading sites",
  draft: "Drafting sequences",
  reply: "Drafting replies",
  review: "Reviewing drafts",
  plan: "Planning strategies",
};

export const weekdays = [
  { value: 1, label: "Mon" },
  { value: 2, label: "Tue" },
  { value: 3, label: "Wed" },
  { value: 4, label: "Thu" },
  { value: 5, label: "Fri" },
  { value: 6, label: "Sat" },
  { value: 0, label: "Sun" },
];

export function capLabel(cap: Cap): string {
  if (cap.channel === "email") {
    if (cap.action === "first_contact") return "First contacts a day";
    if (cap.action === "follow_up") return "Follow-ups a day";
    if (cap.action === "reply") return "Replies a day";
  }
  return `${cap.channel} ${cap.action.replaceAll("_", " ")} a day`;
}
