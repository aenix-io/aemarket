// The assistant's REST and streaming client (docs/design/assistant.md,
// "HTTP"). Both products serve the same routes under /api/assistant.

import { parseSSE } from "./logic";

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

export interface Status {
  connected: boolean;
  model?: string;
  product: string;
  suggestions: string[];
  catalog: Catalog;
  can_write: boolean;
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
  payload: unknown;
  status: "pending" | "applied" | "discarded";
  change_id?: string;
  at: string;
}

export interface Block {
  type: string;
  text?: string;
  id?: string;
  name?: string;
  input?: unknown;
  is_error?: boolean;
}

export interface Turn {
  role: "user" | "assistant";
  blocks: Block[];
}

export interface Conversation {
  id: string;
  title: string;
  created: string;
  updated: string;
  turns: Turn[];
  proposals: Proposal[];
}

export interface ConversationBrief {
  id: string;
  title: string;
  updated: string;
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
  conversations: () => call<{ conversations: ConversationBrief[] }>("GET", "/conversations").then((r) => r.conversations),
  conversation: (id: string) => call<Conversation>("GET", `/conversations/${encodeURIComponent(id)}`),
  deleteConversation: (id: string) => call<unknown>("DELETE", `/conversations/${encodeURIComponent(id)}`),
  apply: (conv: string, id: string) => call<{ proposal: Proposal; change: Change }>("POST", `/conversations/${encodeURIComponent(conv)}/proposals/${encodeURIComponent(id)}/apply`, {}),
  discard: (conv: string, id: string) => call<{ proposal: Proposal }>("POST", `/conversations/${encodeURIComponent(conv)}/proposals/${encodeURIComponent(id)}/discard`, {}),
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

export type AskEvent =
  | { event: "conversation"; data: { id: string; title: string } }
  | { event: "text"; data: { delta: string } }
  | { event: "tool"; data: { id: string; name: string; label: string; status: "running" | "done" | "failed" } }
  | { event: "proposal"; data: Proposal }
  | { event: "done"; data: { conversation: string } }
  | { event: "error"; data: { detail: string } };

/** ask posts a question and calls on for every event of the streamed
 *  answer; it resolves when the stream ends. */
export async function ask(input: { conversation?: string; text: string; route?: string }, on: (e: AskEvent) => void, signal?: AbortSignal): Promise<void> {
  const r = await fetch(`${ASSISTANT_API}/ask`, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
    body: JSON.stringify(input),
    signal,
  });
  if (!r.ok || !r.body) {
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
  const reader = r.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) {
      break;
    }
    buf += dec.decode(value, { stream: true });
    const { events, rest } = parseSSE(buf);
    buf = rest;
    for (const e of events) {
      on(e as AskEvent);
    }
  }
  const { events } = parseSSE(buf + "\n\n");
  for (const e of events) {
    on(e as AskEvent);
  }
}
