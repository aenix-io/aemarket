// The CRM section's screens by tab (routes.ts CRM_TABS). SalesApp's
// CrmScreen draws the screen of the open tab from here; a tab without an
// entry shows what it will hold. Each screen loads on first use.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { CrmTab, Route } from "../routes";

export type CrmScreenComponent = LazyExoticComponent<ComponentType<{ route: Route }>>;

export const CRM_SCREENS: Partial<Record<CrmTab, CrmScreenComponent>> = {
  tasks: lazy(() => import("./Tasks")),
  dashboards: lazy(() => import("./Dashboards")),
};
