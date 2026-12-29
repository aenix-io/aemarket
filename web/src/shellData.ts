// What the shell loads, and when. The shell itself needs only GET /api/me,
// so every screen starts drawing at once. The CRM, Email campaigns, Forms
// and Content screens load their own data and read names from the small
// GET /api/directory; only the Dream 100 screens (and the Dream 100 side
// panel and feedback layer) wait for the whole GET /api/state, which is
// tagged: the minute's refresh and the refresh after a write come back as
// 304 when nothing changed.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { isNoAccess, normalizeState, refetchOnFocus, salesApi, SalesError } from "./api";
import type { Route } from "./routes";
import { showTechnical } from "./errors";
import type { Company, Directory, Me, Person, SalesState } from "./types";
import { configureFormat } from "./ui/format";
import { setUserNames, setUserSeats } from "./users";

export const POLL_MS = 60_000;

export type Load = { kind: "loading" } | { kind: "noaccess" } | { kind: "error"; detail: string } | { kind: "ok" };

/** needsFullState: whether the route draws from the whole Dream 100 state.
 *  The sections with their own data do not, unless the Dream 100 side
 *  panel or the feedback layer is open over them. Pure. */
export function needsFullState(route: Route): boolean {
  const own = route.view === "crm" || route.view === "campaigns" || route.view === "forms" || route.view === "conferences" || route.view === "strategy" || route.view === "content" || route.view === "ui";
  return !own || !!route.query.panel || !!route.query.fb;
}

/** lightState: the state the screens outside Dream 100 read — the visitor
 *  from /api/me and the names from /api/directory, every other list empty.
 *  Those screens read only me, the rights, the day and the names. Pure. */
export function lightState(me: Me, dir: Directory | null): SalesState {
  const base = normalizeState({} as SalesState);
  const people = dir?.people ?? [];
  const person = (p: Directory["people"][number]) => ({ ...p, alumni: !!p.alumni }) as unknown as Person;
  return {
    ...base,
    me: me.me,
    can_write: me.can_write,
    can_admin: me.can_admin,
    can_strategy_read: me.can_strategy_read,
    can_strategy_write: me.can_strategy_write,
    aeman_url: me.aeman_url,
    pipedrive: me.pipedrive,
    connectors: me.connectors,
    today: { ...base.today, date: me.today },
    role: me.role,
    locale: me.locale,
    time_zone: me.time_zone,
    user_names: me.user_names,
    settings: me.settings ? { ...base.settings, ...me.settings } : base.settings,
    companies: (dir?.companies ?? []).map((c) => ({ ...c, attention: [] }) as unknown as Company),
    people: people.filter((p) => !p.excluded).map(person),
    excluded_people: people.filter((p) => p.excluded).map(person),
  };
}

export interface ShellData {
  me: Me | null;
  load: Load;
  /** state: what the current route reads — the whole state on a Dream 100
   *  route (null until it arrives), else the light one (null until /api/me). */
  state: SalesState | null;
  /** fullError: the whole state could not be loaded for a Dream 100 route. */
  fullError: string | null;
  retry: () => void;
  /** afterWrite: what a mutation refreshes — on a Dream 100 route the state,
   *  awaited, as the screens read their change from it; elsewhere the names
   *  in the background, and the state is checked when a Dream 100 route
   *  opens again. */
  afterWrite: () => Promise<void>;
}

