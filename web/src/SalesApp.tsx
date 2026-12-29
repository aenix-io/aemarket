// The app's shell at /: the UI kit's AppShell (sections in the slide-out
// sidebar, the section's screens as tabs in the header, the command palette
// over companies and people), the data the screens read (shellData.ts: who
// the visitor is, the names, and the whole Dream 100 state only on the
// Dream 100 routes), the in-module routing through history, and the toasts.

import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Logo } from "./Logo";
import { applyAppearance, persistAppearance, readAppearance, type Appearance } from "./theme";
import { useShellData } from "./shellData";
import { isOtherOrigin, productIcon, useVisibleProducts } from "./products";
import { indexState, SalesProvider, type RunResult, type SalesCtx, type ToastInput } from "./context";
import { CrmBell } from "./crm/Bell";
import { OpsBanner } from "./crm/Ops";
import { CRM_SCREENS, SECTION_SCREENS } from "./crm/screens";
import { CONTENT_SCREENS } from "./content/screens";
import { BOTTOM_ITEMS, CAMPAIGNS_TABS, STRATEGY_TABS, companyHref, CONTENT_ADMIN_TABS, CONTENT_TABS, contentHref, CRM_ADMIN_TABS, CRM_TABS, crmHref, DREAM100_TABS,
  OUTREACH_TABS, FORMS_TABS, isLegacyPath, panelValue, parseRoute, SALES_BASE, personHref, routeHref, sectionHref, sectionOf, TABS, tabOf, withQuery, type Route, type SectionView, type Tab } from "./routes";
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
import { AccountMenu } from "./ui/AccountMenu";
import { AppProviders, AppShell, type ShellSection } from "./ui/AppShell";
import { useCommands } from "./ui/CommandPalette";
import { useShortcut } from "./ui/Shortcuts";
import { useLeaveGuard } from "./ui/Unsaved";
import { useScreenPrefs } from "./ui/assistant/context";
import { AppCommands } from "./crm/commands";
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
const AttributionScreen = lazy(() => import("./screens/Attribution").then((m) => ({ default: m.AttributionScreen })));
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

function storage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** useAppearance applies the theme from localStorage (following the OS when
 *  "system") and returns it with a setter for the account menu. */
function useAppearance(): [Appearance, (a: Appearance) => void] {
  const [appearance, setAppearance] = useState<Appearance>(() => readAppearance(storage() ?? { getItem: () => null }));
  useEffect(() => {
    const mq = window.matchMedia?.("(prefers-color-scheme: dark)");
    const apply = () => applyAppearance(document.documentElement, appearance, mq?.matches ?? false);
    apply();
    mq?.addEventListener?.("change", apply);
    return () => mq?.removeEventListener?.("change", apply);
  }, [appearance]);
  const set = useCallback((a: Appearance) => {
    const st = storage();
    if (st) {
      persistAppearance(st, a);
    }
    setAppearance(a);
  }, []);
  return [appearance, set];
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
    case "attribution":
      return <AttributionScreen />;
    case "today":
      return <TodayScreen />;
    case "help":
      return <HelpScreen />;
    default:
      return <ActionsScreen />;
  }
}

/** G-chords of the Dream 100, Outreach and bottom screens: "g" then this
 *  key (crm-ux.md 3.3: T today's work, S sequences). */
const CHORDS: Partial<Record<Tab, string>> = { actions: "t", sequences: "s", help: "h" };

