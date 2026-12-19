// The assistant's provider (docs/design/assistant.md): the status, the
// user's space (dashboards, preferences, rules, changes) and alerts, the
// panel's open state and the shell's navigation. AppProviders mounts it, so
// every product on the kit gets the Ask AI button, ⌘., the palette's Ask
// row, the panel, "My space" in the sidebar and the /my pages.

import { createContext, lazy, Suspense, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { usePalette } from "../CommandPalette";
import { useShortcut } from "../Shortcuts";
import { assistantApi, AssistantError, EMPTY_SPACE, type Prefs, type Space, type Status } from "./api";

const Panel = lazy(() => import("./Panel"));

export interface AssistantApi {
  /** enabled: the product serves the assistant to this user. */
  enabled: boolean;
  status: Status | null;
  space: Space;
  /** loaded: the space has been read from the server. */
  loaded: boolean;
  unread: number;
  open: boolean;
  /** openPanel shows the panel; with a question it asks it at once. */
  openPanel: (question?: string) => void;
  closePanel: () => void;
  /** pending: a question waiting for the panel to ask it. */
  pending: string | null;
  takePending: () => string | null;
  setSpace: (s: Space) => void;
  reloadSpace: () => Promise<void>;
  reloadAlerts: () => Promise<void>;
  setUnread: (n: number) => void;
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

const ALERT_POLL_MS = 60_000;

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
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState<string | null>(null);
  const [active, setActive] = useState(false);
  const navRef = useRef<(to: string) => void>((to) => window.location.assign(to));
  const palette = usePalette();

  const reloadSpace = useCallback(async () => {
    setSpace(await assistantApi.space());
  }, [setSpace]);
  const reloadAlerts = useCallback(async () => {
    try {
      const a = await assistantApi.alerts();
      setUnread(a.unread);
    } catch {
      // alerts come back with the next poll
    }
  }, []);

  useEffect(() => {
    if (!active) return;
    let alive = true;
    assistantApi.status().then(
      (s) => {
        if (!alive) return;
        setStatus(s);
        setEnabled(true);
        void reloadSpace().catch(() => undefined);
        void reloadAlerts();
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
  }, [active, reloadSpace, reloadAlerts]);

  useEffect(() => {
    if (!enabled) return;
    const t = window.setInterval(() => {
      if (document.visibilityState === "visible") void reloadAlerts();
    }, ALERT_POLL_MS);
    return () => window.clearInterval(t);
  }, [enabled, reloadAlerts]);

  // The user's density wins over the device's appearance setting.
  useEffect(() => {
    const d = space.prefs.density;
    if (d) document.documentElement.setAttribute("data-density", d);
  }, [space.prefs.density]);

  const openPanel = useCallback((question?: string) => {
    if (question && question.trim()) setPending(question.trim());
    setOpen(true);
  }, []);
  const closePanel = useCallback(() => setOpen(false), []);
  const takePending = useCallback(() => {
    let q: string | null = null;
    setPending((p) => {
      q = p;
      return null;
    });
    return q;
  }, []);

  useShortcut("mod+.", () => (open ? closePanel() : openPanel()), { label: "Ask AI", group: "Global", enabled });

  useEffect(() => {
    if (!palette || !enabled) return;
    palette.registry.ask = (text) => openPanel(text);
    return () => {
      palette.registry.ask = null;
    };
  }, [palette, enabled, openPanel]);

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
      open,
      openPanel,
      closePanel,
      pending,
      takePending,
      setSpace,
      reloadSpace,
      reloadAlerts,
      setUnread,
      navigate: (to) => navRef.current(to),
      bindNavigate: (nav) => {
        navRef.current = nav;
      },
      savePrefs,
      activate: () => setActive(true),
    }),
    [enabled, status, space, loaded, setSpace, unread, open, openPanel, closePanel, pending, takePending, reloadSpace, reloadAlerts, savePrefs],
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