export function useShellData(route: Route): ShellData {
  const needFull = needsFullState(route);
  const needRef = useRef(needFull);
  needRef.current = needFull;
  const [me, setMe] = useState<Me | null>(null);
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [full, setFull] = useState<SalesState | null>(null);
  const [fullError, setFullError] = useState<string | null>(null);
  const [dir, setDir] = useState<Directory | null>(null);
  const fullTag = useRef<string | null>(null);
  const dirTag = useRef<string | null>(null);
  // The state changed since it was last checked: a write elsewhere.
  const fullStale = useRef(false);
  const fullSeq = useRef(0);
  const lastFetch = useRef<number | null>(null);
  const inFlight = useRef(false);

  const loadMe = useCallback(async () => {
    try {
      const m = await salesApi.me();
      // The formats, the names and the technical details are set before
      // any screen draws.
      configureFormat({ locale: m.locale, timeZone: m.time_zone });
      showTechnical(!!m.can_admin);
      setUserNames(m.user_names);
      setUserSeats(m.users);
      setMe(m);
      setLoad({ kind: "ok" });
    } catch (e) {
      if (isNoAccess(e)) {
        setLoad({ kind: "noaccess" });
        return;
      }
      const detail = e instanceof SalesError ? e.detail : "The sales state could not be loaded.";
      setLoad((prev) => (prev.kind === "ok" ? prev : { kind: "error", detail }));
    }
  }, []);

  const fetchFull = useCallback(async () => {
    const mine = ++fullSeq.current;
    lastFetch.current = Date.now();
    inFlight.current = true;
    try {
      const r = await salesApi.stateTagged(fullTag.current);
      if (mine !== fullSeq.current) {
        return;
      }
      fullStale.current = false;
      setFullError(null);
      if (r) {
        fullTag.current = r.tag || null;
        setFull(r.data);
      }
    } catch (e) {
      if (mine !== fullSeq.current) {
        return;
      }
      if (isNoAccess(e)) {
        setLoad({ kind: "noaccess" });
        return;
      }
      setFullError(e instanceof SalesError ? e.detail : "The sales state could not be loaded.");
    } finally {
      if (mine === fullSeq.current) {
        inFlight.current = false;
      }
    }
  }, []);

  // The running fetch of the state: a second ask while it runs joins it
  // rather than downloading the state twice.
  const fullRunning = useRef<Promise<void> | null>(null);
  const refreshFull = useCallback((): Promise<void> => {
    if (!fullRunning.current) {
      fullRunning.current = fetchFull().finally(() => {
        fullRunning.current = null;
      });
    }
    return fullRunning.current;
  }, [fetchFull]);

  const dirRunning = useRef<Promise<void> | null>(null);
  const refreshDir = useCallback((): Promise<void> => {
    if (!dirRunning.current) {
      dirRunning.current = salesApi
        .directory(dirTag.current)
        .then((r) => {
          if (r) {
            dirTag.current = r.tag || null;
            setDir(r.data);
          }
        })
        .catch(() => {
          // The names stay as they were; the next refresh tries again.
        })
        .finally(() => {
          dirRunning.current = null;
        });
    }
    return dirRunning.current;
  }, []);

  const refresh = useCallback(async () => {
    const jobs: Promise<void>[] = [loadMe()];
    // The names serve the routes outside Dream 100; a Dream 100 route reads
    // them from the state.
    if (!needRef.current || dirTag.current) {
      jobs.push(refreshDir());
    }
    if (needRef.current) {
      jobs.push(refreshFull());
    } else if (fullTag.current) {
      fullStale.current = true;
    }
    await Promise.all(jobs);
  }, [loadMe, refreshDir, refreshFull]);

  // First load, the minute's refresh and the return to the window.
  useEffect(() => {
    void refresh();
    const onFocus = () => {
      if (refetchOnFocus(lastFetch.current, inFlight.current, Date.now())) {
        void refresh();
      }
    };
    window.addEventListener("focus", onFocus);
    const timer = window.setInterval(() => {
      if (document.visibilityState !== "hidden") {
        void refresh();
      }
    }, POLL_MS);
    return () => {
      window.removeEventListener("focus", onFocus);
      window.clearInterval(timer);
    };
  }, [refresh]);

  // A Dream 100 route opened: load the state, or check the copy held when
  // something was written meanwhile. Another route opened: load the names
  // if they are not held yet.
  useEffect(() => {
    if (needFull && (fullTag.current === null || fullStale.current)) {
      void refreshFull();
    }
    if (!needFull && dirTag.current === null) {
      void refreshDir();
    }
  }, [needFull, refreshFull, refreshDir]);

  const retry = useCallback(() => {
    setLoad((prev) => (prev.kind === "ok" ? prev : { kind: "loading" }));
    setFullError(null);
    void refresh();
  }, [refresh]);

  const afterWrite = useCallback(async () => {
    if (needRef.current) {
      if (dirTag.current) {
        void refreshDir();
      }
      await refreshFull();
      return;
    }
    if (fullTag.current) {
      fullStale.current = true;
    }
    // A write may change the settings /api/me carries (the locale, the
    // names of the users), and it is small.
    void loadMe();
    void refreshDir();
  }, [loadMe, refreshDir, refreshFull]);

  const light = useMemo(() => (me ? lightState(me, dir) : null), [me, dir]);
  const state = needFull ? full : light;
  return { me, load, state, fullError, retry, afterWrite };
}
