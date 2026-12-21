// The app's own palette commands (crm-ux.md 3.2, 3.3): the Create step that
// C opens (deal, company, person, task), and the server search that finds
// deals, companies, people, forms, campaigns, playbooks and articles per
// keystroke.

import { request } from "../api";
import { companyHref, contentHref, crmHref, personHref, routeHref, sectionHref } from "../routes";
import { BOARD_KEYWORDS, BOARD_LABEL, BOARDS } from "./dashboard";
import { SECTIONS } from "./settingsSections";
import { usePalette, useCommands, useRemoteRecords } from "../ui/CommandPalette";
import { KIND_WORD, type Command, type CommandKind, type RecentItem } from "../ui/palette";
import { useShortcut } from "../ui/Shortcuts";

export interface SearchHit {
  kind: "deal" | "company" | "person" | "form" | "campaign" | "playbook" | "article";
  id: string;
  label: string;
  detail?: string;
}

/** searchRecords asks GET /api/crm/search. */
export function searchRecords(q: string, kinds: string[], signal?: AbortSignal): Promise<SearchHit[]> {
  const p = new URLSearchParams({ q, limit: "20" });
  if (kinds.length) {
    p.set("kind", kinds.join(","));
  }
  return request<SearchHit[]>("GET", `/api/crm/search?${p}`, undefined, signal ? (u, i) => fetch(u, { ...i, signal }) : undefined);
}

/** recordHref: where a record of each kind opens (Dream 100 dossiers for
 *  companies and people, as the rest of the palette does). */
export function recordHref(kind: string, id: string, panel = false): string {
  switch (kind) {
    case "deal":
      return panel ? `${crmHref("deals")}?deal=${encodeURIComponent(id)}` : crmHref("deals", id);
    case "company":
      return panel ? crmHref("accounts", id) : companyHref(id);
    case "person":
      return panel ? crmHref("contacts", id) : personHref(id);
    case "form":
      return sectionHref("forms", undefined, id);
    case "campaign":
      return sectionHref("campaigns", undefined, id);
    case "playbook":
      return routeHref({ view: "sequences", query: { part: "playbooks", pb: id } });
    case "article":
      return contentHref("editor", id);
  }
  return "/";
}

/** RECORD_ACTIONS: what Tab lists on a record in the results, each run on
 *  the record's page through ?do= without opening it first. */
const RECORD_ACTIONS: { id: string; label: string; icon: Command["icon"]; verb: string; kinds: string[] }[] = [
  { id: "call", label: "Log call", icon: "phone", verb: "Log call on", kinds: ["deal", "company", "person"] },
  { id: "note", label: "Add note", icon: "note", verb: "Add note to", kinds: ["deal", "company", "person"] },
  { id: "file", label: "Attach file", icon: "attach", verb: "Attach file to", kinds: ["deal", "company", "person"] },
  { id: "task", label: "New task", icon: "check", verb: "New task on", kinds: ["deal", "company", "person"] },
  { id: "stage", label: "Move stage", icon: "arrow-right", verb: "Move the stage of", kinds: ["deal"] },
];

/** actionHref: the record's page that runs an action on arrival. */
export function actionHref(kind: string, id: string, action: string): string {
  const base = kind === "deal" ? crmHref("deals", id) : kind === "company" ? crmHref("accounts", id) : crmHref("contacts", id);
  return `${base}?do=${encodeURIComponent(action)}`;
}

/** recordActions: the actions on a record, for Tab in the palette. */
export function recordActions(kind: string, id: string, navigate: (href: string) => void): Command[] {
  return RECORD_ACTIONS.filter((a) => a.kinds.includes(kind)).map((a) => ({
    id: `${kind}:${id}:do:${a.id}`,
    label: a.label,
    icon: a.icon,
    kind: "command" as const,
    run: () => navigate(actionHref(kind, id, a.id)),
  }));
}

/** ACTION_QUERY reads a query that names an action and a record: "log
 *  call on the Equinix deal", "attach file to Acme". */
const ACTION_QUERY = /^\s*(log (?:a )?call|add (?:a )?note|attach (?:a )?files?|upload (?:a )?files?|new task|add (?:a )?task|move (?:the )?stage)(?:\s+(?:on|to|for|at|of|in))?(?:\s+the)?\s+(.+?)(?:\s+(deal|company|person))?\s*$/i;

