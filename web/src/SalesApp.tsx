// The sales module's shell at /: the board's header look with the
// module's tabs and search, the state from GET /api/state (on load, every
// minute, on window focus when the last fetch is a minute old, and after
// every mutation; with a timeout and a retry), the in-module routing through
// history, and the toasts.

import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";

import { AccessScreen } from "./screens/Access";
import { Logo } from "./Logo";
import { applyAppearance, readAppearance } from "./theme";
import { isNoAccess, refetchOnFocus, salesApi, SalesError } from "./api";
import { indexState, SalesProvider, type RunResult, type SalesCtx, type ToastInput } from "./context";
import { ADMIN_TABS, companyHref, panelValue, parseRoute, SALES_BASE, personHref, routeHref, TABS, tabOf, withQuery, type Route, type Tab } from "./routes";
import { CompaniesScreen } from "./screens/Companies";
import { CompanyDossier } from "./screens/CompanyDossier";
import { ImportScreen } from "./screens/Import";
import { MapScreen } from "./screens/Map";
import { ProgressScreen } from "./screens/Progress";
import { AlumniScreen, PeopleScreen } from "./screens/People";
import { PersonDossier } from "./screens/PersonDossier";
import { PipelineScreen } from "./screens/Pipeline";
import { SettingsScreen } from "./screens/Settings";
import { SignalsScreen } from "./screens/Signals";
import { EventsScreen } from "./screens/Events";
import { TodayScreen } from "./screens/Today";
import { ActionsScreen } from "./screens/Actions";
import { FeedbackScreen } from "./screens/Feedback";
import { HelpScreen } from "./screens/Help";
import { MailboxesScreen } from "./screens/Mailboxes";
import { SequencesScreen } from "./screens/Sequences";
import { FeedbackHighlight, FeedbackLayer } from "./feedback";
import { SidePanel } from "./SidePanel";
import { searchSales } from "./tables";
import type { SalesState } from "./types";
import "./base.css";
import "./sales.css";
import "./v2.css";
import "./map.css";
import "./actions.css";
import "./feedback.css";
import "./signals.css";
import "./v3.css";
import "./help.css";

const POLL_MS = 60_000;

/** MAIN_ID: the id of <main>, where the skip link takes keyboard focus. */
const MAIN_ID = "sales-main";

type Load = { kind: "loading" } | { kind: "noaccess" } | { kind: "error"; detail: string } | { kind: "ok" };

interface Toast extends ToastInput {
  id: number;
}

function useAppearance() {
  useEffect(() => {
    let storage: Storage | null = null;
    try {
      storage = window.localStorage;
    } catch {
      storage = null;
    }
    const appearance = readAppearance(storage ?? { getItem: () => null });
    const mq = window.matchMedia?.("(prefers-color-scheme: dark)");
    const apply = () => applyAppearance(document.documentElement, appearance, mq?.matches ?? false);
    apply();
    mq?.addEventListener?.("change", apply);
    return () => mq?.removeEventListener?.("change", apply);
  }, []);
}

function Screen({ route }: { route: Route }) {
  switch (route.view) {
    case "map":
      return <MapScreen />;
    case "progress":
      return <ProgressScreen />;
    case "companies":
      return <CompaniesScreen />;
    case "company":
      return <CompanyDossier id={route.id ?? ""} />;
    case "people":
      return <PeopleScreen />;
    case "person":
      return <PersonDossier id={route.id ?? ""} />;
    case "signals":
      return <SignalsScreen />;
    case "events":
      return <EventsScreen />;
    case "alumni":
      return <AlumniScreen />;
    case "pipeline":
      return <PipelineScreen />;
    case "import":
      return <ImportScreen />;
    case "access":
 return <AccessScreen />;
 case "settings":
      return <SettingsScreen />;
    case "feedback":
      return <FeedbackScreen />;
    case "sequences":
      return <SequencesScreen />;
    case "mailboxes":
      return <MailboxesScreen />;
    case "today":
      return <TodayScreen />;
    case "help":
      return <HelpScreen />;
    default:
      return <ActionsScreen />;
  }
}

function typing(el: Element | null): boolean {
  if (!el) {
    return false;
  }
  const tag = el.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (el as HTMLElement).isContentEditable;
}

