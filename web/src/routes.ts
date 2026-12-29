// The sales module's address: /<screen>[/<id>] plus the filters in the
// query string. Pure; SalesApp pushes and pops these through history.

export type View =
  | "actions"
  | "today"
  | "map"
  | "progress"
  | "companies"
  | "company"
  | "people"
  | "person"
  | "signals"
  | "events"
  | "alumni"
  | "pipeline"
  | "import"
  | "feedback"
  | "sequences"
  | "mailboxes"
  | "attribution"
  | "settings"
  | "access"
  | "help"
  | "crm"
  | "campaigns"
  | "forms"
  | "conferences"
  | "strategy"
  | "content"
  | "ui";

/** SectionView: the sections with their own address, /<view>[/<tab>][/<id>]. */
export type SectionView = "campaigns" | "forms" | "conferences" | "strategy";

const isSectionView = (v: string): v is SectionView => v === "campaigns" || v === "forms" || v === "conferences" || v === "strategy";

export type Tab = Exclude<View, "company" | "person" | "today" | "crm" | SectionView | "content" | "ui">;

export interface Route {
  view: View;
  id?: string;
  /** crm: the CRM screen of /crm/<crm>[/<id>]. */
  crm?: CrmTab;
  /** sub: the tab of a section with its own address, /campaigns/<sub> or
   *  /forms/<sub>; the first tab is left out of the address. */
  sub?: string;
  /** content: the Content screen of /content/<content>[/<id>]. */
  content?: ContentTab;
  query: Record<string, string>;
  /** missing: the address asked for when no page has it; Actions opens
   *  instead and says so. */
  missing?: string;
}

/** The CRM section's screens, as horizontal tabs under /crm/<tab>. */
export type CrmTab = "deals" | "accounts" | "contacts" | "tasks" | "mail" | "dashboards" | "settings";

export const CRM_TABS: readonly { tab: CrmTab; label: string }[] = [
  { tab: "deals", label: "Deals" },
  { tab: "accounts", label: "Companies" },
  { tab: "contacts", label: "People" },
  { tab: "tasks", label: "Tasks" },
  { tab: "mail", label: "Mail" },
  { tab: "dashboards", label: "Dashboards" },
  { tab: "settings", label: "Settings" },
];

/** CRM_ADMIN_TABS: the CRM tabs only admins see. */
export const CRM_ADMIN_TABS: ReadonlySet<CrmTab> = new Set<CrmTab>(["settings"]);

const CRM_SET = new Set<string>(CRM_TABS.map((t) => t.tab));

/** The Content section's screens (docs/design/content.md, "The section"). */
export type ContentTab = "articles" | "editor" | "posts" | "videos" | "channels";

export const CONTENT_TABS: readonly { tab: ContentTab; label: string }[] = [
  { tab: "articles", label: "Articles" },
  { tab: "editor", label: "Editor" },
  { tab: "posts", label: "Posts" },
  { tab: "videos", label: "Videos" },
  { tab: "channels", label: "Channels" },
];

/** CONTENT_ADMIN_TABS: the Content tabs only admins see. */
export const CONTENT_ADMIN_TABS: ReadonlySet<ContentTab> = new Set<ContentTab>(["channels"]);

const CONTENT_SET = new Set<string>(CONTENT_TABS.map((t) => t.tab));

/** CRM_ALIASES: other names of CRM tabs in a typed address. */
const CRM_ALIASES: Record<string, CrmTab> = { companies: "accounts", people: "contacts" };

/** The Email campaigns section (/campaigns/<tab>[/<id>]); a campaign opens
 *  at /campaigns/<id>. */
export type CampaignsTab = "campaigns" | "deliverability" | "sending" | "suppressions";

export const CAMPAIGNS_TABS: readonly { tab: CampaignsTab; label: string; admin?: boolean }[] = [
  { tab: "campaigns", label: "Campaigns" },
  { tab: "deliverability", label: "Deliverability" },
  { tab: "sending", label: "Sending settings" },
  { tab: "suppressions", label: "Suppressions", admin: true },
];

/** The Forms section (/forms/<tab>); a form opens at /forms/<id>. */
export type FormsTab = "forms" | "submissions" | "review";

