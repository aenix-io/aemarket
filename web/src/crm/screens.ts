// The screens of the CRM section by tab (/crm/<tab>[/<id>]) and of the
// Email campaigns and Forms sections; each is a lazy chunk. SalesApp's
// CrmScreen keeps its placeholder for the CRM tabs not built yet.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { CrmTab, Route } from "../routes";

export interface CrmScreenProps {
  route: Route;
}

type Screen = LazyExoticComponent<ComponentType<CrmScreenProps>>;

export const CRM_SCREENS: Partial<Record<CrmTab, Screen>> = {
  mail: lazy(() => import("./Mail")),
};

/** SECTION_SCREENS: the sections with their own address, /campaigns and /forms. */
export const SECTION_SCREENS: Record<"campaigns" | "forms", Screen> = {
  campaigns: lazy(() => import("./Campaigns")),
  forms: lazy(() => import("./Forms")),
};
