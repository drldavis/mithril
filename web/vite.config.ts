import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

const repositoryRoot = fileURLToPath(new URL("..", import.meta.url));

export default defineConfig(({ mode }) => {
  const environment = loadEnv(mode, repositoryRoot, "VITE_");
  const apiOrigin = environment.VITE_API_ORIGIN ?? "http://localhost:8080";
  const frontendPort = Number.parseInt(environment.VITE_PORT ?? "5173", 10);

  return {
    envDir: repositoryRoot,
    plugins: [react()],
    server: {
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
