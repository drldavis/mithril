import type { Plugin } from "vite";
import { createMockApi } from "./api.ts";
import { mockMarker, scenarios, type MockScenario } from "./fixtures.ts";

export function mockApiPlugin(
  scenario = "current",
  reportingOnly = false,
): Plugin {
  if (!scenarios.includes(scenario as MockScenario))
    throw new Error(`Unknown mock scenario. Choose: ${scenarios.join(", ")}`);
  const respond = createMockApi(scenario as MockScenario);
  return {
    name: mockMarker,
    apply: "serve",
    configureServer(server) {
      server.middlewares.use(async (incoming, outgoing, next) => {
        if (!incoming.url?.startsWith("/api/")) return next();
        const path = new URL(incoming.url, "http://localhost").pathname;
        if (
          reportingOnly &&
          !["/api/v1/dashboard", "/api/v1/payment-issues"].includes(path)
        )
          return next();
        try {
          const chunks: Buffer[] = [];
          for await (const chunk of incoming) chunks.push(Buffer.from(chunk));
          const headers = new Headers();
          for (const [key, value] of Object.entries(incoming.headers)) {
            if (value !== undefined)
              headers.set(key, Array.isArray(value) ? value.join(", ") : value);
          }
          const method = incoming.method ?? "GET";
          const request = new Request(
            `http://${incoming.headers.host}${incoming.url}`,
            {
              method,
              headers,
              ...(method !== "GET" && method !== "HEAD"
                ? { body: Buffer.concat(chunks).toString() }
                : {}),
            },
          );
          const response = await respond(request);
          outgoing.statusCode = response.status;
          response.headers.forEach((value, key) =>
            outgoing.setHeader(key, value),
          );
          outgoing.end(await response.text());
        } catch {
          outgoing.statusCode = 500;
          outgoing.setHeader("Content-Type", "application/json");
          outgoing.end(
            JSON.stringify({
              error: {
                code: "internal_error",
                message: "The development response failed.",
                request_id: "mock-request",
              },
            }),
          );
        }
      });
    },
  };
}
