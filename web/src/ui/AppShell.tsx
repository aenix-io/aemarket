// AppShell: the global layout (crm-ux.md 3.1 as decided by the owner). The
// left sidebar holds top-level sections only ("Dream 100", "CRM") and the
// setup items at the bottom; it is a slide-out panel: collapsed by default to
// a rail of icons, it slides out with labels when the pointer rests on it
// (over the content; never right after a click in it, so a click that
// follows lands on the content) and closes as the pointer leaves, or
// is pinned open by its toggle, "[" or ⌘\ (remembered). On narrow screens it
// is a drawer over the content that closes on Esc or a press outside. The
// header row shows the active section's screens as horizontal tabs, then the
// command palette button, the reminders bell slot and the account slot.

import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";

import { CommandPaletteProvider, useCommands, usePalette } from "./CommandPalette";
import { Icon, type IconName } from "./icons";
import { Menu, platformMac, Popover, Tooltip, type MenuItem } from "./Overlay";
import { formatKeys } from "./keys";
import type { Command } from "./palette";
import { ShortcutProvider, useShortcut, useShortcutRegistry } from "./Shortcuts";
import { ToastProvider } from "./Toast";
import { UnsavedProvider } from "./Unsaved";
import { AssistantProvider } from "./assistant/context";
import { AssistantButton, usePersonalShell } from "./assistant/shell";

const useIsoLayoutEffect = typeof document === "undefined" ? useEffect : useLayoutEffect;

export interface ShellTab {
  id: string;
  label: string;
  href: string;
  badge?: number;
  /** chord: the second key of "G <key>" that goes to this tab. */
  chord?: string;
}

export interface ShellSection {
  id: string;
  label: string;
  icon: IconName;
  href: string;
  tabs: ShellTab[];
  /** bottom: a setup item at the bottom of the sidebar. */
  bottom?: boolean;
  badge?: number;
  chord?: string;
}

export interface AppShellProps {
  brand: ReactNode;
  sections: ShellSection[];
  activeSection: string | null;
  activeTab: string | null;
  navigate: (href: string) => void;
  /** bell: the reminders bell (popover with its own badge). */
  bell?: ReactNode;
  /** account: theme switch, feedback toggle, sign out. */
  account?: ReactNode;
  /** banner: a thin bar under the header (offline, errors). */
  banner?: ReactNode;
  /** title: the header's text when the section has no tabs. */
  title?: string;
  children: ReactNode;
  mainId?: string;
  /** pageTitle: the open screen's name for document.title and the route
   *  announcement; a record page may refine it with usePageTitle. */
  pageTitle?: string;
  /** routeKey: changes when the screen changes (the path, not the query);
   *  focus then moves to the page's heading and the new page is announced. */
  routeKey?: string;
  /** appName: the suffix of document.title. */
  appName?: string;
}

export const SIDEBAR_KEY = "aemarket.sidebar.pinned";

/** PEEK_REST_MS: how long the pointer rests on the rail before it slides out. */
export const PEEK_REST_MS = 350;
export const NARROW_PX = 900;

function readPinned(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_KEY) === "1";
  } catch {
    return false;
  }
}

/** AppProviders: the keyboard registry, the command palette, toasts and
 *  the unsaved-changes guard. */
export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <ShortcutProvider>
      <ToastProvider>
        <UnsavedProvider>
          <CommandPaletteProvider>
            <AssistantProvider>{children}</AssistantProvider>
          </CommandPaletteProvider>
        </UnsavedProvider>
      </ToastProvider>
    </ShortcutProvider>
  );
}

const TitleCtx = createContext<((t: string | null) => void) | null>(null);

/** usePageTitle names the open record in document.title and the route
 *  announcement ("Equinix · Deals"). */
export function usePageTitle(title: string | null | undefined) {
  const set = useContext(TitleCtx);
  useEffect(() => {
    if (!set || !title) {
      return;
    }
    set(title);
    return () => set(null);
  }, [set, title]);
}

/** fitTabs: how many tabs fit in width when the rest go to a "More" menu
 *  of moreW; the active tab always stays visible. Pure. */
