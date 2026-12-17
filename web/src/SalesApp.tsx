// The app's shell at /: the UI kit's AppShell (sections in the slide-out
// sidebar, the section's screens as tabs in the header, the command palette
// over companies and people), the data the screens read (shellData.ts: who
// the visitor is, the names, and the whole Dream 100 state only on the
// Dream 100 routes), the in-module routing through history, and the toasts.

import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Logo } from "./Logo";
import { applyAppearance, readAppearance } from "./theme";
import { useShellData } from "./shellData";
import { indexState, SalesProvider, type RunResult, type SalesCtx, type ToastInput } from "./context";
import { CrmBell } from "./crm/Bell";
import { OpsBanner } from "./crm/Ops";
import { CRM_SCREENS, SECTION_SCREENS } from "./crm/screens";
import { CONTENT_SCREENS } from "./content/screens";
import { BOTTOM_ITEMS, CAMPAIGNS_TABS, companyHref, CONTENT_ADMIN_TABS, CONTENT_TABS, contentHref, CRM_ADMIN_TABS, CRM_TABS, crmHref, DREAM100_TABS,
  OUTREACH_TABS, FORMS_TABS, isLegacyPath, panelValue, parseRoute, SALES_BASE, personHref, routeHref, sectionHref, sectionOf, TABS, tabOf, withQuery, type Route, type Tab } from "./routes";
import { FeedbackHighlight, FeedbackLayer } from "./feedback";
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
import { AppProviders, AppShell, type ShellSection } from "./ui/AppShell";
import { useCommands } from "./ui/CommandPalette";
import type { IconName } from "./ui/icons";
import type { Command } from "./ui/palette";
import { EmptyState } from "./ui/primitives";
import "./ui/ui.css";

/** The Dream 100, Outreach and bottom screens load on demand, each in its
 *  own chunk, as the CRM's do (crm/screens.ts): the first screen opened
 *  downloads only its own code. */
const CompaniesScreen = lazy(() => import("./screens/Companies").then((m) => ({ default: m.CompaniesScreen })));
const CompanyDossier = lazy(() => import("./screens/CompanyDossier").then((m) => ({ default: m.CompanyDossier })));
const ImportScreen = lazy(() => import("./screens/Import").then((m) => ({ default: m.ImportScreen })));
const MapScreen = lazy(() => import("./screens/Map").then((m) => ({ default: m.MapScreen })));
const ProgressScreen = lazy(() => import("./screens/Progress").then((m) => ({ default: m.ProgressScreen })));
const PersonDossier = lazy(() => import("./screens/PersonDossier").then((m) => ({ default: m.PersonDossier })));
const PipelineScreen = lazy(() => import("./screens/Pipeline").then((m) => ({ default: m.PipelineScreen })));
const SettingsScreen = lazy(() => import("./screens/Settings").then((m) => ({ default: m.SettingsScreen })));
const SignalsScreen = lazy(() => import("./screens/Signals").then((m) => ({ default: m.SignalsScreen })));
const EventsScreen = lazy(() => import("./screens/Events").then((m) => ({ default: m.EventsScreen })));
const TodayScreen = lazy(() => import("./screens/Today").then((m) => ({ default: m.TodayScreen })));
const ActionsScreen = lazy(() => import("./screens/Actions").then((m) => ({ default: m.ActionsScreen })));
const FeedbackScreen = lazy(() => import("./screens/Feedback").then((m) => ({ default: m.FeedbackScreen })));
const HelpScreen = lazy(() => import("./screens/Help").then((m) => ({ default: m.HelpScreen })));
const MailboxesScreen = lazy(() => import("./screens/Mailboxes").then((m) => ({ default: m.MailboxesScreen })));
const SequencesScreen = lazy(() => import("./screens/Sequences").then((m) => ({ default: m.SequencesScreen })));
const AccessScreen = lazy(() => import("./screens/Access").then((m) => ({ default: m.AccessScreen })));
const PeopleScreen = lazy(() => import("./screens/People").then((m) => ({ default: m.PeopleScreen })));
const AlumniScreen = lazy(() => import("./screens/People").then((m) => ({ default: m.AlumniScreen })));
const SidePanel = lazy(() => import("./SidePanel").then((m) => ({ default: m.SidePanel })));