export const FORMS_TABS: readonly { tab: FormsTab; label: string; admin?: boolean }[] = [
  { tab: "forms", label: "Forms" },
  { tab: "submissions", label: "Submissions" },
  { tab: "review", label: "CFP review" },
];

/** The Strategy section (/strategy/<tab>): the dashboard of the year's
 *  plan, its text, and for those who may write the strategy the month's
 *  facts and the plan file. ?year= picks another year. */
export type StrategyTab = "dashboard" | "document" | "facts" | "plan";

export const STRATEGY_TABS: readonly { tab: StrategyTab; label: string; write?: boolean }[] = [
  { tab: "dashboard", label: "Dashboard" },
  { tab: "document", label: "Document" },
  { tab: "facts", label: "Monthly facts", write: true },
  { tab: "plan", label: "Plan", write: true },
];

/** SECTION_TABS: the tabs of the sections with their own address. The
 *  Conferences section has one screen; a conference opens at
 *  /conferences/<id> with tabs of its own. */
export const SECTION_TABS: Record<SectionView, readonly { tab: string; label: string; admin?: boolean }[]> = {
  campaigns: CAMPAIGNS_TABS,
  forms: FORMS_TABS,
  conferences: [{ tab: "conferences", label: "Conferences" }],
  strategy: STRATEGY_TABS,
};

/** sectionHref: a tab of a section with its own address, or a record in it. */
export function sectionHref(view: SectionView, sub?: string, id?: string, query: Record<string, string> = {}): string {
  return routeHref({ view, sub, id, query });
}

export const TABS: readonly { tab: Tab; label: string }[] = [
  { tab: "actions", label: "Actions" },
  { tab: "map", label: "Map" },
  { tab: "progress", label: "Progress" },
  { tab: "companies", label: "Companies" },
  { tab: "people", label: "People" },
  { tab: "signals", label: "Signals" },
  { tab: "events", label: "Events" },
  { tab: "alumni", label: "Alumni" },
  { tab: "pipeline", label: "Pipeline" },
  { tab: "sequences", label: "Sequences" },
  { tab: "mailboxes", label: "Mailboxes" },
  { tab: "attribution", label: "Attribution" },
  { tab: "feedback", label: "Feedback" },
  { tab: "help", label: "Help" },
  { tab: "import", label: "Import" },
  { tab: "settings", label: "Settings" },
  { tab: "access", label: "Access" },
];

/** The tabs under the header's Admin menu: setup, not daily work. */
export const ADMIN_TABS: ReadonlySet<Tab> = new Set<Tab>(["mailboxes", "import", "settings", "access"]);

/** The sidebar's sections (owner's decision, crm-ux.md 3.1): "Dream 100" holds
 *  the outreach screens and "CRM" the CRM screens, each with its screens as
 *  horizontal tabs; setup screens and Help are single items at the bottom. */
export type SectionId = "dream100" | "crm" | "outreach" | "attribution" | "campaigns" | "forms" | "conferences" | "strategy" | "content" | "mailboxes" | "import" | "settings" | "access" | "help";

/** The Outreach section: the sequences and the mailboxes they send from
 *  (whoever may edit: each connects their own, admins manage all); their
 *  addresses stay /sequences and /mailboxes. */
const OUTREACH = new Set<Tab>(["sequences", "mailboxes"]);
export const OUTREACH_TABS: readonly { tab: Tab; label: string; admin?: boolean; write?: boolean }[] = [
  { tab: "sequences", label: "Sequences" },
  { tab: "mailboxes", label: "Mailboxes", write: true },
];

/** DREAM100_TABS: the outreach screens, in TABS order, without setup and Help. */
export const DREAM100_TABS = TABS.filter((t) => !ADMIN_TABS.has(t.tab) && t.tab !== "help" && !OUTREACH.has(t.tab) && t.tab !== "attribution");

/** BOTTOM_ITEMS: the single screens at the bottom of the sidebar. */
export const BOTTOM_ITEMS: readonly Tab[] = ["import", "settings", "access", "help"];

/** sectionOf: the sidebar section a route belongs to; the UI kit page /ui
 *  belongs to none. */
