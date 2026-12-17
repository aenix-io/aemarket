import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { SalesApp } from "./SalesApp";
// After the app's stylesheets, so the design tokens win over their old values.
import "./ui/tokens.css";

const container = document.getElementById("root");
if (!container) {
  throw new Error("missing #root element");
}

createRoot(container).render(
  <StrictMode>
    <SalesApp />
  </StrictMode>,
);
