import { describe, expect, it } from "vitest";
import {
  addArea,
  addStep,
  type CampaignForm,
  campaignTabs,
  canAddStep,
  formOf,
  newCampaignForm,
  removeAt,
  saveBody,
  setAt,
  shownErrors,
  stepWhen,
  tabFromAddress,
  tabOf,
  textRows,
} from "./campaign-form";

const austin = { country: "US", name: "Austin, Texas", osm_area_id: 3600113314, bbox: [-98, 30, -97, 31] };
const boston = { country: "US", name: "Boston", osm_area_id: 3602315704 };

function form(patch: Partial<CampaignForm>): CampaignForm {
  return { ...newCampaignForm(null), name: "Example dentists", ...patch };
}

describe("area list", () => {
  it("adds a found area once and removes one by position", () => {
    const areas = addArea(addArea([], austin), boston);
    expect(areas.map((a) => a.name)).toEqual(["Austin, Texas", "Boston"]);
    expect(addArea(areas, austin)).toHaveLength(2);
    expect(removeAt(areas, 0)).toEqual([boston]);
  });
});

describe("step list", () => {
  it("adds up to three steps, the first on day 0, and edits or removes any", () => {
    let steps = addStep([]);
    expect(steps).toEqual([{ day: "0", brief: "" }]);
    steps = addStep(addStep(steps));
    expect(steps).toHaveLength(3);
    expect(canAddStep(steps)).toBe(false);
    expect(addStep(steps)).toHaveLength(3);
    steps = setAt(steps, 1, { day: "4", brief: "Follow up" });
    expect(removeAt(steps, 0)).toEqual([{ day: "4", brief: "Follow up" }, { day: "", brief: "" }]);
  });

  it("drops blank rows and numbers the rest from 1", () => {
    const steps = [{ day: "0", brief: "Open" }, { day: "", brief: "" }, { day: "5", brief: "Close" }];
    const out = saveBody(form({ steps }), undefined);
    expect(out.errors).toEqual({});
    expect(out.body.steps).toEqual([{ offset_days: 0, brief: "Open" }, { offset_days: 5, brief: "Close" }]);
  });

  it("refuses a day that is not a whole number, as today", () => {
    const out = saveBody(form({ steps: [{ day: "soon", brief: "Open" }] }), undefined);
    expect(out.errors.steps).toBe("Enter the day of each email as a whole number.");
  });
});

describe("text rows", () => {
  it("keeps one blank row to type into, up to the maximum", () => {
    expect(textRows([], 10, 3)).toEqual(["", "", ""]);
    expect(textRows(["amenity=dentist"], 99, 1)).toEqual(["amenity=dentist", ""]);
    expect(textRows(["a", ""], 99, 1)).toEqual(["a", ""]);
    expect(textRows(Array(10).fill("p"), 10, 3)).toHaveLength(10);
  });
});

describe("save body", () => {
  it("saves areas and categories as an osm source and keeps the rest of a stored config", () => {
    const stored = { source: "osm", source_config: { areas: [austin], categories: [], evidence: "quotes", fit: "Old sites" } };
    const out = saveBody(form({ areas: [austin, boston], categories: ["amenity=dentist", " ", ""] }), stored);
    expect(out.body.source).toBe("osm");
    expect(out.body.source_config).toEqual({
      areas: [austin, boston], categories: ["amenity=dentist"], evidence: "quotes", fit: "Old sites",
    });
  });

  it("saves a campaign with no areas or categories as manual", () => {
    expect(saveBody(form({}), undefined).body).toMatchObject({ source: "manual", source_config: {} });
  });

  it("saves phrases as a posts source for LinkedIn", () => {
    const out = saveBody(form({ channel: "linkedin", phrases: ["need a website", "", " "] }), undefined);
    expect(out.body).toMatchObject({ source: "posts", source_config: { phrases: ["need a website"] } });
  });

  it("keeps a strategy's own source untouched", () => {
    const stored = { source: "web", source_config: { pages: ["https://example.com/jobs"] } };
    expect(saveBody(form({ categories: ["amenity=cafe"] }), stored).body).toMatchObject(stored);
  });

  it("refuses a cap or score that is not a whole number, and drops blank angles", () => {
    const out = saveBody(form({ dailyCap: "five", minScore: "", variants: [{ name: "", brief: "", active: true }] }), undefined);
    expect(out.errors).toEqual({ daily_cap: "Enter a whole number.", min_score: "Enter a whole number." });
    expect(out.body.variants).toEqual([]);
  });
});