/** actionQuery splits such a query: the action, what to search for and
 *  the kind named; null for an ordinary query. */
export function actionQuery(q: string): { action: string; rest: string; kind?: string } | null {
  const m = ACTION_QUERY.exec(q);
  if (!m || !m[2].trim()) {
    return null;
  }
  const verb = m[1].toLowerCase();
  const action = verb.includes("call") ? "call" : verb.includes("note") ? "note" : verb.includes("file") ? "file" : verb.includes("task") ? "task" : "stage";
  return { action, rest: m[2].trim(), kind: action === "stage" ? "deal" : m[3]?.toLowerCase() };
}

/** actionHits turns the records found for such a query into commands that
 *  run the action on each: "Log call on Equinix PoC". */
export function actionHits(a: { action: string }, hits: SearchHit[], navigate: (href: string) => void): Command[] {
  const def = RECORD_ACTIONS.find((x) => x.id === a.action);
  if (!def) {
    return [];
  }
  return hits
    .filter((h) => def.kinds.includes(h.kind))
    .sort((x, y) => (x.kind === "deal" ? 0 : 1) - (y.kind === "deal" ? 0 : 1))
    .map((h) => ({
      id: `act:${a.action}:${h.kind}:${h.id}`,
      label: `${def.verb} ${h.label}`,
      detail: [KIND_WORD[h.kind as CommandKind] ?? h.kind, detailOf(h)].filter(Boolean).join(" · "),
      icon: def.icon,
      kind: "command" as const,
      found: true,
      run: () => navigate(actionHref(h.kind, h.id, a.action)),
    }));
}

/** detailOf: a hit's detail without the kind the server may lead it with
 *  ("deal · open · Equinix"), since the kind is shown on its own. */
function detailOf(h: { kind: string; detail?: string }): string {
  const d = h.detail ?? "";
  const lead = `${h.kind} · `;
  return d.toLowerCase().startsWith(lead) ? d.slice(lead.length) : d === h.kind ? "" : d;
}

/** hitCommand turns a search hit (or a Recent entry) into a palette
 *  command; ids match the local ones ("company:<id>"), so a record is
 *  listed once. */
export function hitCommand(h: { kind: string; id: string; label: string; detail?: string }, navigate: (href: string) => void): Command {
  const id = h.id.includes(":") ? h.id.slice(h.id.indexOf(":") + 1) : h.id;
  return {
    id: `${h.kind}:${id}`,
    kind: h.kind as CommandKind,
    label: h.label,
    detail: detailOf(h) || undefined,
    found: true,
    run: ({ alt }) => navigate(recordHref(h.kind, id, alt)),
    actions: () => [
      ...recordActions(h.kind, id, navigate),
      { id: `${h.kind}:${id}:open`, label: "Open the full page", icon: "expand", run: () => navigate(recordHref(h.kind, id)) },
      ...(h.kind === "deal" || h.kind === "company" || h.kind === "person"
        ? [{ id: `${h.kind}:${id}:crm`, label: h.kind === "deal" ? "Open on the board" : "Open the CRM record", icon: "sidebar" as const, run: () => navigate(recordHref(h.kind, id, true)) }]
        : []),
    ],
  };
}

/** createCommands: what the Create step lists everywhere; a record page
 *  adds its own ("Note on Acme") as context commands with create: true. */
export function createCommands(navigate: (href: string) => void, canWrite: boolean): Command[] {
  if (!canWrite) {
    return [];
  }
  return [
    { id: "create:deal", label: "New deal", kind: "command", icon: "deal", create: true, keywords: ["create deal", "add deal"], run: () => navigate(`${crmHref("deals")}?new=1`) },
    { id: "create:company", label: "New company", kind: "command", icon: "company", create: true, keywords: ["create company", "add company"], run: () => navigate(`${crmHref("accounts")}?new=1`) },
    { id: "create:person", label: "New person", kind: "command", icon: "person", create: true, keywords: ["create person", "add person", "new contact"], run: () => navigate(`${crmHref("contacts")}?new=1`) },
    { id: "create:task", label: "New task", kind: "command", icon: "check", create: true, keywords: ["create task", "add task", "reminder"], run: () => navigate(`${crmHref("tasks")}?new=1`) },
  ];
}

/** createStep: the Create menu as a palette step: the open record's
 *  create commands first, then the global ones. */
