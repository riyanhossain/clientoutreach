/** Area is a place a campaign hunts in, as POST places/find answers it. */
export interface Area {
  country: string;
  name: string;
  osm_area_id: number;
  bbox?: number[];
}

export interface StepRow {
  day: string;
  brief: string;
}

export interface VariantRow {
  name: string;
  brief: string;
  active: boolean;
}

/** CampaignForm is the campaign as entered, so a refused save keeps every value. */
export interface CampaignForm {
  name: string;
  segment: string;
  channel: string;
  status: string;
  dailyCap: string;
  minScore: string;
  areas: Area[];
  categories: string[];
  phrases: string[];
  steps: StepRow[];
  variants: VariantRow[];
  countries: string[];
}

/** StoredSource is a saved campaign's source, kept where the form does not offer it. */
export interface StoredSource {
  source: string;
  source_config?: Record<string, unknown>;
}

/** maxSteps is campaign.Save's limit. */
export const maxSteps = 3;

export const segments = [
  { value: "A", label: "A. Weak website" },
  { value: "B", label: "B. Asking for a developer" },
  { value: "C", label: "C. Agency needing capacity" },
];

/** categoryExamples are common OpenStreetMap tags, offered as suggestions. */
export const categoryExamples = [
  "amenity=dentist", "amenity=veterinary", "amenity=restaurant", "amenity=cafe", "shop=optician",
  "shop=hairdresser", "office=lawyer", "office=accountant", "craft=plumber", "craft=electrician",
  "leisure=fitness_centre", "tourism=hotel",
];

export function newCampaignForm(channel: string | null): CampaignForm {
  const blank = { name: "", status: "draft", areas: [], categories: [], phrases: [], steps: [], variants: [], countries: [] };
  if (channel === "linkedin") return { ...blank, segment: "B", channel: "linkedin", dailyCap: "10", minScore: "0" };
  return { ...blank, segment: "A", channel: "email", dailyCap: "5", minScore: "50" };
}

interface SavedCampaign {
  name: string;
  segment: string;
  channel: string;
  status: string;
  daily_cap: number;
  min_score: number;
  source: string;
  source_config?: Record<string, unknown>;
  countries: { code: string }[];
  steps: { offset_days: number; brief: string }[];
  variants: VariantRow[];
}

export function formOf(c: SavedCampaign): CampaignForm {
  const cfg = c.source_config ?? {};
  const list = <T>(key: string) => (Array.isArray(cfg[key]) ? (cfg[key] as T[]) : []);
  const mapSource = c.source === "osm" || c.source === "web";
  return {
    name: c.name, segment: c.segment, channel: c.channel || "email", status: c.status,
    dailyCap: String(c.daily_cap), minScore: String(c.min_score),
    areas: mapSource ? list<Area>("areas") : [],
    categories: mapSource ? list<string>("categories") : [],
    phrases: c.source === "posts" ? list<string>("phrases") : [],
    steps: c.steps.map((s) => ({ day: String(s.offset_days), brief: s.brief })),
    variants: c.variants.map(({ name, brief, active }) => ({ name, brief, active })),
    countries: c.countries.map((country) => country.code),
  };
}

export function addArea(areas: Area[], area: Area): Area[] {
  return areas.some((a) => a.osm_area_id === area.osm_area_id) ? areas : [...areas, area];
}

export function removeAt<T>(list: T[], i: number): T[] {
  return list.filter((_, j) => j !== i);
}

export function setAt<T>(list: T[], i: number, value: T): T[] {
  const out = [...list];
  out[i] = value;
  return out;
}

export function canAddStep(steps: StepRow[]): boolean {
  return steps.length < maxSteps;
}

export function addStep(steps: StepRow[]): StepRow[] {
  return canAddStep(steps) ? [...steps, { day: steps.length === 0 ? "0" : "", brief: "" }] : steps;
}

/** textRows are the entered values with one blank row to type into, up to max rows and at least min. */
export function textRows(values: string[], max: number, min: number): string[] {
  const rows = [...values];
  if (rows.length < max && (rows.length === 0 || rows[rows.length - 1] !== "")) rows.push("");
  while (rows.length < min) rows.push("");
  return rows;
}

