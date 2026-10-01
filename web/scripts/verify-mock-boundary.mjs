import assert from "node:assert/strict";
import { mkdtemp, readdir, readFile, rm } from "node:fs/promises";
import { createServer as createHttpServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath, URL } from "node:url";
import console from "node:console";
import { build, createServer } from "vite";

const root = fileURLToPath(new URL("..", import.meta.url));
const temporaryDirectory = await mkdtemp(join(tmpdir(), "mithril-mock-check-"));
const marker = "MITHRIL_DEVELOPMENT_HTTP_FIXTURES";
let liveServer;
let mockServer;
let reportingServer;
const backend = createHttpServer((_request, response) => {
  response.writeHead(503, { "Content-Type": "application/json" });
  response.end(
    JSON.stringify({
      error: {
        code: "service_unavailable",
        message: "Unavailable",
        request_id: "boundary-check",
      },
    }),
  );
});
const config = {
  root,
  configFile: join(root, "vite.config.ts"),
  logLevel: "silent",
};
try {
  await build({
    ...config,
    mode: "production",
    build: { outDir: temporaryDirectory, emptyOutDir: true },
  });
  const artifacts = await readdir(temporaryDirectory, {
    recursive: true,
    withFileTypes: true,
  });
  for (const artifact of artifacts) {
    if (!artifact.isFile()) continue;
    const content = await readFile(
      join(artifact.parentPath, artifact.name),
      "utf8",
    );
    assert.ok(
      !content.includes(marker),
      "Mock runtime appeared in the production build",
    );
  }
  await assert.rejects(
    build({ ...config, mode: "mock", build: { outDir: temporaryDirectory } }),
    /Mock mode is only available/,
  );
  await assert.rejects(
    build({
      ...config,
      mode: "reporting-mock",
      build: { outDir: temporaryDirectory },
    }),
    /Mock mode is only available/,
  );
  await new Promise((resolve, reject) => {
    backend.once("error", reject);
    backend.listen(0, "127.0.0.1", resolve);
  });
  const upstream = `http://127.0.0.1:${backend.address().port}`;
  liveServer = await createServer({
    ...config,
    mode: "development",
    server: { port: 0, proxy: { "/api": upstream } },
  });
  await liveServer.listen();
  const liveResponse = await globalThis.fetch(
    new URL("/api/v1/connections", liveServer.resolvedUrls.local[0]),
    { headers: { Authorization: "Bearer boundary-check" } },
  );
  assert.equal(liveResponse.status, 503);
  assert.equal(liveResponse.headers.get("X-Mithril-Mock"), null);
  assert.equal((await liveResponse.json()).error.code, "service_unavailable");

  mockServer = await createServer({
    ...config,
    mode: "mock",
    server: { port: 0 },
  });
  await mockServer.listen();
  const mockResponse = await globalThis.fetch(
    new URL("/api/v1/me", mockServer.resolvedUrls.local[0]),
    { headers: { Authorization: "Bearer boundary-check" } },
  );
  assert.equal(mockResponse.status, 200);
  assert.equal(mockResponse.headers.get("X-Mithril-Mock"), marker);
  assert.equal(
    (await mockResponse.json()).tenant.name,
    "Pineapple Carpet Cleaning",
  );
  reportingServer = await createServer({
    ...config,
    mode: "reporting-mock",
    server: { port: 0, proxy: { "/api": upstream } },
  });
  await reportingServer.listen();
  for (const [path, method, body] of [
    ["/api/v1/me", "GET"],
    ["/api/v1/connections", "GET"],
    ["/api/v1/connections/meta/assets", "GET"],
    ["/api/v1/connections/meta/authorize", "POST", "{}"],
    ["/api/v1/connections/square/authorize", "POST", "{}"],
    [
      "/api/v1/connections/meta/selection",
      "PUT",
      '{"ad_account_id":"act_123"}',
    ],
  ]) {
    const response = await globalThis.fetch(
      new URL(path, reportingServer.resolvedUrls.local[0]),
      {
        method,
        body,
        headers: {
          Authorization: "Bearer boundary-check",
          "Content-Type": "application/json",
        },
      },
    );
    assert.equal(response.status, 503);
    assert.equal(response.headers.get("X-Mithril-Mock"), null);
  }
  for (const path of ["dashboard", "payment-issues"]) {
    const response = await globalThis.fetch(
      new URL(
        `/api/v1/${path}?start_date=2026-09-01&end_date=2026-09-30&category=unmatched`,
        reportingServer.resolvedUrls.local[0],
      ),
      { headers: { Authorization: "Bearer boundary-check" } },
    );
    assert.equal(response.status, 200);
    assert.equal(response.headers.get("X-Mithril-Mock"), marker);
  }
  console.log(
    "Verified: live connections with reporting-only mocks, explicit HTTP mocks, production exclusion, mock-build rejection, and no live fallback.",
  );
} finally {
  await reportingServer?.close();
  await mockServer?.close();
  await liveServer?.close();
  await new Promise((resolve) => backend.close(resolve));
  await rm(temporaryDirectory, { recursive: true, force: true });
}