export function sectionOf(route: Route): SectionId | null {
  if (route.view === "crm" || isSectionView(route.view)) {
    return route.view;
  }
  if (route.view === "content") {
    return "content";
  }
  if (route.view === "ui") {
    return null;
  }
  const tab = tabOf(route.view);
  if (OUTREACH.has(tab)) {
    return "outreach";
  }
  if (tab === "attribution") {
    return "attribution";
  }
  if ((BOTTOM_ITEMS as readonly string[]).includes(tab)) {
    return tab as SectionId;
  }
  return "dream100";
}

export function crmHref(tab: CrmTab, id?: string): string {
  return routeHref({ view: "crm", crm: tab, id, query: {} });
}

export function contentHref(tab: ContentTab, id?: string, query: Record<string, string> = {}): string {
  return routeHref({ view: "content", content: tab, id, query });
}

/** today: the old landing, now a section of Actions; its address still works. */
const LISTS = new Set<string>(["today", "map", "progress", "companies", "people", "signals", "events", "alumni", "pipeline", "feedback", "import", "settings", "sequences", "mailboxes", "attribution", "access", "help"]);

/** SALES_BASE: all screens live at the standalone origin root. */
export const SALES_BASE = "";

/** isSalesPath: whether the page address belongs to the sales module. */
export function isSalesPath(pathname: string): boolean {
  return pathname === SALES_BASE || pathname.startsWith(`${SALES_BASE}/`);
}

export function parseRoute(pathname: string, search: string): Route {
  const query: Record<string, string> = {};
  new URLSearchParams(search).forEach((v, k) => {
    query[k] = v;
  });
  const rest = pathname.startsWith(SALES_BASE) ? pathname.slice(SALES_BASE.length) : pathname;
  const parts = rest.split("/").filter(Boolean);
  if (parts.length === 1 && LISTS.has(parts[0])) {
    return { view: parts[0] as View, query };
  }
  if (parts[0] === "ui" && parts.length === 1) {
    return { view: "ui", query };
  }
  if (parts.length > 0 && isSectionView(parts[0]) && parts.length <= 3) {
    return sectionRoute(parts[0], parts.slice(1), query);
  }
  // Forms and campaigns were CRM tabs; their old addresses still work.
  if (parts[0] === "crm" && (parts[1] === "forms" || parts[1] === "campaigns") && parts.length <= 3) {
    return sectionRoute(parts[1], parts.slice(2), query);
  }
  if (parts[0] === "crm" && parts.length <= 3) {
    if (parts[1] && CRM_ALIASES[parts[1]]) {
      parts[1] = CRM_ALIASES[parts[1]];
    }
    const crm = (parts[1] && CRM_SET.has(parts[1]) ? parts[1] : "deals") as CrmTab;
    if (parts.length === 3 && CRM_SET.has(parts[1])) {
      let id = parts[2];
      try {
        id = decodeURIComponent(id);
      } catch {
        // keep it raw
      }
      return { view: "crm", crm, id, query };
    }
    return { view: "crm", crm, query: parts.length === 1 || CRM_SET.has(parts[1]) ? query : {} };
  }
  if (parts[0] === "content" && parts.length <= 3) {
    const content = (parts[1] && CONTENT_SET.has(parts[1]) ? parts[1] : "articles") as ContentTab;
    if (parts.length === 3 && CONTENT_SET.has(parts[1])) {
      let id = parts[2];
      try {
        id = decodeURIComponent(id);
      } catch {
        // keep it raw
      }
      return { view: "content", content, id, query };
    }
    return { view: "content", content, query: parts.length === 1 || CONTENT_SET.has(parts[1]) ? query : {} };
  }
  if (parts.length === 2 && (parts[0] === "companies" || parts[0] === "people")) {
    let id = parts[1];
    try {
      id = decodeURIComponent(id);
    } catch {
      // keep it raw
    }
    return { view: parts[0] === "companies" ? "company" : "person", id, query };
  }
  return parts.length === 0 ? { view: "actions", query } : { view: "actions", query: {}, missing: `/${parts.join("/")}` };
}

