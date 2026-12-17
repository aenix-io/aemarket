// The Content section's screens by tab (routes.ts CONTENT_TABS). SalesApp's
// ContentScreen draws the screen of the open tab from here; a tab without an
// entry shows what it will hold. Each screen loads on first use.

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

import type { ContentTab, Route } from "../routes";
import "./content.css";
import "./editor.css";

export interface ContentScreenProps {
  /** route: the whole route, for screens that read more than the id. */
  route: Route;
  /** id: the record of /content/<tab>/<id>, if any. */
  id?: string;
}

export type ContentScreenComponent = LazyExoticComponent<ComponentType<ContentScreenProps>>;

export const CONTENT_SCREENS: Partial<Record<ContentTab, ContentScreenComponent>> = {
  articles: lazy(() => import("./Articles")),
  editor: lazy(() => import("./Editor")),
  posts: lazy(() => import("./Posts")),
  videos: lazy(() => import("./Videos")),
  channels: lazy(() => import("./Channels")),
};