function Search({ state, navigate }: { state: SalesState; navigate: (href: string) => void }) {
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [index, setIndex] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useMemo(() => searchSales(state, text, 10), [state, text]);

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(document.activeElement)) {
        e.preventDefault();
        input.current?.focus();
        input.current?.select();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const pick = (i: number) => {
    const r = results[i];
    if (!r) {
      return;
    }
    navigate(r.type === "company" ? companyHref(r.id) : personHref(r.id));
    setText("");
    setOpen(false);
    input.current?.blur();
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setIndex((i) => Math.min(results.length - 1, i + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setIndex((i) => Math.max(0, i - 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      pick(index);
    } else if (e.key === "Escape") {
      setText("");
      setOpen(false);
      input.current?.blur();
    }
  };
  const listId = "sales-search-results";
  return (
    <div className="sales-search">
      <input
        ref={input}
        type="search"
        placeholder="Search  /"
        aria-label="Search companies and people"
        role="combobox"
        aria-expanded={open && results.length > 0}
        aria-controls={listId}
        aria-activedescendant={open && results[index] ? `sales-sr-${index}` : undefined}
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          setIndex(0);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => window.setTimeout(() => setOpen(false), 150)}
        onKeyDown={onKey}
      />
      {open && text.trim() && (
        <ul id={listId} className="sales-search-results" role="listbox">
          {results.length === 0 && <li className="sales-muted sales-search-none">Nothing found</li>}
          {results.map((r, i) => (
            <li
              key={`${r.type}-${r.id}`}
              id={`sales-sr-${i}`}
              role="option"
              aria-selected={i === index}
              className={i === index ? "sales-search-on" : undefined}
              onMouseDown={(e) => {
                e.preventDefault();
                pick(i);
              }}
              onMouseEnter={() => setIndex(i)}
            >
              <span className="sales-search-kind">{r.type === "company" ? "Company" : "Person"}</span>
              <span className="sales-strong">{r.name}</span>
              {r.detail && <span className="sales-muted">{r.detail}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function Toasts({ toasts, dismiss }: { toasts: Toast[]; dismiss: (id: number) => void }) {

  return (
    <div className="sales-toasts" aria-live="polite">
      {toasts.map((t) => (
        <div key={t.id} className={`sales-toast${t.tone === "error" ? " sales-toast-error" : ""}`} role={t.tone === "error" ? "alert" : "status"}>
          <span>{t.text}</span>
          {t.action && (
            <button
              type="button"
              className="sales-toast-action"
              onClick={() => {
                t.action?.run();
                dismiss(t.id);
              }}
            >
              {t.action.label}
            </button>
          )}
          <button type="button" className="sales-icon-btn" aria-label="Dismiss" onClick={() => dismiss(t.id)}>
            ×
          </button>
        </div>
      ))}
    </div>
  );
}

export function SalesApp() {
  useAppearance();
  const headerRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const header = headerRef.current;
    if (!header) return;
    const root = document.documentElement;
    const measure = () => root.style.setProperty("--sales-header-height", `${header.getBoundingClientRect().height}px`);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(header);
    return () => {
      observer.disconnect();
      root.style.removeProperty("--sales-header-height");
    };
  }, []);
  const [route, setRoute] = useState<Route>(() => parseRoute(window.location.pathname, window.location.search));
  const routeRef = useRef(route);
  routeRef.current = route;
  const [state, setState] = useState<SalesState | null>(null);
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [toasts, setToasts] = useState<Toast[]>([]);
  const seq = useRef(0);
  const toastSeq = useRef(0);
  const [feedbackMode, setFeedbackMode] = useState(false);

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.shiftKey && (e.key === "F" || e.key === "f") && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(document.activeElement)) {
        e.preventDefault();
        setFeedbackMode((on) => !on);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    document.title = "aemarket";
    const onPop = () => setRoute(parseRoute(window.location.pathname, window.location.search));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const dismiss = useCallback((id: number) => setToasts((ts) => ts.filter((t) => t.id !== id)), []);
  const toast = useCallback(
    (t: ToastInput) => {
      const id = ++toastSeq.current;
      setToasts((ts) => [...ts.slice(-3), { ...t, id }]);
      window.setTimeout(() => dismiss(id), t.ms ?? (t.tone === "error" ? 8000 : 4000));
    },
    [dismiss],
  );

  // When the last fetch started and whether one is running: a return to the
  // window does not download the whole state again within a minute.
  const lastFetch = useRef<number | null>(null);
  const inFlight = useRef(false);

  const refresh = useCallback(async () => {
    const mine = ++seq.current;
    lastFetch.current = Date.now();
    inFlight.current = true;
    try {
      const s = await salesApi.state();
      if (mine === seq.current) {
        setState(s);
        setLoad({ kind: "ok" });
      }
    } catch (e) {
      if (mine !== seq.current) {
        return;
      }
      if (isNoAccess(e)) {
        setLoad({ kind: "noaccess" });
        return;
      }
      const detail = e instanceof SalesError ? e.detail : "The sales state could not be loaded.";
      setLoad((prev) => (prev.kind === "ok" ? prev : { kind: "error", detail }));
    } finally {
      if (mine === seq.current) {
        inFlight.current = false;
      }
    }
  }, []);

  const retry = useCallback(() => {
    setLoad({ kind: "loading" });
    void refresh();
  }, [refresh]);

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

  const navigate = useCallback((href: string) => {
    const url = new URL(href, window.location.origin);
    if (url.pathname + url.search !== window.location.pathname + window.location.search) {
      window.history.pushState(null, "", url.pathname + url.search);
    }
    setRoute(parseRoute(url.pathname, url.search));
    window.scrollTo?.(0, 0);
  }, []);

  const setQuery = useCallback((patch: Record<string, string | undefined>) => {
    const next = withQuery(routeRef.current, patch);
    window.history.replaceState(null, "", routeHref(next));
    routeRef.current = next;
    setRoute(next);
  }, []);

  const run = useCallback(
    async <T,>(fn: () => Promise<T>): Promise<RunResult<T>> => {
      try {
        const value = await fn();
        await refresh();
        return { ok: true, value };
      } catch (e) {
        toast({ text: e instanceof Error ? e.message : "The request failed.", tone: "error" });
        return { ok: false };
      }
    },
    [refresh, toast],
  );

  const ctx: SalesCtx | null = useMemo(() => {
    if (!state) {
      return null;
    }
    return {
      state,
      today: state.today.date,
      ...indexState(state),
      canWrite: state.can_write,
      route,
      navigate,
      setQuery,
      run,
      toast,
      feedbackMode,
      setFeedbackMode,
      openPanel: (kind: "company" | "person", id: string) => setQuery({ panel: panelValue(kind, id) }),
    };
  }, [state, route, navigate, setQuery, run, toast, feedbackMode]);

  const active = tabOf(route.view);
  const tabLink = (t: { tab: Tab; label: string }) => {
    const href = routeHref({ view: t.tab, query: {} });
    return (
      <a
        key={t.tab}
        href={href}
        className={t.tab === active ? "sales-tab sales-tab-on" : "sales-tab"}
        data-fb={`tab.${t.tab}`}
        aria-current={t.tab === active ? "page" : undefined}
        onClick={(e) => {
          if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
            return;
          }
          e.preventDefault();
          (e.currentTarget.closest("details") as HTMLDetailsElement | null)?.removeAttribute("open");
          navigate(href);
        }}
      >
        {t.label}
      </a>
    );
  };
  const header = (
    <header ref={headerRef} className="app-header sales-header" data-fb="header">
      <div className="brand">
        <a href={`${SALES_BASE}/`} className="sales-brand" onClick={(e) => { e.preventDefault(); navigate(`${SALES_BASE}/`); }}>
          <Logo className="brand-logo" />
        </a>
      </div>
      {load.kind !== "noaccess" && (
        <nav className="sales-tabs" aria-label="aemarket" data-fb="tabs">
          {TABS.filter((t) => !ADMIN_TABS.has(t.tab)).map((t) => tabLink(t))}
          {(() => {
            const admin = TABS.filter((t) => ADMIN_TABS.has(t.tab) && (t.tab === "import" ? state?.can_write : state?.can_admin));
            if (admin.length === 0) {
              return null;
            }
            const on = admin.some((t) => t.tab === active);
            return (
              <details className="sales-admin-menu" data-fb="tabs.admin">
                <summary className={on ? "sales-tab sales-tab-on" : "sales-tab"}>Admin</summary>
                <div className="sales-admin-list">{admin.map((t) => tabLink(t))}</div>
              </details>
            );
          })()}
        </nav>
      )}
      <div className="account sales-account">
        {state && load.kind === "ok" && <Search state={state} navigate={navigate} />}
        {state && load.kind === "ok" && state.can_write && (
          <button
            type="button"
            className={`btn sales-fb-toggle${feedbackMode ? " sales-fb-toggle-on" : ""}`}
            aria-pressed={feedbackMode}
            title="Comment on any part of the interface (Shift+F)"
            onClick={() => setFeedbackMode(!feedbackMode)}
          >
            {feedbackMode ? "Leave feedback mode" : "Feedback mode"}
          </button>
        )}
        {state?.aeman_url && <a href={state.aeman_url} className="sales-muted">aeman</a>}
        <form method="post" action="/auth/logout"><button className="btn" type="submit">Sign out</button></form>
      </div>
    </header>
  );

  return (
    <div className={`sales-app${feedbackMode ? " sales-app-fb" : ""}`}>
      <a
        href={`#${MAIN_ID}`}
        className="sales-skip"
        onClick={(e) => {
          e.preventDefault();
          const main = document.getElementById(MAIN_ID);
          main?.focus({ preventScroll: true });
          main?.scrollIntoView({ block: "start" });
        }}
      >
        Skip to content
      </a>
      {header}
      <main id={MAIN_ID} tabIndex={-1} className="sales-main" data-fb={`screen.${route.view}`}>
        {load.kind === "loading" && !state && (
          <p className="sales-center-note sales-muted" role="status">
            Loading…
          </p>
        )}
        {load.kind === "noaccess" && (
          <div className="sales-center-note">
            <p>This account has no access to sales.</p>
            <p>
              <a href="/">Back to the board</a>
            </p>
          </div>
        )}
        {load.kind === "error" && !state && (
          <div className="sales-center-note" role="alert">
            <p>The data could not be loaded. {load.detail}</p>
            <button type="button" className="btn btn-primary" onClick={retry}>
              Retry
            </button>
          </div>
        )}
        {ctx && load.kind === "ok" && (
          <SalesProvider value={ctx}>
            <Screen route={route} />
            {route.query.panel && <SidePanel value={route.query.panel} />}
            {feedbackMode && <FeedbackLayer />}
            {route.query.fb && <FeedbackHighlight />}
          </SalesProvider>
        )}
      </main>
      <Toasts toasts={toasts} dismiss={dismiss} />
    </div>
  );
}

export default SalesApp;
