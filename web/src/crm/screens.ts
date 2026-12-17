// The CRM screens by tab: SalesApp's CrmScreen renders the one of the
// current /crm/<tab>[/<id>]; a tab missing here shows what it will hold.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { CrmTab } from "../routes";
import "./crm.css";

export interface CrmScreenProps {
  /** id: the record of /crm/<tab>/<id>, if any. */
  id?: string;
}

export const CRM_SCREENS: Partial<Record<CrmTab, LazyExoticComponent<ComponentType<CrmScreenProps>>>> = {
  accounts: lazy(() => import("./AccountsScreen").then((m) => ({ default: m.CompaniesScreen }))),
  contacts: lazy(() => import("./AccountsScreen").then((m) => ({ default: m.PeopleScreen }))),
  settings: lazy(() => import("./Settings").then((m) => ({ default: m.CrmSettings }))),
};
