export class ApiError extends Error {
  constructor(msg: string, public status: number) { super(msg); }
}

export function token(): string {
  const k = "overrule.token";
  try {
    let t = localStorage.getItem(k);
    if (!t) { t = crypto.randomUUID() + crypto.randomUUID(); localStorage.setItem(k, t); }
    return t;
  } catch { return "private-browsing-" + (globalThis.__ov ??= Math.random().toString(36).slice(2) + Math.random().toString(36).slice(2)); }
}
declare global { var __ov: string | undefined }

export async function api<T = Record<string, unknown>>(path: string, body?: unknown): Promise<T> {
  let r: Response;
  try {
    r = await fetch("/api" + path, { method: body === undefined ? "GET" : "POST", headers: { "Content-Type": "application/json", "X-Learner": token() }, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch { throw new ApiError("We cannot reach the simulator. Check your connection and try again.", 0); }
  const d = await r.json().catch(() => null);
  if (!r.ok) throw new ApiError(d?.error ?? "The server did not answer properly. Please try again.", r.status);
  return d as T;
}

export const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, "0")}`;
export const msg = (e: unknown) => (e instanceof Error ? e.message : "Something went wrong. Please try again.");
