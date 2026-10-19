import { SignIn } from "@clerk/react";
import { App } from "../App";
import { useClerkSession } from "./ClerkSession";

export function ClerkApplication() {
  const session = useClerkSession();
  return (
    <App
      session={session}
      signIn={
        <SignIn
          routing="hash"
          forceRedirectUrl="/app"
          signUpForceRedirectUrl="/app"
        />
      }
    />
  );
}
