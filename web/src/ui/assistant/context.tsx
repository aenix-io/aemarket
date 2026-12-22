// The assistant's provider (docs/design/assistant.md): the status, the
// user's space (dashboards, preferences, rules, changes), the proposals
// their own Claude made and their alerts, the panel's open state and the
// shell's navigation. AppProviders mounts it, so every product on the kit
// gets the Assistant button, ⌘., the palette's assistant commands, the
// inbox panel, "My space" in the sidebar and the /my pages.

import { createContext, lazy, Suspense, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { useCommands } from "../CommandPalette";
import type { Command } from "../palette";
import { useShortcut } from "../Shortcuts";
import { assistantApi, AssistantError, EMPTY_SPACE, type Prefs, type Space, type Status } from "./api";
import { MY_BASE } from "./logic";

const Panel = lazy(() => import("./Panel"));

export interface AssistantApi {
  /** enabled: the product serves the assistant to this user. */
  enabled: boolean;
  status: Status | null;
  space: Space;
  /** loaded: the space has been read from the server. */
  loaded: boolean;
  unread: number;
  /** pending: proposals from the user's Claude waiting for Apply or Discard. */
  pending: number;
  open: boolean;
  /** openPanel shows the inbox panel, on the alerts tab when asked. */
  openPanel: (tab?: "proposals" | "alerts") => void;
  closePanel: () => void;
  /** tab: the panel's tab to open on. */
  tab: "proposals" | "alerts";
  setSpace: (s: Space) => void;
  reloadSpace: () => Promise<void>;
  /** reloadInbox reads the pending count and the unread alerts again. */
  reloadInbox: () => Promise<void>;
  setUnread: (n: number) => void;
  setPending: (n: number) => void;
  /** navigate: the shell's, set by AppShell. */
  navigate: (to: string) => void;
  bindNavigate: (nav: (to: string) => void) => void;
  /** activate: the shell is up; the status is read then, once. */
  activate: () => void;
  /** savePrefs writes the user's preferences and records the change. */
  savePrefs: (p: Prefs, summary: string) => Promise<void>;
}

const Ctx = createContext<AssistantApi | null>(null);

export function useAssistant(): AssistantApi | null {
  return useContext(Ctx);
}

/** useMySpace: the user's space, empty outside the provider. */
export function useMySpace(): Space {
  return useContext(Ctx)?.space ?? EMPTY_SPACE;
}

/** useScreenPrefs: one screen's defaults for the user (filters by id,
 *  columns and field order), empty when none are set. */
export function useScreenPrefs(screen: string): { filters: Record<string, string>; columns: string[]; fieldOrder: string[]; loaded: boolean } {
  const ctx = useContext(Ctx);
  const s = ctx?.space.prefs.screens?.[screen];
  return useMemo(() => ({ filters: s?.filters ?? {}, columns: s?.columns ?? [], fieldOrder: s?.field_order ?? [], loaded: !!ctx?.loaded }), [s, ctx?.loaded]);
}

const INBOX_POLL_MS = 60_000;

export function AssistantProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status | null>(null);
  const [enabled, setEnabled] = useState(false);
  const [space, setSpaceState] = useState<Space>(EMPTY_SPACE);
  const [loaded, setLoaded] = useState(false);
  const setSpace = useCallback((s: Space) => {
    setSpaceState(s);
    setLoaded(true);
  }, []);
  const [unread, setUnread] = useState(0);
  const [pending, setPending] = useState(0);
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState<"proposals" | "alerts">("proposals");
  const [active, setActive] = useState(false);
  const navRef = useRef<(to: string) => void>((to) => window.location.assign(to));

  const reloadSpace = useCallback(async () => {
    setSpace(await assistantApi.space());
  }, [setSpace]);
  const reloadInbox = useCallback(async () => {
    try {
      const [st, al] = await Promise.all([assistantApi.status(), assistantApi.alerts()]);
      setStatus(st);
      setPending(st.pending);
      setUnread(al.unread);
    } catch {
      // the counts come back with the next poll
    }
  }, []);

  useEffect(() => {
    if (!active) return;
    let alive = true;
    assistantApi.status().then(
      (s) => {
        if (!alive) return;
        setStatus(s);
        setPending(s.pending);
        setEnabled(true);
        void reloadSpace().catch(() => undefined);
        void assistantApi.alerts().then((a) => alive && setUnread(a.unread), () => undefined);
      },
      (e) => {
        // 401 before sign-in, 403 without a seat, 404 on a product without
        // the assistant: the button stays hidden.
        if (alive && !(e instanceof AssistantError)) setEnabled(false);
      },
    );
    return () => {
      alive = false;
    };
  }, [active, reloadSpace]);

  // The user's Claude works elsewhere; its proposals show up here with the
  // next poll, or at once when the tab comes back into view.
  useEffect(() => {
    if (!enabled) return;
    const tick = () => {
      if (document.visibilityState === "visible") void reloadInbox();
    };
    const t = window.setInterval(tick, INBOX_POLL_MS);
    document.addEventListener("visibilitychange", tick);
    return () => {
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", tick);
    };
  }, [enabled, reloadInbox]);

  // The user's density wins over the device's appearance setting.
  useEffect(() => {
    const d = space.prefs.density;
    if (d) document.documentElement.setAttribute("data-density", d);
  }, [space.prefs.density]);

  const openPanel = useCallback((t?: "proposals" | "alerts") => {
    setTab(t ?? "proposals");
    setOpen(true);
  }, []);
  const closePanel = useCallback(() => setOpen(false), []);

  useShortcut("mod+.", () => (open ? closePanel() : openPanel()), { label: "Assistant proposals", group: "Global", enabled });

  useCommands((): Command[] =>
    enabled
      ? [
          { id: "assistant:proposals", label: "Assistant proposals", icon: "sparkle", kind: "command", keywords: ["claude", "ai", "apply", "inbox"], detail: pending ? `${pending} waiting` : undefined, shortcut: "mod+.", run: () => openPanel() },
          { id: "assistant:alerts", label: "My alerts", icon: "bell", kind: "command", keywords: ["notifications"], run: () => openPanel("alerts") },
          { id: "assistant:connect", label: "Connect your Claude", icon: "link", kind: "nav", keywords: ["mcp", "claude code", "claude desktop", "ai", "assistant"], run: () => navRef.current(`${MY_BASE}/claude`) },
        ]
      : [],
  );

  const savePrefs = useCallback(async (p: Prefs, summary: string) => {
    setSpace(await assistantApi.setPrefs(p, summary));
  }, [setSpace]);

  const api = useMemo<AssistantApi>(
    () => ({
      enabled,
      status,
      space,
      loaded,
      unread,
      pending,
      open,
      openPanel,
      closePanel,
      tab,
      setSpace,
      reloadSpace,
      reloadInbox,
      setUnread,
      setPending,
      navigate: (to) => navRef.current(to),
      bindNavigate: (nav) => {
        navRef.current = nav;
      },
      savePrefs,
      activate: () => setActive(true),
    }),
    [enabled, status, space, loaded, setSpace, unread, pending, open, openPanel, closePanel, tab, reloadSpace, reloadInbox, savePrefs],
  );

  return (
    <Ctx.Provider value={api}>
      {children}
      {enabled && open && (
        <Suspense fallback={null}>
          <Panel />
        </Suspense>
      )}
    </Ctx.Provider>
  );
}
