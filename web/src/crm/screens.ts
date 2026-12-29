// The CRM section's screens by tab (routes.ts CRM_TABS), and the screens
// of the Email campaigns and Forms sections. SalesApp draws the screen of
// the open tab from here; a tab without an entry shows what it will hold.
// Each screen loads on first use.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { CrmTab, Route, SectionView } from "../routes";
import "./crm.css";

export interface CrmScreenProps {
  /** route: the whole route, for screens that read more than the id. */
  route: Route;
  /** id: the record of /crm/<tab>/<id>, if any. */
  id?: string;
}

export type CrmScreenComponent = LazyExoticComponent<ComponentType<CrmScreenProps>>;

export const CRM_SCREENS: Partial<Record<CrmTab, CrmScreenComponent>> = {
  deals: lazy(() => import("./Deals").then((m) => ({ default: m.DealsScreen }))),
  tasks: lazy(() => import("./Tasks")),
  dashboards: lazy(() => import("./Dashboards")),
  accounts: lazy(() => import("./AccountsScreen").then((m) => ({ default: m.CompaniesScreen }))),
  contacts: lazy(() => import("./AccountsScreen").then((m) => ({ default: m.PeopleScreen }))),
  settings: lazy(() => import("./Settings").then((m) => ({ default: m.CrmSettings }))),
  mail: lazy(() => import("./Mail")),
};

/** SECTION_SCREENS: the sections with their own address, /campaigns, /forms, /conferences and /strategy. */
export const SECTION_SCREENS: Record<SectionView, CrmScreenComponent> = {
  campaigns: lazy(() => import("./Campaigns")),
  forms: lazy(() => import("./Forms")),
  conferences: lazy(() => import("./Conferences")),
  strategy: lazy(() => import("../strategy/Strategy")),
};
