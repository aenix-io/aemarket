// The assistant's REST client (docs/design/assistant.md, "HTTP"). Both
// products serve the same routes under /api/assistant.

export const ASSISTANT_API = "/api/assistant";

export interface Option {
  id: string;
  label: string;
}

export interface ScreenFilter {
  id: string;
  label: string;
  values: Option[];
}

export interface Screen {
  id: string;
  label: string;
  filters?: ScreenFilter[];
  columns?: Option[];
  fields?: Option[];
}

export interface EventDef {
  id: string;
  label: string;
  fields: Option[];
}

export interface Catalog {
  sections: Option[];
  landings: Option[];
  screens: Screen[];
  events: EventDef[];
}

export interface PromptInfo {
  name: string;
  title: string;
  description: string;
}

export interface Status {
  product: string;
  title: string;
  catalog: Catalog;
  can_write: boolean;
  admin: boolean;
  /** mcp_url: the MCP endpoint the user's Claude connects to, when the
   *  server knows its public address. */
  mcp_url?: string;
  /** pending: proposals waiting for the user. */
  pending: number;
  prompts: PromptInfo[];
}

export interface Filter {
  field: string;
  op: string;
  value?: unknown;
}

export interface Column {
  field: string;
  label?: string;
  format?: string;
}

export interface Widget {
  id: string;
  kind: "kpi" | "chart" | "table" | "list";
  title: string;
  size?: "s" | "m" | "l";
  source: { tool: string; args?: Record<string, unknown>; path?: string };
  filters?: Filter[];
  group_by?: string;
  agg?: string;
  field?: string;
  chart?: string;
  x?: string;
  columns?: Column[];
  sort?: string;
  desc?: boolean;
  limit?: number;
  format?: string;
  link?: string;
}

export interface Dashboard {
  id: string;
  name: string;
  pinned: boolean;
  filters: Filter[];
  widgets: Widget[];
  by?: string;
  updated?: string;
}

export interface ScreenPrefs {
  filters?: Record<string, string>;
  columns?: string[];
  field_order?: string[];
}

export interface Prefs {
  landing?: string;
  hidden: string[];
  pinned: string[];
  density?: "comfortable" | "compact" | "";
  screens: Record<string, ScreenPrefs>;
}

export interface Rule {
  id: string;
  name: string;
  event: string;
  conditions: Filter[];
}

export interface Change {
  id: string;
  at: string;
  summary: string;
  kind: string;
  target?: string;
  undone: boolean;
  by_assistant: boolean;
  undoable: boolean;
}

export interface Space {
  dashboards: Dashboard[];
  prefs: Prefs;
  rules: Rule[];
  changes: Change[];
}

export const EMPTY_SPACE: Space = { dashboards: [], prefs: { hidden: [], pinned: [], screens: {} }, rules: [], changes: [] };

export interface Point {
  key: string;
  value: number;
  link?: string;
}

export interface TableRow {
  cells: Record<string, unknown>;
  link?: string;
}

export interface WidgetData {
  id: string;
  kind: Widget["kind"];
  title: string;
  size?: string;
  format?: string;
  chart?: string;
  value?: number;
  text?: string;
  link?: string;
  points?: Point[];
  columns?: Column[];
  rows?: TableRow[];
  total: number;
  error?: string;
}

export interface Proposal {
  id: string;
  kind: string;
  summary: string;
  reason?: string;
  details?: string[];
  payload: unknown;
  status: "pending" | "applied" | "discarded" | "withdrawn";
  change_id?: string;
  note?: string;
  at: string;
  decided?: string;
}

export interface Alert {
  id: string;
  at: string;
  rule: string;
  title: string;
  link?: string;
  read: boolean;
}

export class AssistantError extends Error {
  status: number;
  constructor(status: number, detail: string) {
    super(detail);
    this.status = status;
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(ASSISTANT_API + path, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? { Accept: "application/json" } : { Accept: "application/json", "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!r.ok) {
    let detail = `The server answered ${r.status}.`;
    try {
      const j = (await r.json()) as { detail?: string };
      if (j.detail) {
        detail = j.detail;
      }
    } catch {
      // the status says enough
    }
    throw new AssistantError(r.status, detail);
  }
  return (await r.json()) as T;
}

export const assistantApi = {
  status: () => call<Status>("GET", "/status"),
  space: () => call<Space>("GET", "/space"),
  proposals: (status?: Proposal["status"]) => call<{ proposals: Proposal[] }>("GET", `/proposals${status ? `?status=${status}` : ""}`).then((r) => r.proposals),
  apply: (id: string) => call<{ proposal: Proposal; change: Change }>("POST", `/proposals/${encodeURIComponent(id)}/apply`, {}),
  discard: (id: string, reason = "") => call<{ proposal: Proposal }>("POST", `/proposals/${encodeURIComponent(id)}/discard`, { reason }),
  saveDashboard: (d: Dashboard) => call<Space>("PUT", `/dashboards/${encodeURIComponent(d.id)}`, d),
  deleteDashboard: (id: string) => call<Space>("DELETE", `/dashboards/${encodeURIComponent(id)}`),
  orderDashboards: (ids: string[]) => call<Space>("POST", "/dashboards/order", { ids }),
  dashboardData: (id: string) => call<{ widgets: WidgetData[] }>("GET", `/dashboards/${encodeURIComponent(id)}/data`).then((r) => r.widgets),
  setPrefs: (prefs: Prefs, summary: string) => call<Space>("PUT", "/prefs", { prefs, summary }),
  deleteRule: (id: string) => call<Space>("DELETE", `/rules/${encodeURIComponent(id)}`),
  undo: (id: string) => call<Space>("POST", `/changes/${encodeURIComponent(id)}/undo`, {}),
  alerts: () => call<{ alerts: Alert[]; unread: number }>("GET", "/alerts"),
  readAlerts: (ids: string[] = []) => call<unknown>("POST", "/alerts/read", { ids }),
};