/** isLegacyPath: an address from when forms and campaigns were CRM tabs. */
export function isLegacyPath(pathname: string): boolean {
  return /^\/crm\/(forms|campaigns)(\/|$)/.test(pathname.slice(SALES_BASE.length));
}

function sectionRoute(view: SectionView, rest: string[], query: Record<string, string>): Route {
  const tabs = SECTION_TABS[view];
  const dec = (x: string) => {
    try {
      return decodeURIComponent(x);
    } catch {
      return x;
    }
  };
  if (rest.length === 0) {
    return { view, sub: tabs[0].tab, query };
  }
  if (tabs.some((t) => t.tab === rest[0])) {
    return rest.length === 2 ? { view, sub: rest[0], id: dec(rest[1]), query } : { view, sub: rest[0], query };
  }
  if (rest.length === 1) {
    return { view, sub: tabs[0].tab, id: dec(rest[0]), query };
  }
  return { view, sub: tabs[0].tab, query: {} };
}

export function routeHref(route: Route): string {
  let path = SALES_BASE;
  switch (route.view) {
    case "actions":
      path += "/";
      break;
    case "company":
      path += `/companies/${encodeURIComponent(route.id ?? "")}`;
      break;
    case "person":
      path += `/people/${encodeURIComponent(route.id ?? "")}`;
      break;
    case "crm":
      path += `/crm/${route.crm ?? "deals"}${route.id ? `/${encodeURIComponent(route.id)}` : ""}`;
      break;
    case "campaigns":
    case "forms":
    case "conferences":
    case "strategy": {
      const first = SECTION_TABS[route.view][0].tab;
      const sub = route.sub && route.sub !== first ? `/${route.sub}` : "";
      path += `/${route.view}${sub}${route.id ? `/${encodeURIComponent(route.id)}` : ""}`;
      break;
    }
    case "content":
      path += `/content/${route.content ?? "articles"}${route.id ? `/${encodeURIComponent(route.id)}` : ""}`;
      break;
    default:
      path += `/${route.view}`;
  }
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(route.query)) {
    if (v !== "" && v !== undefined) {
      params.set(k, v);
    }
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

/** withQuery: the same route with some filters set (non-empty) or cleared (""). */
export function withQuery(route: Route, patch: Record<string, string | undefined>): Route {
  const query = { ...route.query };
  for (const [k, v] of Object.entries(patch)) {
    if (v === undefined || v === "") {
      delete query[k];
    } else {
      query[k] = v;
    }
  }
  return { ...route, query };
}

export function tabOf(view: Exclude<View, "crm" | SectionView | "content" | "ui">): Tab;
export function tabOf(view: View): Tab | "crm" | SectionView | "content" | "ui";
export function tabOf(view: View): Tab | "crm" | SectionView | "content" | "ui" {
  if (view === "company") {
    return "companies";
  }
  if (view === "person") {
    return "people";
  }
  if (view === "today") {
    return "actions";
  }
  return view;
}

export function companyHref(id: string): string {
  return routeHref({ view: "company", id, query: {} });
}

export function personHref(id: string): string {
  return routeHref({ view: "person", id, query: {} });
}

/** eventHref: the Events tab with one event marked (?e=). */
export function eventHref(id: string): string {
  return routeHref({ view: "events", query: { e: id } });
}

/** dealUrl: a Pipedrive deal's page under the account's address (state.pipedrive.url). */
export function dealUrl(base: string | undefined, dealId: number | undefined): string | undefined {
  if (!base || !dealId) {
    return undefined;
  }
  return `${base.replace(/\/+$/, "")}/deal/${dealId}`;
}

/** The side panel's address: ?panel=c:<id> for a company, p:<id> for a person. */
export type PanelRef = { kind: "company" | "person"; id: string };

export function parsePanel(v: string | undefined): PanelRef | undefined {
  if (!v || v.length < 3 || v[1] !== ":" || (v[0] !== "c" && v[0] !== "p")) {
    return undefined;
  }
  return { kind: v[0] === "c" ? "company" : "person", id: v.slice(2) };
}

export function panelValue(kind: "company" | "person", id: string): string {
  return `${kind === "company" ? "c" : "p"}:${id}`;
}