export function fitTabs(widths: readonly number[], width: number, moreW: number, active: number): { shown: number[]; hidden: number[] } {
  const all = widths.map((_, i) => i);
  const total = widths.reduce((a, b) => a + b, 0);
  if (total <= width) {
    return { shown: all, hidden: [] };
  }
  const room = width - moreW;
  const shown: number[] = [];
  let used = active >= 0 ? widths[active] : 0;
  for (const i of all) {
    if (i === active) {
      continue;
    }
    if (used + widths[i] > room) {
      break;
    }
    used += widths[i];
    shown.push(i);
  }
  if (active >= 0 && (active < widths.length) && (used <= room || shown.length === 0)) {
    shown.push(active);
  }
  shown.sort((a, b) => a - b);
  return { shown, hidden: all.filter((i) => !shown.includes(i)) };
}

/** SectionTabs: the active section's screens as header tabs; the ones that
 *  do not fit go to a "More" menu, so none is lost at a narrow width. */
function SectionTabs({ section, activeTab, link, go }: { section: ShellSection; activeTab: string | null; link: (href: string) => { href: string; onClick: (e: MouseEvent<HTMLAnchorElement>) => void }; go: (href: string) => void }) {
  const box = useRef<HTMLElement>(null);
  const measure = useRef<HTMLDivElement>(null);
  const moreRef = useRef<HTMLButtonElement>(null);
  const [width, setWidth] = useState(0);
  const [widths, setWidths] = useState<number[]>([]);
  const [more, setMore] = useState(false);
  const sig = section.tabs.map((t) => t.label + (t.badge ?? "")).join("|");
  useIsoLayoutEffect(() => {
    const el = measure.current;
    if (el) {
      setWidths(Array.from(el.children).map((c) => (c as HTMLElement).getBoundingClientRect().width + 2));
    }
  }, [sig, activeTab]);
  useEffect(() => {
    const el = box.current;
    if (!el || typeof ResizeObserver === "undefined") {
      return;
    }
    const on = () => setWidth(el.getBoundingClientRect().width);
    on();
    const ro = new ResizeObserver(on);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const active = section.tabs.findIndex((t) => t.id === activeTab);
  const fit = width > 0 && widths.length === section.tabs.length ? fitTabs(widths, width, 76, active) : { shown: section.tabs.map((_, i) => i), hidden: [] };
  const hiddenTabs = fit.hidden.map((i) => section.tabs[i]);
  const items: MenuItem[] = hiddenTabs.map((t) => ({ id: t.id, label: t.badge ? `${t.label} (${t.badge})` : t.label, checked: t.id === activeTab ? true : undefined, run: () => go(t.href) }));
  return (
    <nav ref={box} className="ui-section-tabs" aria-label={section.label} data-fb="tabs">
      <div ref={measure} className="ui-section-tabs-measure" aria-hidden="true">
        {section.tabs.map((t) => (
          <span key={t.id} className={`ui-section-tab${t.id === activeTab ? " ui-section-tab-on" : ""}`}>
            {t.label}
            {t.badge ? <span className="ui-tab-count ui-tnum">{t.badge}</span> : null}
          </span>
        ))}
      </div>
      {fit.shown.map((i) => {
        const t = section.tabs[i];
        const on = t.id === activeTab;
        return (
          <a key={t.id} {...link(t.href)} className={`ui-section-tab${on ? " ui-section-tab-on" : ""}`} aria-current={on ? "page" : undefined} data-fb={`tab.${t.id}`}>
            {t.label}
            {t.badge ? <span className="ui-tab-count ui-tnum">{t.badge}</span> : null}
          </a>
        );
      })}
      {hiddenTabs.length > 0 && (
        <>
          <button ref={moreRef} type="button" className="ui-section-tab ui-section-more" aria-haspopup="menu" aria-expanded={more} onClick={() => setMore((o) => !o)}>
            More
            <Icon name="chevron-down" size={14} />
          </button>
          <Menu open={more} onClose={() => setMore(false)} anchor={moreRef} items={items} label={`More of ${section.label}`} align="end" />
        </>
      )}
    </nav>
  );
}

/** AppShell renders inside AppProviders (it registers shortcuts and
 *  navigation commands). */
export function AppShell(props: AppShellProps) {
  const p = usePersonalShell(props);
  const [pinned, setPinned] = useState(() => (typeof window === "undefined" ? false : readPinned()));
  const [peek, setPeek] = useState(false);
  const [narrow, setNarrow] = useState(() => typeof window !== "undefined" && window.innerWidth < NARROW_PX);
  const [drawer, setDrawer] = useState(false);
  const drawerRef = useRef<HTMLElement>(null);
  const peekTimer = useRef<number | undefined>(undefined);
  // held: a click in the rail keeps it closed until the pointer leaves it,
  // so the slide-out never lands over what the next click aims at.
  const held = useRef(false);
  const palette = usePalette();
  const [recordTitle, setRecordTitle] = useState<string | null>(null);
  const [announce, setAnnounce] = useState("");
  const [needH1, setNeedH1] = useState(false);
  const mainRef = useRef<HTMLElement>(null);
  const firstRoute = useRef(true);
  const title = recordTitle && p.pageTitle ? `${recordTitle} · ${p.pageTitle}` : (recordTitle ?? p.pageTitle ?? "");

  useEffect(() => {
    document.title = title ? `${title} · ${p.appName ?? "aemarket"}` : (p.appName ?? "aemarket");
  }, [title, p.appName]);

  // On a new screen: announce it, and move focus to its heading so a
  // keyboard or screen-reader user starts at the top of the new page. A
  // screen without a visible h1 gets the shell's hidden one.
  useEffect(() => {
    if (p.routeKey === undefined) {
      return;
    }
    const first = firstRoute.current;
    firstRoute.current = false;
    let tries = 0;
    let timer = 0;
    const look = () => {
      const main = mainRef.current;
      if (!main) {
        return;
      }
      const h1 = Array.from(main.querySelectorAll<HTMLElement>("h1")).find((h) => !h.classList.contains("ui-shell-h1"));
      if (!h1 && tries++ < 20) {
        timer = window.setTimeout(look, 50);
        return;
      }
      setNeedH1(!h1);
      if (first) {
        return;
      }
      setAnnounce(document.title.replace(/ · [^·]+$/, ""));
      const target = h1 ?? main.querySelector<HTMLElement>("h1.ui-shell-h1") ?? main;
      if (!target.hasAttribute("tabindex")) {
        target.setAttribute("tabindex", "-1");
      }
      const at = document.activeElement;
      // a dialog or the palette that took focus on its own keeps it
      if (!at || at === document.body || !at.closest("[role=dialog]")) {
        target.focus({ preventScroll: true });
      }
    };
    timer = window.setTimeout(look, 0);
    return () => window.clearTimeout(timer);
  }, [p.routeKey]);

  useEffect(() => {
    const mq = window.matchMedia?.(`(max-width: ${NARROW_PX - 1}px)`);
    if (!mq) {
      return;
    }
    const on = () => {
      setNarrow(mq.matches);
      setDrawer(false);
    };
    on();
    mq.addEventListener?.("change", on);
    return () => mq.removeEventListener?.("change", on);
  }, []);
  useEffect(() => {
    try {
      window.localStorage.setItem(SIDEBAR_KEY, pinned ? "1" : "0");
    } catch {
      // remembered when storage allows
    }
  }, [pinned]);
  useEffect(() => {
    if (!drawer) {
      return;
    }
    const onDown = (e: PointerEvent) => {
      if (!drawerRef.current?.contains(e.target as Node)) {
        setDrawer(false);
      }
    };
    document.addEventListener("pointerdown", onDown, true);
    return () => document.removeEventListener("pointerdown", onDown, true);
  }, [drawer]);

  const toggle = () => (narrow ? setDrawer((d) => !d) : setPinned((v) => !v));
  useShortcut("[", toggle, { label: "Expand or collapse the sidebar", group: "Global" });
  useShortcut("mod+\\", toggle, { label: "Expand or collapse the sidebar", group: "Global", id: "Global:sidebar-mod", allowInInput: true });
  useShortcut("escape", () => setDrawer(false), { label: "Close the sidebar", group: "Global", enabled: drawer, hidden: true });

  // G-chords and palette navigation for every section and tab
  const go = (href: string) => {
    setDrawer(false);
    p.navigate(href);
  };
  const chords: { keys: string; label: string; href: string }[] = [];
  for (const s of p.sections) {
    if (s.chord) {
      chords.push({ keys: `g ${s.chord}`, label: `Go to ${s.label}`, href: s.href });
    }
    for (const t of s.tabs) {
      if (t.chord) {
        chords.push({ keys: `g ${t.chord}`, label: `Go to ${s.label} › ${t.label}`, href: t.href });
      }
    }
  }
  const navRef = useRef(go);
  navRef.current = go;
  useChordShortcuts(chords, (href) => navRef.current(href));
  useCommands((): Command[] =>
    p.sections.flatMap((s) => [
      { id: `nav:${s.id}`, label: s.label, kind: "nav" as const, icon: s.icon, keywords: [`go to ${s.label}`], shortcut: s.chord ? `g ${s.chord}` : undefined, run: () => go(s.href) },
      ...s.tabs.map((t) => ({ id: `nav:${s.id}:${t.id}`, label: `${s.label} › ${t.label}`, kind: "nav" as const, icon: s.icon, keywords: [t.label, `go to ${t.label}`], shortcut: t.chord ? `g ${t.chord}` : undefined, run: () => go(t.href) })),
    ]),
  );

  const section = p.sections.find((s) => s.id === p.activeSection);
  const expanded = narrow ? drawer : pinned || peek;
  const link = (href: string, onClick?: () => void) => ({
    href,
    onClick: (e: MouseEvent<HTMLAnchorElement>) => {
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
        return;
      }
      e.preventDefault();
      onClick?.();
      go(href);
    },
  });

  const item = (s: ShellSection) => {
    const on = s.id === p.activeSection;
    const a = (
      <a {...link(s.href)} className={`ui-nav-item${on ? " ui-nav-on" : ""}`} aria-current={on ? "page" : undefined} aria-label={expanded ? undefined : s.label}>
        <Icon name={s.icon} size={20} />
        <span className="ui-nav-label">{s.label}</span>
        {s.badge ? <span className="ui-nav-badge ui-tnum">{s.badge}</span> : null}
      </a>
    );
    return <li key={s.id}>{expanded ? a : <Tooltip label={s.label} shortcut={s.chord ? `g ${s.chord}` : undefined} side="right">{a}</Tooltip>}</li>;
  };

  const sidebar = (
    <nav
      ref={drawerRef}
      inert={narrow && !drawer ? true : undefined}
      className={`ui-sidebar${expanded ? " ui-sidebar-open" : ""}${pinned && !narrow ? " ui-sidebar-pinned" : ""}${narrow ? " ui-sidebar-drawer" : ""}`}
      aria-label="Sections"
      onPointerMove={() => {
        // hover intent: it opens once the pointer rests on the rail, not
        // while it passes across it
        if (!narrow && !pinned && !peek && !held.current) {
          window.clearTimeout(peekTimer.current);
          peekTimer.current = window.setTimeout(() => setPeek(true), PEEK_REST_MS);
        }
      }}
      onPointerDown={() => {
        if (!narrow && !pinned) {
          held.current = true;
          window.clearTimeout(peekTimer.current);
        }
      }}
      onClick={(e) => {
        if (!narrow && !pinned && (e.target as HTMLElement).closest("a")) {
          setPeek(false);
        }
      }}
      onPointerLeave={() => {
        held.current = false;
        window.clearTimeout(peekTimer.current);
        setPeek(false);
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape" && narrow) {
          setDrawer(false);
        }
      }}
    >
      <div className="ui-sidebar-brand">
        {p.brand}
        <Tooltip label={pinned ? "Collapse the sidebar" : "Keep the sidebar open"} shortcut="[" side="right">
          <button type="button" className="ui-icon-btn ui-sidebar-toggle" aria-label={narrow ? "Close the sidebar" : pinned ? "Collapse the sidebar" : "Keep the sidebar open"} aria-expanded={expanded} onClick={toggle}>
            <Icon name="sidebar" />
          </button>
        </Tooltip>
      </div>
      <ul className="ui-nav">{p.sections.filter((s) => !s.bottom).map(item)}</ul>
      <ul className="ui-nav ui-nav-bottom">{p.sections.filter((s) => s.bottom).map(item)}</ul>
    </nav>
  );

  return (
    <div className={`ui-shell${pinned && !narrow ? " ui-shell-pinned" : ""}${narrow ? " ui-shell-narrow" : ""}`}>
      {sidebar}
      {narrow && drawer && <div className="ui-drawer-scrim" aria-hidden="true" />}
      <div className="ui-shell-main">
        <header className="ui-topbar" data-fb="header">
          {narrow && (
            <button type="button" className="ui-icon-btn" aria-label="Open the sidebar" aria-expanded={drawer} onClick={() => setDrawer(true)}>
              <Icon name="sidebar" />
            </button>
          )}
          {section && section.tabs.length > 0 ? (
            <SectionTabs section={section} activeTab={p.activeTab} link={link} go={go} />
          ) : (
            <span className="ui-topbar-title">{p.title ?? section?.label ?? ""}</span>
          )}
          <span className="ui-toolbar-gap" />
          <Tooltip label="Search or run a command" shortcut="mod+k">
            <button type="button" className="ui-search-button" onClick={() => palette?.open()} aria-keyshortcuts="Meta+K Control+K" aria-label="Search or run a command">
              <Icon name="search" size={14} />
              <span className="ui-search-label">Search or run a command</span>
              {/* drawn by CSS from data-kbd: no text node, so the button's
                  name stays exactly its visible label (WCAG 2.5.3) */}
              <span aria-hidden="true" className="ui-kbd ui-search-kbd" data-kbd={formatKeys("mod+k", platformMac()).join(" ")} />
            </button>
          </Tooltip>
          <AssistantButton />
          {p.bell}
          {p.account}
        </header>
        {p.banner}
        <main ref={mainRef} id={p.mainId} tabIndex={-1} className="ui-shell-content">
          {needH1 && title && (
            <h1 className="ui-shell-h1 ui-visually-hidden" tabIndex={-1}>
              {title}
            </h1>
          )}
          <TitleCtx.Provider value={setRecordTitle}>{p.children}</TitleCtx.Provider>
        </main>
        <div className="ui-visually-hidden" role="status" aria-live="polite" aria-atomic="true">
          {announce}
        </div>
      </div>
    </div>
  );
}

