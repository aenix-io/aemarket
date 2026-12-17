// The CRM screens by tab, loaded when first opened. SalesApp's CrmScreen
// draws the one for the current tab, or says the tab is not built yet.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { CrmTab, Route } from "../routes";

export const CRM_SCREENS: Partial<Record<CrmTab, LazyExoticComponent<ComponentType<{ route: Route }>>>> = {
  deals: lazy(() => import("./Deals").then((m) => ({ default: m.DealsScreen }))),
};
