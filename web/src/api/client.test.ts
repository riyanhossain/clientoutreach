import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, ApiError } from "./client";

const assign = vi.fn();

function answer(status: number, body?: unknown) {
  const fetch = vi.fn().mockResolvedValue(
    new Response(body === undefined ? null : JSON.stringify(body), { status }),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

beforeEach(() => {
  assign.mockReset();
  vi.stubGlobal("location", { origin: "http://localhost", pathname: "/agents", assign });
});
afterEach(() => vi.unstubAllGlobals());

test("a 401 with setup_needed goes to the setup screen", async () => {
  answer(401, { error: { code: "signed_out" }, setup_needed: true });
  await expect(api("/api/auth/me")).rejects.toBeInstanceOf(ApiError);
  expect(assign).toHaveBeenCalledWith("/setup");
});

test("any other 401 goes to the sign-in screen", async () => {
  answer(401, { error: { code: "signed_out" } });
  await expect(api("/api/overview")).rejects.toMatchObject({ status: 401, code: "signed_out" });
  expect(assign).toHaveBeenCalledWith("/sign-in");
});

test("a wrong password is answered by the screen, not a redirect", async () => {
  answer(401, { error: { code: "bad_credentials" } });
  await expect(api("/api/auth/sign-in", { method: "POST", body: "{}" })).rejects.toMatchObject({
    code: "bad_credentials",
  });
  expect(assign).not.toHaveBeenCalled();
});

test("a 401 on the screen it would go to does not reload it", async () => {
  vi.stubGlobal("location", { origin: "http://localhost", pathname: "/sign-in", assign });
  answer(401, { error: { code: "signed_out" }, setup_needed: false });
  await expect(api("/api/auth/me")).rejects.toBeInstanceOf(ApiError);
  expect(assign).not.toHaveBeenCalled();
});

test("field errors come back on the ApiError", async () => {
  answer(422, { error: { code: "invalid", fields: { password: "Use 12 to 256 characters." } } });
  const err = await api("/api/auth/setup", { method: "POST", body: "{}" }).catch((e: unknown) => e);
  expect(err).toMatchObject({
    status: 422,
    code: "invalid",
    fields: { password: "Use 12 to 256 characters." },
  });
  expect(assign).not.toHaveBeenCalled();
});

test("sends JSON with same-origin credentials and reads JSON back", async () => {
  const fetch = answer(200, { email: "owner@example.com" });
  await expect(api<{ email: string }>("/api/auth/me")).resolves.toEqual({ email: "owner@example.com" });
  const [path, init] = fetch.mock.calls[0] as [string, RequestInit];
  expect(path).toBe("/api/auth/me");
  expect(init.credentials).toBe("same-origin");
  expect(new Headers(init.headers).get("Content-Type")).toBe("application/json");
});

test("rejects paths that normalize and still accepts ordinary paths", async () => {
  const fetch = answer(200, { agents: [] });

  await expect(api("/api/agents/ag_aaaaaaaaaaaa/../ag_bbbbbbbbbbbb/approvals")).rejects.toMatchObject({
    status: 0,
    code: "bad_path",
  });
  expect(fetch).not.toHaveBeenCalled();

  await expect(api("/api/agents/ag_aaaaaaaaaaaa/approvals")).resolves.toEqual({ agents: [] });
  expect(fetch).toHaveBeenCalledOnce();
});

test("an empty answer resolves to undefined", async () => {
  answer(204);
  await expect(api("/api/auth/sign-out", { method: "POST" })).resolves.toBeUndefined();
});
