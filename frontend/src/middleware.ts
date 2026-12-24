import { NextRequest, NextResponse } from "next/server";

import { legacyRoutes } from "./lib/navigation";

// Standalone builds freeze next.config rewrites before Helm knows the Service name.
export function middleware(request: NextRequest) {
  const legacy = legacyRoutes[request.nextUrl.pathname];
  if (legacy) {
    const target = new URL(legacy, request.url);
    request.nextUrl.searchParams.forEach((value, key) => {
      if (!target.searchParams.has(key)) target.searchParams.append(key, value);
    });
    return NextResponse.redirect(target, 308);
  }
  const backend = process.env.KUBEDOCK_BACKEND_URL;
  if (!backend || !request.nextUrl.pathname.startsWith("/api/v1/")) return NextResponse.next();

  const destination = new URL(backend);
  destination.pathname = request.nextUrl.pathname;
  destination.search = request.nextUrl.search;
  return NextResponse.rewrite(destination);
}

export const config = { matcher: ["/api/v1/:path*", "/approvals", "/governance/:path*", "/settings/:path*"] };
