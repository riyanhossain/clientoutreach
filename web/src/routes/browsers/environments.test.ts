import { expect, test } from "vitest";
import {
  accountNote,
  actionsToday,
  envFinding,
  joinNames,
  listFinding,
  listTotals,
  slotOf,
  turnOf,
  when,
  type Account,
  type Environment,
} from "./environments";

const now = new Date(2026, 11, 10, 11, 44);
const at = (d: number, h: number, m: number) => new Date(2026, 11, d, h, m).toISOString();

function account(state: Account["state"], more: Partial<Account> = {}): Account {
  return {
    network: "linkedin",
    label: "LinkedIn",
    state,
    stop_reason: "",
    terms_accepted_at: at(2, 17, 20),
    signed_in_at: null,
    live_at: null,
    stopped_at: null,
    ramp_day: 0,
    ramp_days: 14,
    caps: { comment: 0, connect: 0, message: 0 },
    full_caps: { comment: 10, connect: 10, message: 15 },
    read_limits: { search: 10, inbox: 48 },
    ...more,
  };
}

function env(name: string, more: Partial<Environment> = {}): Environment {
  return { slot: 1, name, running: true, sample: null, rx_bytes: 0, tx_bytes: 0, agents: [], turn: null, accounts: [], ...more };
}

const agent = (name: string, comments: number, connects: number, messages: number) => ({
  id: `ag_${name.length}`,
  name,
  comments,
  connects,
  messages,
});

test.each([
  ["/browsers/3", 3],
  ["/browsers/5/view", 5],
  ["/browsers/6", null],
  ["/browsers/0", null],
  ["/browsers/1%2F..%2Fagents", null],
  ["/browsers/12", null],
  ["/agents/ag_7k2m9x4qpz3c", null],
])("slotOf(%s) is %s", (path, want) => expect(slotOf(path)).toBe(want));

test.each([
  [[], ""],
  [["A"], "A"],
  [["A", "B"], "A and B"],
  [["A", "B", "C"], "A, B and C"],
])("joinNames(%j)", (names, want) => expect(joinNames(names)).toBe(want));

test("when says today, another day, or a dash", () => {
  expect(when(at(10, 10, 48), now)).toBe("today, 10:48");
  expect(when(at(2, 17, 20), now)).toBe("Wed 2 Dec, 17:20");
  expect(when(null, now)).toBe("—");
});

test("today's actions add up across the agents and say who did them", () => {
  const e = env("Studio browser", { agents: [agent("Web clients, Austin", 3, 1, 2), agent("Accounting firm leads", 2, 0, 2)] });
  expect(actionsToday(e)).toEqual({
    used: { comment: 5, connect: 1, message: 4 },
    by: { comment: "Web clients, Austin: 3, Accounting firm leads: 2", connect: "Web clients, Austin: 1", message: "Web clients, Austin: 2, Accounting firm leads: 2" },
  });
});

test("a live account's note counts the shared caps and the ramp", () => {
  const e = env("Studio browser", { agents: [agent("A", 3, 1, 2), agent("B", 2, 1, 2)] });
  const live = account("live", { ramp_day: 8, caps: { comment: 6, connect: 6, message: 9 } });
  expect(accountNote(live, e, now)).toBe("5 of 6 comments, 2 of 6 requests, 4 of 9 messages today · ramp day 8 of 14");
  expect(accountNote({ ...live, ramp_day: 15 }, e, now)).toMatch(/· full caps$/);
});

test("stopped, reading-only and signed-out accounts say what to do next", () => {
  const e = env("Founder browser");
  expect(accountNote(account("stopped", { stopped_at: at(10, 10, 48) }), e, now)).toBe(
    `Stopped today, 10:48 · sign in through the browser view, then press "I've signed in"`,
  );
  expect(accountNote(account("read_only", { signed_in_at: at(10, 9, 22) }), e, now)).toBe(
    "Sign-in checked today, 09:22 · reading posts and inbox only",
  );
  expect(accountNote(account("signed_out"), e, now)).toBe("Terms accepted Wed 2 Dec, 17:20 · sign in to begin");
});

test("the turn names the agent, the owner, or says it is free", () => {
  expect(turnOf(env("S", { turn: { owner: false, agent_id: "ag_1", agent_name: "Accounting firm leads" } })).label).toBe(
    "Accounting firm leads has the turn",
  );
  expect(turnOf(env("S", { turn: { owner: true } }))).toMatchObject({ label: "You're in the view", owner: true });
  expect(turnOf(env("S", { running: false })).note).toBe("Browser is stopped");
});

const four = [
  env("Studio browser", {
    sample: { at: at(10, 11, 43), mem_bytes: 310 * 2 ** 20, cpu_milli: 9 },
    accounts: [account("live")],
    turn: { owner: false, agent_name: "Accounting firm leads" },
  }),
  env("Founder browser", {
    sample: { at: at(10, 11, 43), mem_bytes: 285 * 2 ** 20, cpu_milli: 2 },
    accounts: [account("stopped", { stop_reason: "login" })],
  }),
  env("Clinic browser", {
    sample: { at: at(10, 11, 43), mem_bytes: 290 * 2 ** 20, cpu_milli: 4 },
    accounts: [account("read_only")],
    turn: { owner: true },
  }),
  env("Agency browser", { running: false, accounts: [account("signed_out")] }),
];

test("the list's totals count running browsers, memory, accounts and turns", () => {
  expect(listTotals(four, 5)).toEqual({
    running: 3,
    freeNote: "1 place free of 5",
    mem: 885 * 2 ** 20,
    cpu: 15,
    live: 1,
    accountsNote: "1 reading only, 1 signed out, 1 stopped",
    turns: 2,
    turnsNote: "Accounting firm leads has the turn · you're in Clinic browser",
  });
  expect(listTotals([], 5)).toMatchObject({ freeNote: "5 places free of 5", accountsNote: "No accounts added yet", turns: 0 });
});

test("the list's finding names the first stopped account", () => {
  expect(listFinding(four, 5)).toBe(
    "4 of 5 browsers set up; 3 running and using 885 MB of memory. LinkedIn is stopped on Founder browser and waiting for you to sign in again.",
  );
  expect(listFinding([], 5)).toMatch(/^No browsers set up yet/);
});

test("one environment's finding says who it runs for and each account's state", () => {
  const e = env("Studio browser", {
    agents: [agent("A", 0, 0, 0), agent("B", 0, 0, 0)],
    accounts: [account("live", { ramp_day: 8 })],
    turn: { owner: false, agent_name: "B" },
  });
  expect(envFinding(e)).toBe("Running and shared by 2 agents. LinkedIn is live on ramp day 8 of 14. B has the turn.");
  expect(envFinding(env("Agency browser", { running: false, accounts: [account("stopped", { stop_reason: "verification" })] }))).toBe(
    "Stopped. LinkedIn is stopped (asked for a verification step) and waiting for you to sign in again.",
  );
});