export function createStep(all: Command[]): Command {
  const items = [...all.filter((c) => c.create && c.context), ...all.filter((c) => c.create && !c.context)].map((c) => ({ ...c, context: false }));
  return { id: "create", label: "Create", icon: "plus", kind: "command", keywords: ["new", "add"], placeholder: "What to create", steps: () => items };
}

/** screenCommands: screens and reports the sections' tabs do not name,
 *  so the palette finds them by name: each dashboard ("forecast"), the
 *  import, and the CRM's settings sections ("trash", "settings fields"). */
export function screenCommands(navigate: (href: string) => void, canWrite: boolean, canAdmin: boolean): Command[] {
  const boards: Command[] = BOARDS.map((b) => ({
    id: `report:${b}`,
    label: `Dashboards › ${BOARD_LABEL[b]}`,
    kind: "nav",
    icon: "chart",
    keywords: [BOARD_LABEL[b], `${BOARD_LABEL[b]} report`, `${BOARD_LABEL[b]} dashboard`, ...BOARD_KEYWORDS[b], "report", "dashboards"],
    run: () => navigate(b === "overview" ? crmHref("dashboards") : `${crmHref("dashboards")}?board=${b}`),
  }));
  const imports: Command[] = canWrite
    ? [
        { id: "import:csv", label: "Import CSV", kind: "command", icon: "file", keywords: ["import", "upload csv", "import people", "import companies", "booth scans", "spreadsheet"], run: () => navigate(routeHref({ view: "import", query: {} })) },
        { id: "import:apollo", label: "Import from Apollo", kind: "command", icon: "file", keywords: ["import", "apollo export"], run: () => navigate(routeHref({ view: "import", query: { source: "apollo" } })) },
      ]
    : [];
  const settings: Command[] = canAdmin
    ? SECTIONS.map((s) => ({
        id: `crm-settings:${s.id}`,
        label: `CRM settings › ${s.label}`,
        // nav, not setting: each opens a screen, and it competes with the
        // reports by name in Go to ("trash" must not open a report)
        kind: "nav",
        icon: s.id === "trash" ? "trash" : s.id === "activity" ? "undo" : "settings",
        keywords: [s.label, `settings ${s.label}`, `crm settings ${s.label}`],
        run: () => navigate(`${crmHref("settings")}?section=${s.id}`),
      }))
    : [];
  return [...boards, ...imports, ...settings];
}

export function AppCommands({ navigate, canWrite, canAdmin = false }: { navigate: (href: string) => void; canWrite: boolean; canAdmin?: boolean }) {
  const palette = usePalette();
  useCommands(() => screenCommands(navigate, canWrite, canAdmin));
  useCommands(() => {
    const own = createCommands(navigate, canWrite);
    if (!own.length || !palette) {
      return own;
    }
    const step = createStep([]);
    return [...own, { ...step, id: "create:menu", label: "Create…", shortcut: "c", steps: () => createStep(palette.registry.all()).steps?.() ?? [] }];
  });
  useRemoteRecords({
    search: async (q, kinds, signal) => {
      // "Log call on the Equinix deal": the records found for the rest,
      // with the action ready on each, before the plain results.
      const act = canWrite ? actionQuery(q) : null;
      if (act) {
        const [hits, plain] = await Promise.all([searchRecords(act.rest, act.kind ? [act.kind] : ["deal", "company", "person"], signal), searchRecords(q, kinds, signal)]);
        return [...actionHits(act, hits, navigate), ...plain.map((h) => hitCommand(h, navigate))];
      }
      return (await searchRecords(q, kinds, signal)).map((h) => hitCommand(h, navigate));
    },
    revive: (r: RecentItem) => hitCommand(r, navigate),
  });
  useShortcut(
    "c",
    () => {
      if (palette) {
        palette.open(createStep(palette.registry.all()));
      }
    },
    { label: "Create a deal, company, person, task or note", group: "Global", enabled: canWrite },
  );
  return null;
}

/** useCreateCommand puts the open screen's own "New …" at the top of the
 *  Create step (C) and of the palette's context commands. */
export function useCreateCommand(id: string, label: string, run: () => void, enabled = true, icon: Command["icon"] = "plus") {
  useCommands(() => (enabled ? [{ id: `create:here:${id}`, label, icon, kind: "command", context: true, create: true, run }] : []));
}
