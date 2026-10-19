import { ClerkProvider } from "@clerk/react";
import { ClerkApplication } from "./ClerkApplication";

export default function AuthenticatedApplication() {
  const publishableKey = import.meta.env.VITE_CLERK_PUBLISHABLE_KEY;
  if (publishableKey === undefined || publishableKey.trim() === "") {
    throw new Error("VITE_CLERK_PUBLISHABLE_KEY is required");
  }
  return (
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
  );
}
