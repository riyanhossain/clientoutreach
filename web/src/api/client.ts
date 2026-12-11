import { QueryClient } from "@tanstack/react-query";

/** ApiError is a non-2xx answer: {"error": {"code", "message", "fields"}} (architecture-web §9). */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly fields: Record<string, string> = {},
    message = code,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

interface ErrorBody {
  error?: { code?: string; message?: string; fields?: Record<string, string> };
  setup_needed?: boolean;
}

/**
 * api sends a same-origin request and reads its JSON answer. A 401 means the
 * session is gone, so it leaves for the setup or sign-in screen; a wrong
 * password is the one 401 the sign-in screen answers itself.
 */
export async function api<T = void>(path: string, init?: RequestInit): Promise<T> {
  const url = new URL(path, location.origin);
  if (`${url.pathname}${url.search}` !== path) throw new ApiError(0, "bad_path");

  const res = await fetch(path, {
    ...init,
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", Accept: "application/json", ...init?.headers },
  });
  const text = await res.text();
  const body: unknown = text ? JSON.parse(text) : undefined;
  if (res.ok) return body as T;

  const { error, setup_needed } = (body ?? {}) as ErrorBody;
  const err = new ApiError(res.status, error?.code ?? "unknown", error?.fields, error?.message);
  if (res.status === 401 && err.code !== "bad_credentials") {
    const target = setup_needed ? "/setup" : "/sign-in";
    if (location.pathname !== target) location.assign(target);
  }
  throw err;
}

/** queryClient is the app's one cache: fresh for 10 s, refetched when the window regains focus. */
export const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 10_000, refetchOnWindowFocus: true } },
});