describe("campaign defaults", () => {
  it("starts an email campaign and a LinkedIn one as today", () => {
    expect(newCampaignForm(null)).toMatchObject({ segment: "A", channel: "email", status: "draft", dailyCap: "5", minScore: "50" });
    expect(newCampaignForm("linkedin")).toMatchObject({ segment: "B", channel: "linkedin", dailyCap: "10", minScore: "0" });
  });

  it("reads a saved campaign's areas, categories, phrases and steps", () => {
    const f = formOf({
      name: "Example", segment: "A", channel: "email", status: "active", daily_cap: 5, min_score: 50,
      source: "osm", source_config: { areas: [austin], categories: ["amenity=dentist"] },
      countries: [{ code: "US" }], steps: [{ offset_days: 0, brief: "Open" }], variants: [{ name: "default", brief: "", active: true }],
    });
    expect(f).toMatchObject({ areas: [austin], categories: ["amenity=dentist"], countries: ["US"], steps: [{ day: "0", brief: "Open" }] });
  });
});

describe("step timing", () => {
  const steps = [{ day: "0", brief: "" }, { day: "4", brief: "" }, { day: "10", brief: "" }];

  it("each step after the first says how many days after the one before it it goes", () => {
    expect(stepWhen(steps, 1)).toBe("4 days after email 1");
    expect(stepWhen(steps, 2)).toBe("6 days after email 2");
    expect(stepWhen([{ day: "0", brief: "" }, { day: "1", brief: "" }], 1)).toBe("1 day after email 1");
  });

  it("a first step on day 0 goes at the next free time", () => {
    expect(stepWhen(steps, 0)).toBe("Goes at the next free time");
    expect(stepWhen([{ day: " 0 ", brief: "" }], 0)).toBe("Goes at the next free time");
    expect(stepWhen([{ day: "3", brief: "" }], 0)).toBe("");
  });

  it("a step whose day is not a whole number says nothing about when it goes", () => {
    const odd = [{ day: "0", brief: "" }, { day: "soon", brief: "" }, { day: "9", brief: "" }];
    expect(stepWhen(odd, 1)).toBe("");
    expect(stepWhen(odd, 2)).toBe("");
    expect(stepWhen([{ day: "", brief: "" }], 0)).toBe("");
    expect(stepWhen([{ day: "0", brief: "" }, { day: "2.5", brief: "" }], 1)).toBe("");
  });
});

describe("campaign tabs", () => {
  it("a field error marks the tab that holds its field", () => {
    const email = campaignTabs(true).map((t) => t.id);
    const linkedin = campaignTabs(false).map((t) => t.id);
    for (const field of shownErrors) {
      const tab = tabOf(field);
      expect(tab, field).toBeDefined();
      expect([...email, ...linkedin], field).toContain(tab);
    }
    expect(tabOf("steps")).toBe("sequence");
    expect(tabOf("variants")).toBe("angles");
    expect(tabOf("phrases")).toBe("phrases");
    expect(tabOf("countries")).toBe("who");
    expect(tabOf("form")).toBeUndefined();
  });

  it("a tab in the address that is not in the list opens the first tab", () => {
    const email = campaignTabs(true);
    expect(tabFromAddress(email, "angles")).toBe("angles");
    expect(tabFromAddress(email, "phrases")).toBe("sequence");
    expect(tabFromAddress(email, "../x")).toBe("sequence");
    expect(tabFromAddress(email, null)).toBe("sequence");
    expect(tabFromAddress(campaignTabs(false), "sequence")).toBe("who");
  });

  it("lists the tabs each channel shows", () => {
    expect(campaignTabs(true).map((t) => t.label)).toEqual(["Sequence", "Angles", "Who and where", "Trust"]);
    expect(campaignTabs(false).map((t) => t.label)).toEqual(["Who to contact", "Phrases", "Angles"]);
  });
});
