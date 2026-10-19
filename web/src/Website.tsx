import { lazy, Suspense } from "react";
import { useLocation } from "./navigation";
import { LandingPage } from "./pages/LandingPage";

const AuthenticatedApplication = lazy(
  () => import("./auth/AuthenticatedApplication"),
);

export function Website() {
  const location = useLocation();
  if (location.split("?")[0] === "/") return <LandingPage />;
  return (
    <Suspense fallback={<p>Loading Flywheel…</p>}>
      <AuthenticatedApplication />
    </Suspense>
  );
}