const wholeNumber = /^-?\d+$/;

function filled(values: string[]): string[] {
  return values.map((v) => v.trim()).filter((v) => v !== "");
}

/**
 * source is where the campaign's leads come from, as the old form decided it:
 * LinkedIn hunts posts, a strategy's own source stays, and areas or
 * categories hunt map data, keeping the rest of a stored map config.
 */
function source(f: CampaignForm, stored: StoredSource | undefined): StoredSource {
  if (f.channel === "linkedin") return { source: "posts", source_config: { phrases: filled(f.phrases) } };
  if (stored && !["osm", "manual", "posts"].includes(stored.source)) return stored;
  const categories = filled(f.categories);
  if (f.areas.length === 0 && categories.length === 0) return { source: "manual", source_config: {} };
  const base = stored?.source === "osm" ? stored.source_config : { evidence: "site_check" };
  return { source: "osm", source_config: { ...base, areas: f.areas, categories } };
}

/** saveBody is the form as the campaign API takes it, with what cannot be read in errors. */
export function saveBody(f: CampaignForm, stored: StoredSource | undefined) {
  const errors: Record<string, string> = {};
  if (!wholeNumber.test(f.dailyCap.trim())) errors.daily_cap = "Enter a whole number.";
  if (!wholeNumber.test(f.minScore.trim())) errors.min_score = "Enter a whole number.";
  const steps = f.steps.filter((s) => s.day.trim() !== "" || s.brief.trim() !== "");
  if (steps.some((s) => !wholeNumber.test(s.day.trim()))) errors.steps = "Enter the day of each email as a whole number.";
  const body = {
    name: f.name, segment: f.segment, channel: f.channel, status: f.status,
    daily_cap: Number(f.dailyCap), min_score: Number(f.minScore), countries: f.countries,
    ...source(f, stored),
    steps: steps.map((s) => ({ offset_days: Number(s.day), brief: s.brief })),
    variants: f.variants.filter((v) => v.name.trim() !== "" || v.brief.trim() !== ""),
  };
  return { body, errors };
}

const dayNumber = /^\d+$/;

/** stepWhen says when step i goes, from the days entered; nothing while a day it needs is not a whole number. */
export function stepWhen(steps: StepRow[], i: number): string {
  const day = steps[i].day.trim();
  if (!dayNumber.test(day)) return "";
  if (i === 0) return Number(day) === 0 ? "Goes at the next free time" : "";
  const before = steps[i - 1].day.trim();
  if (!dayNumber.test(before)) return "";
  const gap = Number(day) - Number(before);
  return `${gap} ${gap === 1 ? "day" : "days"} after email ${i}`;
}

export type CampaignTab = "sequence" | "angles" | "who" | "trust" | "phrases";

/** campaignTabs are the campaign page's tabs: an email campaign's, or a LinkedIn one's. */
export function campaignTabs(email: boolean): { id: CampaignTab; label: string }[] {
  return email
    ? [{ id: "sequence", label: "Sequence" }, { id: "angles", label: "Angles" }, { id: "who", label: "Who and where" }, { id: "trust", label: "Trust" }]
    : [{ id: "who", label: "Who to contact" }, { id: "phrases", label: "Phrases" }, { id: "angles", label: "Angles" }];
}

/** shownErrors are the fields a tab shows its own message beneath. */
export const shownErrors = ["name", "segment", "channel", "status", "daily_cap", "min_score", "phrases", "categories", "countries", "steps", "variants"];

/** tabOf is the tab holding a field the server names, or undefined for a field no tab shows. */
export function tabOf(field: string): CampaignTab | undefined {
  if (field === "steps") return "sequence";
  if (field === "variants") return "angles";
  if (field === "phrases") return "phrases";
  return shownErrors.includes(field) ? "who" : undefined;
}

/** tabFromAddress is the ?tab= value when it names one of tabs, otherwise the first tab. */
export function tabFromAddress(tabs: { id: CampaignTab }[], param: string | null): CampaignTab {
  return tabs.find((t) => t.id === param)?.id ?? tabs[0].id;
}
