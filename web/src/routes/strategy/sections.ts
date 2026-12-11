// The Strategy screens' data (internal/api/strategy.go) and the editor's
// fields, which the server validates.

export interface Place {
  name: string;
  country: string;
  osm_area_id?: number;
  bbox?: number[];
}

/** A step keeps the strategy package's own field names. */
export interface Step {
  StepNo: number;
  OffsetDays: number;
  Brief: string;
}

export interface Section {
  channel: string;
  who: string;
  where: {
    places: Place[] | null;
    categories: string[] | null;
    overture_categories: string[] | null;
    phrases: string[] | null;
    pages: string[] | null;
  };
  evidence: string;
  fit: string;
  angles: string[] | null;
  steps: Step[] | null;
  daily_volume: number;
  stop_when: string;
  success: string;
}

export interface Version {
  id: number;
  version: number;
  status: string;
  status_label: string;
  origin: string;
  summary: string;
  dictated_text: string;
  fail_reason: string;
  missing: string[];
  section: Section | null;
}

export interface Row {
  id: number;
  version: number;
  when: string;
  status: string;
  status_label: string;
  origin: string;
  note: string;
  dictated_text: string;
  fail_reason: string;
  editable: boolean;
  can_view: boolean;
}

export interface Page {
  has_brief: boolean;
  web_search: boolean;
  lead: string;
  rest: string;
  candidate: Version | null;
  approved: Version | null;
  history: Row[];
}

export interface VersionPage extends Version {
  web_search: boolean;
  based_on: string;
  next_version: number;
  approved_version: number;
}

/**
 * versionIn is the version ID in a Strategy address, such as 7 in
 * /agents/ag_…/strategy/7 (or …/strategy/7/edit with suffix "/edit"), or
 * null. Only digits pass, so nothing else reaches an API path.
 */
export function versionIn(path: string, suffix = ""): string | null {
  return new RegExp(`/strategy/(\\d+)${suffix}$`).exec(path)?.[1] ?? null;
}

/** tones colour a version's status pill. */
export const tones: Record<string, "neutral" | "positive" | "negative" | "warning"> = {
  proposed: "warning",
  approved: "positive",
  failed: "negative",
};

/** shown is what the section card compares: a proposal beside the approved version, or the one of them there is. */
export function shown({ candidate, approved }: Page): Version[] {
  const proposed = candidate?.status === "proposed" ? candidate : null;
  return [proposed, approved].filter((v): v is Version => v !== null);
}

const fieldNames = [
  "who",
  "places",
  "categories",
  "overture_categories",
  "phrases",
  "pages",
  "evidence",
  "fit",
  "angle_1",
  "angle_2",
  "step_1_day",
  "step_1_brief",
  "step_2_day",
  "step_2_brief",
  "step_3_day",
  "step_3_brief",
  "daily_volume",
  "stop_when",
  "success",
] as const;

/** Form is the editor's fields, named as the server names their problems. */
export type Form = Record<(typeof fieldNames)[number], string>;

const joined = (xs: string[] | null) => (xs ?? []).join("\n");
const lines = (s: string) =>
  s
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
const whole = /^\d+$/;

/** formOf is a section as the editor's fields: one item per line, and a place as "name, country". */
export function formOf(s: Section | null): Form {
  const form = Object.fromEntries(fieldNames.map((n) => [n, ""])) as Form;
  if (!s) return { ...form, evidence: "quotes" };
  const steps = s.steps ?? [];
  for (const [i, st] of steps.slice(0, 3).entries()) {
    form[`step_${i + 1}_day` as keyof Form] = String(st.OffsetDays);
    form[`step_${i + 1}_brief` as keyof Form] = st.Brief;
  }
  return {
    ...form,
    who: s.who,
    places: (s.where.places ?? []).map((p) => `${p.name}, ${p.country}`).join("\n"),
    categories: joined(s.where.categories),
    overture_categories: joined(s.where.overture_categories),
    phrases: joined(s.where.phrases),
    pages: joined(s.where.pages),
    evidence: s.evidence || "quotes",
    fit: s.fit,
    angle_1: s.angles?.[0] ?? "",
    angle_2: s.angles?.[1] ?? "",
    daily_volume: String(s.daily_volume),
    stop_when: s.stop_when,
    success: s.success,
  };
}

/**
 * sectionOf reads the editor's fields back into a section. It only checks
 * what JSON cannot carry, a number that is not a whole number; every other
 * rule is the server's.
 */
export function sectionOf(f: Form, webSearch: boolean): { section: Section; errors: Record<string, string> } {
  const errors: Record<string, string> = {};
  const steps: Step[] = [];
  for (const n of [1, 2, 3]) {
    const day = f[`step_${n}_day` as keyof Form].trim();
    const brief = f[`step_${n}_brief` as keyof Form].trim();
    if (!day && !brief) continue;
    if (!whole.test(day)) errors[`step_${n}_day`] = "Enter a whole number of days, 0 or more.";
    steps.push({ StepNo: steps.length + 1, OffsetDays: Number(day), Brief: brief });
  }
  const volume = f.daily_volume.trim();
  if (!whole.test(volume)) errors.daily_volume = "Enter a daily volume from 1 to 50.";
  const section: Section = {
    channel: "email",
    who: f.who.trim(),
    where: {
      places: lines(f.places).map((line) => {
        const at = line.lastIndexOf(",");
        return at < 0 ? { name: line, country: "" } : { name: line.slice(0, at).trim(), country: line.slice(at + 1).trim() };
      }),
      categories: lines(f.categories),
      overture_categories: lines(f.overture_categories),
      phrases: webSearch ? lines(f.phrases) : [],
      pages: lines(f.pages),
    },
    evidence: f.evidence,
    fit: f.fit.trim(),
    angles: [f.angle_1, f.angle_2].map((a) => a.trim()).filter(Boolean),
    steps,
    daily_volume: Number(volume),
    stop_when: f.stop_when.trim(),
    success: f.success.trim(),
  };
  return { section, errors };
}
