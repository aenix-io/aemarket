// The Content section's screens by tab (routes.ts CONTENT_TABS). SalesApp's
// ContentScreen draws the screen of the open tab from here; a tab without an
// entry shows what it will hold. Each screen loads on first use. The
// articles and the editor are added by their own change.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { ContentTab, Route } from "../routes";
import "./content.css";

export interface ContentScreenProps {
  /** route: the whole route, for screens that read more than the id. */
  route: Route;
  /** id: the record of /content/<tab>/<id>, if any. */
  id?: string;
}

export type ContentScreenComponent = LazyExoticComponent<ComponentType<ContentScreenProps>>;

export const CONTENT_SCREENS: Partial<Record<ContentTab, ContentScreenComponent>> = {
  posts: lazy(() => import("./Posts")),
  videos: lazy(() => import("./Videos")),
  channels: lazy(() => import("./Channels")),
};
