import {
  defineRailway,
  github,
  postgres,
  preserve,
  project,
  service,
} from "railway/iac";

export default defineRailway(() => {
  const database = postgres("Postgres");

  const application = service("Mithril", {
    source: github("drldavis/mithril", {
      branch: "main",
      checkSuites: true,
    }),
    build: {
      builder: "DOCKERFILE",
      dockerfilePath: "Dockerfile",
    },
    start: "./mithril",
    preDeploy: "./migrate",
    healthcheck: "/health",
    healthcheckTimeout: 120,
    deploy: {
      restartPolicyType: "ON_FAILURE",
      restartPolicyMaxRetries: 3,
    },
    env: {
      APP_ENV: "production",
      CLERK_SECRET_KEY: preserve(),
      CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID: "production-v1",
      CREDENTIAL_ENCRYPTION_KEYS: preserve(),
      DATABASE_URL: database.env.DATABASE_URL,
      VITE_CLERK_PUBLISHABLE_KEY: preserve(),
    },
  });

  return project("Mithril", {
    resources: [database, application],
  });
});
