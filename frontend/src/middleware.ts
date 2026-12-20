import { NextRequest, NextResponse } from "next/server";

// Standalone builds freeze next.config rewrites before Helm knows the Service name.
export function middleware(request: NextRequest) {
  const backend = process.env.KUBEDOCK_BACKEND_URL;
  if (!backend) return NextResponse.next();

  const destination = new URL(backend);
  destination.pathname = request.nextUrl.pathname;
  destination.search = request.nextUrl.search;
  return NextResponse.rewrite(destination);
}

export const config = { matcher: "/api/v1/:path*" };