/** useChordShortcuts registers "g x" navigation chords. */
function useChordShortcuts(chords: { keys: string; label: string; href: string }[], go: (href: string) => void) {
  const sig = chords.map((c) => c.keys + c.href).join("|");
  const reg = useShortcutRegistry();
  useEffect(() => {
    const offs = chords.map((c) => reg.register({ id: `nav:${c.keys}`, keys: c.keys, label: c.label, group: "Go to", run: () => go(c.href) }));
    return () => offs.forEach((o) => o());
  }, [reg, sig]);
}

/** Bell: the reminders bell with a count of unseen items; the popover body
 *  is the caller's (reminders, replies, mentions, failed sends). */
export function Bell({ count, children, label = "Reminders", onOpenChange }: { count: number; children: ReactNode; label?: string; onOpenChange?: (open: boolean) => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpenState] = useState(false);
  const setOpen = (next: boolean | ((o: boolean) => boolean)) => {
    const v = typeof next === "function" ? next(open) : next;
    if (v !== open) {
      setOpenState(v);
      onOpenChange?.(v);
    }
  };
  return (
    <>
      <Tooltip label={count ? `${label}: ${count} new` : label}>
        <button ref={ref} type="button" className="ui-icon-btn ui-bell" aria-label={count ? `${label}, ${count} new` : label} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          <Icon name="bell" />
          {count > 0 && <span className="ui-bell-badge ui-tnum">{count > 99 ? "99+" : count}</span>}
        </button>
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label={label} align="end" width={360} className="ui-bell-pop">
        {children}
      </Popover>
    </>
  );
}

