import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  reactStrictMode: true,
  output: "standalone",
  compress: false,
  async rewrites() {
    const backend = process.env.KUBEDOCK_BACKEND_URL || "http://127.0.0.1:8080";
    return [{ source: "/api/v1/:path*", destination: backend + "/api/v1/:path*" }];
  },
};

export default nextConfig;
