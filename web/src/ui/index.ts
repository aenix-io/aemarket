// The CRM UI kit (docs/design/crm-ux.md section 14). Screens import from
// here; the stylesheet comes with it.

import "./ui.css";

export * from "./types";
export * from "./icons";
export * from "./keys";
export * from "./Shortcuts";
export * from "./overlay";
export * from "./Overlay";
export * from "./undo";
export * from "./Toast";
export * from "./palette";
export * from "./CommandPalette";
export * from "./AppShell";
export * from "./primitives";
export * from "./Frames";
export * from "./dates";
export * from "./money";
export * from "./fields";
export * from "./FieldEditor";
export * from "./Select";
export * from "./DatePicker";
export * from "./MoneyInput";
export * from "./drag";
export * from "./useDrag";
export * from "./table";
export * from "./ViewBar";
export * from "./DataTable";
export * from "./board";
export * from "./Board";
export * from "./SidePanel";
export * from "./layout";
export * from "./RecordFields";
export * from "./timeline";
export * from "./Timeline";
export * from "./Unsaved";
export * from "./AccountMenu";
export { AssistantProvider, useAssistant, useMySpace, useScreenPrefs, type AssistantApi } from "./assistant/context";
export { AssistantButton, usePersonalShell } from "./assistant/shell";
export { orderFields, personalSections, myRoute, dashboardHref } from "./assistant/logic";
export { assistantApi, type Space as AssistantSpace, type Prefs as AssistantPrefs, type Status as AssistantStatus } from "./assistant/api";