/** G-chords of the CRM screens (crm-ux.md 3.3). */
const CRM_CHORDS: Partial<Record<string, string>> = { deals: "d", accounts: "c", contacts: "p", tasks: "i", dashboards: "a" };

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
      ...state.companies.map((c) => record("company", c.id, c.name, c.domain ?? "", [c.domain ?? ""])),
      ...state.people.map((p) => {
        const co = p.company_id ? byId.get(p.company_id) : undefined;
        return record("person", p.id, p.name, [p.title, co].filter(Boolean).join(" · "), [p.title ?? "", co ?? ""]);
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

/** SectionScreen: the Email campaigns, Forms and Conferences sections. */
function SectionScreen({ route }: { route: Route }) {
  const Built = SECTION_SCREENS[route.view as SectionView];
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
  const [appearance, setAppearance] = useAppearance();
  const leave = useLeaveGuard();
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

  useShortcut("shift+f", () => setFeedbackMode((on) => !on), { label: "Turn feedback mode on or off", group: "Global" });

  // The URL the app shows now: a Back with unsaved changes returns to it
  // until the person answers the dialog.
  const shown = useRef(window.location.pathname + window.location.search);
  useEffect(() => {
    const onPop = () => {
      const target = window.location.pathname + window.location.search;
      if (!leave.dirty()) {
        shown.current = target;
        setRoute(parseRoute(window.location.pathname, window.location.search));
        return;
      }
      window.history.pushState(null, "", shown.current);
      void leave.confirmLeave().then((ok) => {
        if (ok) {
          window.history.pushState(null, "", target);
          shown.current = target;
          const u = new URL(target, window.location.origin);
          setRoute(parseRoute(u.pathname, u.search));
        }
      });
    };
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

  const go = useCallback((href: string, replace = false) => {
    const raw = new URL(href, window.location.origin);
    const url = isLegacyPath(raw.pathname) ? new URL(routeHref(parseRoute(raw.pathname, raw.search)), window.location.origin) : raw;
    if (url.pathname + url.search !== window.location.pathname + window.location.search) {
      window.history[replace ? "replaceState" : "pushState"](null, "", url.pathname + url.search);
    }
    shown.current = url.pathname + url.search;
    setRoute(parseRoute(url.pathname, url.search));
    window.scrollTo?.(0, 0);
  }, []);

  // navigate asks about unsaved changes when it leaves the screen (a change
  // of the query alone stays on the screen).
  const navigate = useCallback(
    (href: string, opts?: { replace?: boolean }) => {
      const next = new URL(href, window.location.origin);
      if (next.pathname === window.location.pathname || !leave.dirty()) {
        go(href, opts?.replace);
        return;
      }
      void leave.confirmLeave().then((ok) => ok && go(href, opts?.replace));
    },
    [go, leave],
  );

  // shellNavigate is navigate for the sidebar, the chords and the palette:
  // a sibling product's address is another site, loaded as a page.
  const shellNavigate = useCallback((href: string) => (isOtherOrigin(href) ? window.location.assign(href) : navigate(href)), [navigate]);

  const setQuery = useCallback((patch: Record<string, string | undefined>) => {
    const next = withQuery(routeRef.current, patch);
    window.history.replaceState(null, "", routeHref(next));
    shown.current = window.location.pathname + window.location.search;
    routeRef.current = next;
    setRoute(next);
  }, []);

  // The user's own defaults (My settings, or proposed by their Claude): a
  // screen opened without them in its address gets them once, so the
  // filters the user picks afterwards stay theirs.
  const dealsPrefs = useScreenPrefs("deals");
  const tasksPrefs = useScreenPrefs("tasks");
  const defaultsFor = useRef("");
  useEffect(() => {
    const screen = route.view === "crm" && !route.id ? (route.crm ?? "deals") : "";
    const at = window.location.pathname;
    if (!screen || defaultsFor.current === at) {
      if (!screen) defaultsFor.current = "";
      return;
    }
    const prefs = screen === "deals" ? dealsPrefs : screen === "tasks" ? tasksPrefs : null;
    if (!prefs?.loaded) return;
    defaultsFor.current = at;
    const patch: Record<string, string> = {};
    for (const [k, v] of Object.entries(prefs.filters)) {
      if (!(k in route.query) && v) patch[k] = v;
    }
    if (Object.keys(patch).length > 0) setQuery(patch);
  }, [route, dealsPrefs, tasksPrefs, setQuery]);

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
  const active = view === "crm" || view === "campaigns" || view === "forms" || view === "conferences" || view === "strategy" || view === "content" || view === "ui" ? null : tabOf(view);
  const section = sectionOf(route);
  const allowed = (t: Tab) => (t === "help" ? true : t === "import" ? !!me?.can_write : !!me?.can_admin);
  // A reviewer sees the CFP review of the forms naming them and the
  // conferences of those forms, and nothing else.
  const reviewer = me?.role === "reviewer";
  const reviewing = view === "conferences" || (view === "forms" && route.sub === "review" && !route.id);
  useEffect(() => {
    if (reviewer && !reviewing) {
      window.history.replaceState(null, "", sectionHref("forms", "review"));
      setRoute(parseRoute(window.location.pathname, window.location.search));
    }
  }, [reviewer, reviewing]);
  // The sibling products the visitor has a role in, after aemarket's own
  // sections; their pages are loaded whole (shellNavigate).
  const siblings = useVisibleProducts(load.kind === "noaccess" ? undefined : me?.products);
  const productSections: ShellSection[] = siblings.map((p) => ({ id: `product:${p.id}`, label: p.label, icon: productIcon(p), href: p.url, tabs: [] }));
  const sections: ShellSection[] =
    load.kind === "noaccess"
      ? []
      : reviewer
        ? [
            { id: "forms", label: "CFP review", icon: "form", href: sectionHref("forms", "review"), tabs: [] },
            { id: "conferences", label: "Conferences", icon: "event", href: sectionHref("conferences"), tabs: [] },
            ...productSections,
          ]
        : [
          {
            id: "dream100",
            label: "Dream 100",
            icon: "star",
            href: routeHref({ view: "actions", query: {} }),
            tabs: DREAM100_TABS.map((t) => ({ id: t.tab, label: t.label, href: routeHref({ view: t.tab, query: {} }), chord: CHORDS[t.tab] })),
          },
          {
            id: "crm",
            label: "CRM",
            icon: "deal",
            href: crmHref("deals"),
            tabs: CRM_TABS.filter((t) => !CRM_ADMIN_TABS.has(t.tab) || me?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: crmHref(t.tab), chord: CRM_CHORDS[t.tab] })),
          },
          {
            id: "outreach",
            label: "Outreach",
            icon: "sequence",
            href: routeHref({ view: "sequences", query: {} }),
            chord: "o",
            tabs: OUTREACH_TABS.filter((t) => (!t.admin || me?.can_admin) && (!t.write || me?.can_write)).map((t) => ({ id: t.tab, label: t.label, href: routeHref({ view: t.tab, query: {} }), chord: CHORDS[t.tab] })),
          },
          {
            id: "attribution",
            label: "Attribution",
            icon: "chart",
            href: routeHref({ view: "attribution", query: {} }),
            chord: "r",
            tabs: [],
          },
          {
            id: "campaigns",
            label: "Email campaigns",
            icon: "send",
            href: sectionHref("campaigns"),
            chord: "n",
            tabs: CAMPAIGNS_TABS.filter((t) => !t.admin || me?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: sectionHref("campaigns", t.tab), chord: t.tab === "campaigns" ? "m" : undefined })),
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
            id: "conferences",
            label: "Conferences",
            icon: "event",
            href: sectionHref("conferences"),
            chord: "e",
            tabs: [],
          },
          ...(me?.can_strategy_read || me?.can_admin
            ? [
                {
                  id: "strategy",
                  label: "Strategy",
                  icon: "flag" as const,
                  href: sectionHref("strategy"),
                  tabs: STRATEGY_TABS.filter((t) => !t.write || me?.can_strategy_write || me?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: sectionHref("strategy", t.tab) })),
                },
              ]
            : []),
          {
            id: "content",
            label: "Content",
            icon: "text",
            href: contentHref("articles"),
            chord: "w",
            tabs: CONTENT_TABS.filter((t) => !CONTENT_ADMIN_TABS.has(t.tab) || me?.can_admin).map((t) => ({ id: t.tab, label: t.label, href: contentHref(t.tab) })),
          },
          ...productSections,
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
  const activeTab = view === "crm" ? (route.crm ?? "deals") : view === "campaigns" || view === "forms" || view === "conferences" ? (route.sub ?? null) : view === "strategy" ? (route.sub ?? "dashboard") : view === "content" ? (route.content ?? "articles") : active;
  const openPanel = useCallback((kind: "company" | "person", id: string) => setQuery({ panel: panelValue(kind, id) }), [setQuery]);
  const shellSection = sections.find((x) => x.id === section);
  const shellTab = shellSection?.tabs.find((t) => t.id === activeTab);
  const pageTitle = view === "ui" ? "UI kit" : shellTab && shellSection ? `${shellTab.label} · ${shellSection.label}` : shellSection?.label;
  const routeKey = routeHref({ ...route, query: {} });

  const signOut = () => {
    const f = document.createElement("form");
    f.method = "post";
    f.action = "/auth/logout";
    document.body.appendChild(f);
    f.submit();
  };
  const account = (
    <AccountMenu
      login={me?.me}
      theme={appearance.mode}
      onTheme={(mode) => setAppearance({ ...appearance, mode })}
      items={[
        ...(me && load.kind === "ok" && me.can_write
          ? [{ id: "feedback", label: "Feedback mode", checked: feedbackMode, shortcut: "shift+f", run: () => setFeedbackMode(!feedbackMode) }]
          : []),
        ...(me?.aeman_url ? [{ id: "aeman", label: "Open aeman", icon: "external" as const, run: () => window.location.assign(me.aeman_url as string) }] : []),
      ]}
      signOut={signOut}
    />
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
        navigate={shellNavigate}
        title={view === "ui" ? "UI kit" : undefined}
        bell={
          load.kind === "ok" && !reviewer ? (
            <CrmBell navigate={navigate} today={state?.today.date ?? me?.today ?? new Date().toISOString().slice(0, 10)} />
          ) : undefined
        }
        account={account}
        mainId={MAIN_ID}
        pageTitle={pageTitle}
        routeKey={routeKey}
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
              <AppCommands navigate={navigate} canWrite={state.can_write} canAdmin={!!state.can_admin} />
              {view === "crm" ? (
                <CrmScreen route={route} />
              ) : view === "content" ? (
                <ContentScreen route={route} />
              ) : view === "campaigns" || view === "forms" || view === "conferences" || view === "strategy" ? (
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
