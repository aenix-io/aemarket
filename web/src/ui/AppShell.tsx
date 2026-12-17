// AppShell: the global layout (crm-ux.md 3.1 as decided by the owner). The
// left sidebar holds top-level sections only ("Dream 100", "CRM") and the
// setup items at the bottom; it is a slide-out panel: collapsed by default to
// a rail of icons, it slides out with labels on hover (over the content) or
// is pinned open by its toggle, "[" or ⌘\ (remembered). On narrow screens it
// is a drawer over the content that closes on Esc or a press outside. The
// header row shows the active section's screens as horizontal tabs, then the
// command palette button, the reminders bell slot and the account slot.

import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";

import { CommandPaletteProvider, useCommands, usePalette } from "./CommandPalette";
import { Icon, type IconName } from "./icons";
import { Kbd, Popover, Tooltip } from "./Overlay";
import type { Command } from "./palette";
import { ShortcutProvider, useShortcut, useShortcutRegistry } from "./Shortcuts";
import { ToastProvider } from "./Toast";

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
}

export const SIDEBAR_KEY = "aemarket.sidebar.pinned";
export const NARROW_PX = 900;

function readPinned(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_KEY) === "1";
  } catch {
    return false;
  }
}

/** AppProviders: the keyboard registry, the command palette and toasts. */
export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <ShortcutProvider>
      <ToastProvider>
        <CommandPaletteProvider>{children}</CommandPaletteProvider>
      </ToastProvider>
    </ShortcutProvider>
  );
}

/** AppShell renders inside AppProviders (it registers shortcuts and
 *  navigation commands). */
export function AppShell(p: AppShellProps) {
  const [pinned, setPinned] = useState(() => (typeof window === "undefined" ? false : readPinned()));
  const [peek, setPeek] = useState(false);
  const [narrow, setNarrow] = useState(() => typeof window !== "undefined" && window.innerWidth < NARROW_PX);
  const [drawer, setDrawer] = useState(false);
  const drawerRef = useRef<HTMLElement>(null);
  const peekTimer = useRef<number | undefined>(undefined);
  const palette = usePalette();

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
  useShortcut("mod+\\", toggle, { label: "Expand or collapse the sidebar", group: "Global", id: "Global:sidebar-mod", allowInInput: true, hidden: true });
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
      className={`ui-sidebar${expanded ? " ui-sidebar-open" : ""}${pinned && !narrow ? " ui-sidebar-pinned" : ""}${narrow ? " ui-sidebar-drawer" : ""}`}
      aria-label="Sections"
      onPointerEnter={() => {
        if (!narrow && !pinned) {
          window.clearTimeout(peekTimer.current);
          peekTimer.current = window.setTimeout(() => setPeek(true), 250);
        }
      }}
      onPointerLeave={() => {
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
            <nav className="ui-section-tabs" aria-label={section.label} data-fb="tabs">
              {section.tabs.map((t) => {
                const on = t.id === p.activeTab;
                return (
                  <a key={t.id} {...link(t.href)} className={`ui-section-tab${on ? " ui-section-tab-on" : ""}`} aria-current={on ? "page" : undefined} data-fb={`tab.${t.id}`}>
                    {t.label}
                    {t.badge ? <span className="ui-tab-count ui-tnum">{t.badge}</span> : null}
                  </a>
                );
              })}
            </nav>
          ) : (
            <h1 className="ui-topbar-title">{p.title ?? section?.label ?? ""}</h1>
          )}
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-search-button" onClick={() => palette?.open()} aria-keyshortcuts="Meta+K Control+K">
            <Icon name="search" size={14} />
            <span>Search or run a command</span>
            <Kbd keys="mod+k" />
          </button>
          {p.bell}
          {p.account}
        </header>
        {p.banner}
        <main id={p.mainId} tabIndex={-1} className="ui-shell-content">
          {p.children}
        </main>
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

