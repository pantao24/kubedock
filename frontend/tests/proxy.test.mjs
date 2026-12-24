import assert from "node:assert/strict";
import test from "node:test";
import nextConfig from "../next.config.ts";

test("API rewrites target IPv4 loopback by default and respect the backend override", async (t) => {
  const original = process.env.KUBEDOCK_BACKEND_URL;
  t.after(() => {
    if (original === undefined) delete process.env.KUBEDOCK_BACKEND_URL;
    else process.env.KUBEDOCK_BACKEND_URL = original;
  });

  delete process.env.KUBEDOCK_BACKEND_URL;
  assert.deepEqual(await nextConfig.rewrites(), [
    { source: "/api/v1/:path*", destination: "http://127.0.0.1:8080/api/v1/:path*" },
  ]);

  process.env.KUBEDOCK_BACKEND_URL = "http://kubedock-api:8080";
  assert.deepEqual(await nextConfig.rewrites(), [
    { source: "/api/v1/:path*", destination: "http://kubedock-api:8080/api/v1/:path*" },
  ]);
});
