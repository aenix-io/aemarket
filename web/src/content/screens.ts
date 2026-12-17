// The Content section's screens by tab (routes.ts CONTENT_TABS), as
// crm/screens.ts has the CRM's. ContentScreen draws the screen of the open
// tab from here; a tab without an entry says what it will hold. Each screen
// loads on first use.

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
  articles: lazy(() => import("./Articles")),
  editor: lazy(() => import("./Editor")),
};

/** CONTENT_PLACEHOLDERS: what the tabs that are not built yet will hold. */
export const CONTENT_PLACEHOLDERS: Record<ContentTab, string> = {
  articles: "Articles, their stages, languages and publications will be listed here.",
  editor: "An article's text will be edited here.",
  posts: "Posts for LinkedIn, X, Telegram and the other channels will be written and scheduled here.",
  videos: "Videos with their titles, descriptions and subtitles for each channel will be managed here.",
  channels: "The accounts the posts and videos are published to will be connected here.",
};
