import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ClerkProvider } from "@clerk/react";
import { ClerkApplication } from "./auth/ClerkApplication";
import "./styles.css";

const root = document.getElementById("root");

if (root === null) {
  throw new Error("Application root is missing");
}

const publishableKey = import.meta.env.VITE_CLERK_PUBLISHABLE_KEY;

if (publishableKey === undefined || publishableKey.trim() === "") {
  throw new Error("VITE_CLERK_PUBLISHABLE_KEY is required");
}

createRoot(root).render(
  <StrictMode>
    <ClerkProvider
      publishableKey={publishableKey}
      localization={{
        signIn: {
          start: {
            title: "Sign in to Flywheel",
            subtitle: "Welcome back! Please sign in to continue.",
          },
        },
      }}
    >
      <ClerkApplication />
    </ClerkProvider>
  </StrictMode>,
);
