interface Rate {
  count: number;
  of: number;
  words: string;
}

export interface Suggestion {
  id: number;
  campaign_id: number;
  campaign_name: string;
  kind: string;
  status: string;
  created_at: string;
  decided_at?: string;
  variant_id?: number;
  step_no?: number;
  new_name?: string;
  new_brief?: string;
  before: {
    angles: { id: number; name: string; brief: string }[];
    steps: { step_no: number; offset_days: number; brief: string }[];
  };
  evidence: {
    from: string;
    to: string;
    arms: {
      name: string;
      enrolled: number;
      contacted: number;
      counted: number;
      replied: number;
      positive: number;
      stops: number;
      positive_rate: Rate;
      reply_rate: Rate;
      stop_rate: Rate;
    }[];
    verdict: { state: string; better: number; worse: number; words: string };
    steps: { step_no: number; decided: number; edited: number }[];
    reasons: { text: string; count: number }[];
  };
}

export interface Review {
  id: number;
  week_at: string;
  created_at: string;
  campaigns: {
    campaign_id: number;
    name: string;
    status: string;
    activity: { first_contacts: number; replies: number; positive: number; stops: number };
    recent: { counted: number; rate: Rate };
    earlier: { counted: number; rate: Rate };
    trend: string;
    trend_better: number;
    trend_words: string;
    experiment?: { verdict: string; words: string };
  }[];
  quality: {
    kind: string;
    prompt_id: string;
    prompt_version: number;
    unchanged: number;
    edited: number;
    rejected: number;
    trusted: number;
    decided: number;
    unchanged_rate: Rate;
  }[];
  totals: {
    decided: number;
    unchanged: number;
    edited: number;
    rejected: number;
    trusted: number;
    unchanged_rate: Rate;
    edited_rate: Rate;
    rejected_rate: Rate;
  };
  notes: string[];
}

export interface SuggestionsResponse {
  updated_at: string;
  settle_days: number;
  quiet_days: number;
  next_review_at: string;
  open_count: number;
  review?: Review;
  open: Suggestion[];
  past: Suggestion[];
}

export interface ActionResult {
  id: number;
  status: string;
}
