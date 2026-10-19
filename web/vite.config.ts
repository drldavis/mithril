import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

const repositoryRoot = fileURLToPath(new URL("..", import.meta.url));

export default defineConfig(async ({ command, mode }) => {
  const mockMode = mode === "mock" || mode === "reporting-mock";
  if (command === "build" && mockMode) {
    throw new Error("Mock mode is only available for the development server");
  }
  const mockPlugins =
    command === "serve" && mockMode
      ? [
          (await import("./mocks/vitePlugin.ts")).mockApiPlugin(
            process.env.MITHRIL_MOCK_SCENARIO,
            mode === "reporting-mock",
          ),
        ]
      : [];
  const environment = loadEnv(mode, repositoryRoot, "VITE_");
  const apiOrigin = environment.VITE_API_ORIGIN ?? "http://localhost:8080";
  const frontendPort = Number.parseInt(environment.VITE_PORT ?? "5173", 10);

  if (
    command === "build" &&
    (environment.VITE_CLERK_PUBLISHABLE_KEY === undefined ||
      environment.VITE_CLERK_PUBLISHABLE_KEY.trim() === "")
  ) {
    throw new Error(
      "VITE_CLERK_PUBLISHABLE_KEY is required for production builds",
    );
  }

  return {
    envDir: repositoryRoot,
    plugins: [tailwindcss(), react(), ...mockPlugins],
    server: {
      host: "127.0.0.1",
      port: frontendPort,
      proxy: {
        "/api": apiOrigin,
        "/health": apiOrigin,
      },
    },
    test: {
      environment: "jsdom",
      globals: true,
      setupFiles: ["./src/test/setup.ts"],
    },
  };
});
