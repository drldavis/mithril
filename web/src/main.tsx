import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Website } from "./Website";
import "./styles.css";

const root = document.getElementById("root");

if (root === null) {
  throw new Error("Application root is missing");
}

createRoot(root).render(
  <StrictMode>
    <Website />
  </StrictMode>,
);
