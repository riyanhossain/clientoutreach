import { expect, test } from "vitest";
import { formOf, type Page, type Section, sectionOf, shown, type Version, versionIn } from "./sections";

const section: Section = {
  channel: "email",
  who: "Owner-run dental clinics",
  where: {
    places: [{ name: "Austin, Texas", country: "US", osm_area_id: 3600113314 }],
    categories: ["healthcare=dentist"],
    overture_categories: null,
    phrases: ["dentist austin"],
    pages: ["https://clinics.example.com/directory"],
  },
  evidence: "quotes",
  fit: "Phone-only booking.",
  angles: ["Quote their booking line."],
  steps: [
    { StepNo: 1, OffsetDays: 0, Brief: "Open." },
    { StepNo: 2, OffsetDays: 4, Brief: "Follow up." },
  ],
  daily_volume: 20,
  stop_when: "Any reply",
  success: "Positive replies",
};

test("a section round-trips through the editor's fields", () => {
  const form = formOf(section);
  expect(form.places).toBe("Austin, Texas, US");
  expect(form.step_2_day).toBe("4");
  expect(form.step_3_day).toBe("");
  const { section: back, errors } = sectionOf(form, true);
  expect(errors).toEqual({});
  expect(back).toEqual({ ...section, where: { ...section.where, places: [{ name: "Austin, Texas", country: "US" }], overture_categories: [] } });
});

test("a place splits at its last comma, and one without a country is sent for the server to refuse", () => {
  const form = { ...formOf(section), places: "Austin, Texas, United States\n\n  Leeds  " };
  expect(sectionOf(form, true).section.where.places).toEqual([
    { name: "Austin, Texas", country: "United States" },
    { name: "Leeds", country: "" },
  ]);
});

test("empty step rows are skipped and the rest are numbered in order", () => {
  const form = { ...formOf(section), step_2_day: "", step_2_brief: "", step_3_day: "9", step_3_brief: "Last." };
  expect(sectionOf(form, true).section.steps).toEqual([
    { StepNo: 1, OffsetDays: 0, Brief: "Open." },
    { StepNo: 2, OffsetDays: 9, Brief: "Last." },
  ]);
});

test("a day or volume that is not a whole number is named under its field", () => {
  const form = { ...formOf(section), step_2_day: "four", daily_volume: "2.5" };
  expect(sectionOf(form, true).errors).toEqual({
    step_2_day: "Enter a whole number of days, 0 or more.",
    daily_volume: "Enter a daily volume from 1 to 50.",
  });
});

test("without web search no search phrases are sent", () => {
  expect(sectionOf(formOf(section), false).section.where.phrases).toEqual([]);
});

test("two empty angles send none, and a second angle alone is kept", () => {
  expect(sectionOf({ ...formOf(section), angle_1: " " }, true).section.angles).toEqual([]);
  expect(sectionOf({ ...formOf(section), angle_1: "", angle_2: "B" }, true).section.angles).toEqual(["B"]);
});

const v = (id: number, status: string): Version => ({
  id,
  version: id,
  status,
  status_label: status,
  origin: "",
  summary: "",
  dictated_text: "",
  fail_reason: "",
  missing: [],
  section,
});
const page = (candidate: Version | null, approved: Version | null): Page => ({
  has_brief: true,
  web_search: false,
  lead: "",
  rest: "",
  candidate,
  approved,
  history: [],
});

test.each([
  ["a proposal beside the approved version", page(v(2, "proposed"), v(1, "approved")), [2, 1]],
  ["a proposal alone", page(v(1, "proposed"), null), [1]],
  ["the approved version while the next is written", page(v(2, "writing"), v(1, "approved")), [1]],
  ["the approved version when the next failed", page(v(2, "failed"), v(1, "approved")), [1]],
  ["nothing while the first is written", page(v(1, "writing"), null), []],
  ["nothing without any version", page(null, null), []],
])("the section card shows %s", (_, p, ids) => {
  expect(shown(p).map((x) => x.id)).toEqual(ids);
});

test.each([
  ["/agents/ag_aaaaaaaaaaaa/strategy/7", "", "7"],
  ["/agents/ag_aaaaaaaaaaaa/strategy/7/edit", "/edit", "7"],
  ["/agents/ag_aaaaaaaaaaaa/strategy/7/edit", "", null],
  ["/agents/ag_aaaaaaaaaaaa/strategy/..%2F..%2Fauth", "", null],
])("versionIn(%s, %j) is %s", (path, suffix, want) => expect(versionIn(path, suffix)).toBe(want));
