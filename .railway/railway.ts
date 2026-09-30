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
      restartPolicyMaxRetries: 3,
    },
    env: {
      APP_ENV: "production",
      CLERK_SECRET_KEY: preserve(),
      CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID: "production-v1",
      CREDENTIAL_ENCRYPTION_KEYS: preserve(),
      DATABASE_URL: database.env.DATABASE_URL,
      META_APP_ID: preserve(),
      META_APP_SECRET: preserve(),
      META_LOGIN_CONFIG_ID: preserve(),
      META_PARTNER_BUSINESS_ID: preserve(),
      META_PARTNER_SYSTEM_USER_TOKEN: preserve(),
      META_REDIRECT_URI: preserve(),
      VITE_CLERK_PUBLISHABLE_KEY: preserve(),
    },
  });

  return project("Mithril", {
    resources: [database, application],
  });
});