/** The /ui review page loads on demand, outside the main bundle. */
const UIKitDemo = lazy(() => import("./ui/Demo").then((m) => ({ default: m.UIKitDemo })));

/** MAIN_ID: the id of <main>, where the skip link takes keyboard focus. */
const MAIN_ID = "sales-main";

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
  return (
    <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
      <DreamScreen route={route} />
    </Suspense>
  );
}

function DreamScreen({ route }: { route: Route }) {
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

/** G-chords of the Dream 100 screens: "g" then this key. */
const CHORDS: Partial<Record<Tab, string>> = { actions: "a", map: "m", progress: "g", companies: "c", people: "p", signals: "s", events: "e", sequences: "q", help: "h" };

/** Icons of the sidebar's bottom items. */
const BOTTOM_ICONS: Record<string, IconName> = { mailboxes: "inbox", import: "file", settings: "settings", access: "lock", help: "info" };

/** RecordCommands puts every company and person into the command palette
 *  (what the header's search box did before): Enter opens the dossier,
 *  ⌘Enter the side panel, Tab lists the record's actions. */
function RecordCommands({ state, navigate, openPanel }: { state: SalesState; navigate: (href: string) => void; openPanel: (kind: "company" | "person", id: string) => void }) {
  useCommands((): Command[] => {
    const byId = new Map(state.companies.map((c) => [c.id, c.name]));
    const record = (kind: "company" | "person", id: string, label: string, detail: string, keywords: string[]): Command => ({
      id: `${kind}:${id}`,
      kind,
      icon: kind,
      label,
      detail,
      keywords,
      run: ({ alt }) => (alt ? openPanel(kind, id) : navigate(kind === "company" ? companyHref(id) : personHref(id))),
      actions: () => [
        { id: `${kind}:${id}:open`, label: "Open the dossier", icon: "expand", run: () => navigate(kind === "company" ? companyHref(id) : personHref(id)) },
        { id: `${kind}:${id}:panel`, label: "Open in the side panel", icon: "sidebar", run: () => openPanel(kind, id) },
      ],
    });
    return [
      ...state.companies.map((c) => record("company", c.id, c.name, ["company", c.domain].filter(Boolean).join(" · "), [c.domain ?? ""])),
      ...state.people.map((p) => {
        const co = p.company_id ? byId.get(p.company_id) : undefined;
        return record("person", p.id, p.name, ["person", p.title, co].filter(Boolean).join(" · "), [p.title ?? "", co ?? ""]);
      }),
    ];
  });
  return null;
}

/** CrmScreen: the CRM section's screens; each is filled in by its own
 *  change, and until then the tab says what it will hold. */
function CrmScreen({ route }: { route: Route }) {
  const tab = CRM_TABS.find((t) => t.tab === route.crm) ?? CRM_TABS[0];
  const Built = CRM_SCREENS[tab.tab];
  if (Built) {
    return (
      <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
        <Built route={route} id={route.id} />
      </Suspense>
    );
  }
  const what: Record<string, string> = {
    deals: "Deals will be listed here as a table and as a pipeline board.",
    accounts: "Customer companies with their deals, people and history will be listed here.",
    contacts: "People with their mail, calls and tasks will be listed here.",
    tasks: "Tasks and reminders from every deal and contact will be collected here.",
    mail: "The shared inbox of the connected mailboxes will be shown here.",
    dashboards: "Dashboards and reports will be shown here.",
  };
  return (
    <div className="sales-page" data-fb={`crm.${tab.tab}`}>
      <EmptyState icon="deal" text={`${what[tab.tab]} The ${tab.label} screen is not built yet.`} />
    </div>
  );
}

/** SectionScreen: the Email campaigns and Forms sections. */
function SectionScreen({ route }: { route: Route }) {
  const Built = SECTION_SCREENS[route.view as "campaigns" | "forms"];
  return (
    <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
      <Built route={route} id={route.id} />
    </Suspense>
  );
}

/** ContentScreen: the Content section's screens, drawn as CrmScreen draws
 *  the CRM's; a tab built elsewhere says what it will hold until then. */
function ContentScreen({ route }: { route: Route }) {
  const tab = CONTENT_TABS.find((t) => t.tab === route.content) ?? CONTENT_TABS[0];
  const Built = CONTENT_SCREENS[tab.tab];
  if (Built) {
    return (
      <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
        <Built route={route} id={route.id} />
      </Suspense>
    );
  }
  return (
    <div className="sales-page" data-fb={`content.${tab.tab}`}>
      <EmptyState icon="text" text={`The ${tab.label} screen is not built yet.`} />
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
  return (
    <AppProviders>
      <SalesShell />
    </AppProviders>
  );
}

function SalesShell() {
  useAppearance();
  useEffect(() => {
    const header = document.querySelector<HTMLElement>(".ui-topbar");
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
  const { me, state, load, fullError, retry, afterWrite } = useShellData(route);
  const [toasts, setToasts] = useState<Toast[]>([]);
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
    // Forms and campaigns moved out of CRM: an old address shows the new one.
    if (isLegacyPath(window.location.pathname)) {
      window.history.replaceState(null, "", routeHref(parseRoute(window.location.pathname, window.location.search)));
    }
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

  const navigate = useCallback((href: string) => {
    const raw = new URL(href, window.location.origin);
    const url = isLegacyPath(raw.pathname) ? new URL(routeHref(parseRoute(raw.pathname, raw.search)), window.location.origin) : raw;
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
        await afterWrite();
        return { ok: true, value };
      } catch (e) {
        toast({ text: e instanceof Error ? e.message : "The request failed.", tone: "error" });
        return { ok: false };
      }
    },
    [afterWrite, toast],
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

  const view = route.view;
  const active = view === "crm" || view === "campaigns" || view === "forms" || view === "content" || view === "ui" ? null : tabOf(view);
  const section = sectionOf(route);
  const allowed = (t: Tab) => (t === "help" ? true : t === "import" ? !!state?.can_write : !!state?.can_admin);
  // A reviewer sees the CFP review of the forms naming them and nothing else.
  const reviewer = state?.role === "reviewer";
  const reviewing = view === "forms" && route.sub === "review" && !route.id;
  useEffect(() => {
    if (reviewer && !reviewing) {
      window.history.replaceState(null, "", sectionHref("forms", "review"));
      setRoute(parseRoute(window.location.pathname, window.location.search));
    }
  }, [reviewer, reviewing]);
  const sections: ShellSection[] =
    load.kind === "noaccess"
      ? []
      : reviewer
        ? [{ id: "forms", label: "CFP review", icon: "form", href: sectionHref("forms", "review"), tabs: [] }]
        : [
          {
            id: "dream100",
            label: "Dream 100",
            icon: "star",
            href: routeHref({ view: "actions", query: {} }),
            chord: "d",
            tabs: DREAM100_TABS.map((t) => ({ id: t.tab, label: t.label, href: routeHref({ view: t.tab, query: {} }), chord: CHORDS[t.tab] })),
          },
          {
            id: "crm",
            label: "CRM",
            icon: "deal",
            href: crmHref("deals"),
            chord: "r",
            tabs: CRM_TABS.filter((t) => !CRM_ADMIN_TABS.has(t.tab) || state?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: crmHref(t.tab), chord: t.tab === "tasks" ? "i" : undefined })),
          },
          {
            id: "outreach",
            label: "Outreach",
            icon: "sequence",
            href: routeHref({ view: "sequences", query: {} }),
            chord: "o",
            tabs: OUTREACH_TABS.filter((t) => (!t.admin || state?.can_admin) && (!t.write || state?.can_write)).map((t) => ({ id: t.tab, label: t.label, href: routeHref({ view: t.tab, query: {} }), chord: CHORDS[t.tab] })),
          },
          {
            id: "campaigns",
            label: "Email campaigns",
            icon: "send",
            href: sectionHref("campaigns"),
            chord: "n",
            tabs: CAMPAIGNS_TABS.filter((t) => !t.admin || state?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: sectionHref("campaigns", t.tab) })),
          },
          {
            id: "forms",
            label: "Forms",
            icon: "form",
            href: sectionHref("forms"),
            chord: "f",
            tabs: FORMS_TABS.map((t) => ({ id: t.tab, label: t.label, href: sectionHref("forms", t.tab) })),
          },
          {
            id: "content",
            label: "Content",
            icon: "text",
            href: contentHref("articles"),
            chord: "w",
            tabs: CONTENT_TABS.filter((t) => !CONTENT_ADMIN_TABS.has(t.tab) || state?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: contentHref(t.tab) })),
          },
          ...BOTTOM_ITEMS.filter(allowed).map((t) => ({
            id: t,
            label: TABS.find((x) => x.tab === t)?.label ?? t,
            icon: BOTTOM_ICONS[t],
            href: routeHref({ view: t, query: {} }),
            bottom: true,
            chord: CHORDS[t],
            tabs: [],
          })),
        ];
  const activeTab = view === "crm" ? (route.crm ?? "deals") : view === "campaigns" || view === "forms" ? (route.sub ?? null) : view === "content" ? (route.content ?? "articles") : active;
  const openPanel = useCallback((kind: "company" | "person", id: string) => setQuery({ panel: panelValue(kind, id) }), [setQuery]);

  const account = (
    <div className="account sales-account">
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
  );
  const brand = (
    <a href={`${SALES_BASE}/`} className="sales-brand" aria-label="aemarket" onClick={(e) => { e.preventDefault(); navigate(`${SALES_BASE}/`); }}>
      <Logo className="brand-logo" />
    </a>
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
      <AppShell
        brand={brand}
        sections={sections}
        activeSection={section}
        activeTab={activeTab}
        navigate={navigate}
        title={view === "ui" ? "UI kit" : undefined}
        bell={
          load.kind === "ok" && !reviewer ? (
            <CrmBell navigate={navigate} today={state?.today.date ?? new Date().toISOString().slice(0, 10)} />
          ) : undefined
        }
        account={account}
        mainId={MAIN_ID}
        banner={load.kind === "ok" && me?.can_admin ? <OpsBanner onOpen={() => navigate(`${crmHref("settings")}?section=status`)} /> : undefined}
      >
        <div className="sales-main" data-fb={`screen.${route.view}`}>
          {((load.kind === "loading" && !state) || (load.kind === "ok" && !state && !fullError)) && (
            <p className="sales-center-note sales-muted" role="status">
              Loading…
            </p>
          )}
          {load.kind === "noaccess" && (
            <div className="sales-center-note">
              <p>This account has no access to aemarket. Ask an administrator to add it on the Access page.</p>
              <form method="post" action="/auth/logout"><button className="btn" type="submit">Sign in with another account</button></form>
            </div>
          )}
          {(load.kind === "error" || (load.kind === "ok" && fullError)) && !state && (
            <div className="sales-center-note" role="alert">
              <p>The data could not be loaded. {load.kind === "error" ? load.detail : fullError}</p>
              <button type="button" className="btn btn-primary" onClick={retry}>
                Retry
              </button>
            </div>
          )}
          {ctx && state && load.kind === "ok" && reviewer && (
            <SalesProvider value={ctx}>{reviewing && <SectionScreen route={route} />}</SalesProvider>
          )}
          {ctx && state && load.kind === "ok" && !reviewer && (
            <SalesProvider value={ctx}>
              <RecordCommands state={state} navigate={navigate} openPanel={openPanel} />
              {view === "crm" ? (
                <CrmScreen route={route} />
              ) : view === "content" ? (
                <ContentScreen route={route} />
              ) : view === "campaigns" || view === "forms" ? (
                <SectionScreen route={route} />
              ) : view === "ui" ? (
                state.can_admin ? (
                  <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
                    <UIKitDemo today={state.today.date} />
                  </Suspense>
                ) : (
                  <div className="sales-center-note">
                    <p>The UI kit page is open to admins only.</p>
                  </div>
                )
              ) : (
                <>
                  {route.missing && (
                    <p className="sales-center-note sales-muted" role="status">
                      There is no page at {route.missing}, so today's Actions are shown instead.
                    </p>
                  )}
                  <Screen route={route} />
                </>
              )}
              {route.query.panel && (
                <Suspense fallback={null}>
                  <SidePanel value={route.query.panel} />
                </Suspense>
              )}
              {feedbackMode && <FeedbackLayer />}
              {route.query.fb && <FeedbackHighlight />}
            </SalesProvider>
          )}
        </div>
      </AppShell>
      <Toasts toasts={toasts} dismiss={dismiss} />
    </div>
  );
}

export default SalesApp;
