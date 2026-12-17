// The app's own palette commands (crm-ux.md 3.2, 3.3): the Create step that
// C opens (deal, company, person, task), and the server search that finds
// deals, companies, people, forms and campaigns per keystroke.

import { request } from "../api";
import { companyHref, crmHref, personHref, sectionHref } from "../routes";
import { usePalette, useCommands, useRemoteRecords } from "../ui/CommandPalette";
import type { Command, CommandKind, RecentItem } from "../ui/palette";
import { useShortcut } from "../ui/Shortcuts";

export interface SearchHit {
  kind: "deal" | "company" | "person" | "form" | "campaign";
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
  }
  return "/";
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
    detail: h.detail,
    found: true,
    run: ({ alt }) => navigate(recordHref(h.kind, id, alt)),
    actions: () => [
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

export function AppCommands({ navigate, canWrite }: { navigate: (href: string) => void; canWrite: boolean }) {
  const palette = usePalette();
  useCommands(() => {
    const own = createCommands(navigate, canWrite);
    if (!own.length || !palette) {
      return own;
    }
    const step = createStep([]);
    return [...own, { ...step, id: "create:menu", label: "Create…", shortcut: "c", steps: () => createStep(palette.registry.all()).steps?.() ?? [] }];
  });
  useRemoteRecords({
    search: async (q, kinds, signal) => (await searchRecords(q, kinds, signal)).map((h) => hitCommand(h, navigate)),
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
