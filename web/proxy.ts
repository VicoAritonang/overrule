import { NextResponse, type NextRequest } from "next/server";

// Same-origin /api calls are forwarded at the network edge to the Go server that
// holds the worlds. The key lets that server trust the visitor address for rate limits.
export function proxy(req: NextRequest) {
  const base = process.env.BACKEND_URL ?? "http://localhost:8080";
  const headers = new Headers(req.headers);
  headers.delete("cookie");
  headers.set("x-overrule-proxy", process.env.PROXY_KEY ?? "");
  headers.set("x-overrule-client", req.headers.get("x-real-ip") ?? req.headers.get("x-forwarded-for")?.split(",")[0].trim() ?? "");
  return NextResponse.rewrite(new URL(req.nextUrl.pathname + req.nextUrl.search, base), { request: { headers } });
}

export const config = { matcher: "/api/:path*" };
