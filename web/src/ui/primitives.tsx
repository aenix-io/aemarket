// Small shared pieces: Badge, Chip (option colors), Avatar, Tabs, EmptyState,
// Skeleton, ErrorState (crm-ux.md 2.4, 13.1–13.3).

import { useEffect, useId, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from "react";

import { Icon, type IconName } from "./icons";
import { hueOf, type Hue } from "./types";
import { technicalAllowed } from "../errors";

export function Badge({ children, tone = "neutral", title }: { children: ReactNode; tone?: "neutral" | "accent" | "success" | "warning" | "danger"; title?: string }) {
  return (
    <span className={`ui-badge ui-badge-${tone}`} title={title}>
      {children}
    </span>
  );
}

export interface ChipProps {
  children: ReactNode;
  /** hue: one of the eight option colors; the label always shows, so color
   *  never carries meaning alone. */
  hue?: Hue | string;
  icon?: IconName;
  onRemove?: () => void;
  removeLabel?: string;
  onClick?: () => void;
  dashed?: boolean;
  title?: string;
}

export function Chip({ children, hue, icon, onRemove, removeLabel, onClick, dashed, title }: ChipProps) {
  const h = hue ? hueOf(hue) : undefined;
  const cls = `ui-chip${h ? ` ui-hue-${h}` : ""}${dashed ? " ui-chip-dashed" : ""}${onClick ? " ui-chip-btn" : ""}`;
  const body = (
    <>
      {h && !icon && <span className="ui-chip-dot" aria-hidden="true" />}
      {icon && <Icon name={icon} size={12} />}
      <span className="ui-chip-label">{children}</span>
    </>
  );
  return (
    <span className={cls} title={title}>
      {onClick ? (
        <button type="button" className="ui-chip-main" onClick={onClick}>
          {body}
        </button>
      ) : (
        body
      )}
      {onRemove && (
        <button type="button" className="ui-chip-x" aria-label={removeLabel ?? `Remove ${typeof children === "string" ? children : ""}`.trim()} onClick={onRemove}>
          <Icon name="x" size={12} />
        </button>
      )}
    </span>
  );
}

/** initials: up to two letters from a name ("Anna Schmidt" → "AS"). */
export function initials(name: string): string {
  const words = name
    .replace(/[^\p{L}\p{N}\s-]/gu, " ")
    .split(/[\s-]+/)
    .filter(Boolean);
  if (words.length === 0) {
    return "?";
  }
  if (words.length === 1) {
    return words[0].slice(0, 2).toUpperCase();
  }
  return (words[0][0] + words[words.length - 1][0]).toUpperCase();
}

/** avatarHue: a stable hue per name, so a person keeps one color. */
export function avatarHue(name: string): Hue {
  const hues: Hue[] = ["blue", "teal", "green", "orange", "purple", "red", "yellow"];
  let h = 0;
  for (const ch of name) {
    h = (h * 31 + ch.codePointAt(0)!) >>> 0;
  }
  return hues[h % hues.length];
}

export function Avatar({ name, src, size = 24, title }: { name: string; src?: string; size?: number; title?: string }) {
  const style = { width: size, height: size, fontSize: Math.max(9, Math.round(size * 0.42)) };
  if (src) {
    return <img className="ui-avatar" src={src} alt={name} title={title ?? name} style={style} />;
  }
  return (
    <span className={`ui-avatar ui-hue-${avatarHue(name)}`} role="img" aria-label={name} title={title ?? name} style={style}>
      {initials(name)}
    </span>
  );
}

/** AvatarStack: up to max avatars, then "+N". */
export function AvatarStack({ names, max = 3, size = 22 }: { names: string[]; max?: number; size?: number }) {
  const shown = names.slice(0, max);
  const rest = names.length - shown.length;
  return (
    <span className="ui-avatar-stack" aria-label={names.join(", ")}>
      {shown.map((n) => (
        <Avatar key={n} name={n} size={size} />
      ))}
      {rest > 0 && (
        <span className="ui-avatar ui-avatar-more" style={{ width: size, height: size, fontSize: Math.round(size * 0.42) }} aria-hidden="true">
          +{rest}
        </span>
      )}
    </span>
  );
}

export interface TabItem {
  id: string;
  label: string;
  count?: number;
  icon?: IconName;
}

/** Tabs: a WAI-ARIA tablist with roving focus (arrows, Home, End); the panel
 *  is rendered by the caller with tabPanelProps. */
export function Tabs({ items, value, onChange, label, idBase }: { items: TabItem[]; value: string; onChange: (id: string) => void; label: string; idBase?: string }) {
  const auto = useId();
  const base = idBase ?? auto;
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  // aria-controls only names a panel that is on the page: the open tab's,
  // when the screen draws it with tabPanelProps
  const [panel, setPanel] = useState(false);
  useEffect(() => {
    setPanel(!!document.getElementById(`${base}-panel-${value}`));
  });
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const i = items.findIndex((t) => t.id === value);
    let next = -1;
    if (e.key === "ArrowRight") {
      next = (i + 1) % items.length;
    } else if (e.key === "ArrowLeft") {
      next = (i - 1 + items.length) % items.length;
    } else if (e.key === "Home") {
      next = 0;
    } else if (e.key === "End") {
      next = items.length - 1;
    }
    if (next >= 0) {
      e.preventDefault();
      onChange(items[next].id);
      refs.current[next]?.focus();
    }
  };
  return (
    <div role="tablist" aria-label={label} className="ui-tabs" onKeyDown={onKey}>
      {items.map((t, i) => (
        <button
          key={t.id}
          ref={(el) => {
            refs.current[i] = el;
          }}
          type="button"
          role="tab"
          id={`${base}-tab-${t.id}`}
          aria-selected={t.id === value}
          aria-controls={t.id === value && panel ? `${base}-panel-${t.id}` : undefined}
          tabIndex={t.id === value ? 0 : -1}
          className={`ui-tab${t.id === value ? " ui-tab-on" : ""}`}
          onClick={() => onChange(t.id)}
        >
          {t.icon && <Icon name={t.icon} size={14} />}
          {t.label}
          {t.count !== undefined && <span className="ui-tab-count ui-tnum">{t.count}</span>}
        </button>
      ))}
    </div>
  );
}

export function tabPanelProps(idBase: string, id: string) {
  return { role: "tabpanel" as const, id: `${idBase}-panel-${id}`, "aria-labelledby": `${idBase}-tab-${id}`, tabIndex: 0 };
}

export interface EmptyAction {
  label: string;
  run: () => void;
}

/** EmptyState: the object's icon, one sentence, one primary button and at
 *  most one secondary; no box, no illustration (crm-ux.md 13.1). */
export function EmptyState({ icon, text, primary, secondary }: { icon: IconName; text: string; primary?: EmptyAction; secondary?: EmptyAction }) {
  return (
    <div className="ui-empty">
      <Icon name={icon} size={32} className="ui-empty-icon" />
      <p>{text}</p>
      {(primary || secondary) && (
        <div className="ui-empty-actions">
          {secondary && (
            <button type="button" className="ui-btn" onClick={secondary.run}>
              {secondary.label}
            </button>
          )}
          {primary && (
            <button type="button" className="ui-btn ui-btn-primary" onClick={primary.run}>
              {primary.label}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

export const SKELETON_DELAY = 150;

/** useDelayed turns true only after ms, so fast loads never flash a skeleton. */
export function useDelayed(ms = SKELETON_DELAY): boolean {
  const [on, setOn] = useState(ms === 0);
  useEffect(() => {
    if (ms === 0) {
      return;
    }
    const t = window.setTimeout(() => setOn(true), ms);
    return () => window.clearTimeout(t);
  }, [ms]);
  return on;
}

const WIDTHS = [72, 48, 88, 60, 36, 80, 54, 66];

/** Skeleton: grey shapes of the content that is loading — rows, cards, a
 *  chart frame or text lines — shown after 150 ms. */
export function Skeleton({ shape, count = 8, delay = SKELETON_DELAY, columns = 5 }: { shape: "row" | "card" | "chart" | "text"; count?: number; delay?: number; columns?: number }) {
  const on = useDelayed(delay);
  if (!on) {
    return <div className="ui-skeleton-wait" aria-busy="true" />;
  }
  const label = <span className="ui-visually-hidden">Loading…</span>;
  switch (shape) {
    case "row":
      return (
        <div className="ui-skeleton" role="status" aria-busy="true">
          {label}
          {Array.from({ length: count }, (_, i) => (
            <div key={i} className="ui-sk-row">
              {Array.from({ length: columns }, (_, c) => (
                <span key={c} className="ui-sk-bar" style={{ width: `${WIDTHS[(i + c * 3) % WIDTHS.length]}%` }} />
              ))}
            </div>
          ))}
        </div>
      );
    case "card":
      return (
        <div className="ui-skeleton ui-sk-cards" role="status" aria-busy="true">
          {label}
          {Array.from({ length: count }, (_, i) => (
            <div key={i} className="ui-sk-card">
              <span className="ui-sk-bar" style={{ width: `${WIDTHS[i % WIDTHS.length]}%` }} />
              <span className="ui-sk-bar ui-sk-thin" style={{ width: "50%" }} />
              <span className="ui-sk-bar ui-sk-thin" style={{ width: "70%" }} />
            </div>
          ))}
        </div>
      );
    case "chart":
      return (
        <div className="ui-skeleton ui-sk-chart" role="status" aria-busy="true">
          {label}
          {Array.from({ length: 12 }, (_, i) => (
            <span key={i} className="ui-sk-col" style={{ height: `${30 + ((i * 37) % 60)}%` }} />
          ))}
        </div>
      );
    case "text":
      return (
        <div className="ui-skeleton" role="status" aria-busy="true">
          {label}
          {Array.from({ length: count }, (_, i) => (
            <span key={i} className="ui-sk-bar ui-sk-line" style={{ width: `${WIDTHS[i % WIDTHS.length] + 10}%` }} />
          ))}
        </div>
      );
  }
}

/** ErrorState: in place of content that failed to load — the sentence and
 *  Retry (or a way back, where retrying cannot help); the error code and
 *  the server's technical part sit behind "Technical details", which only
 *  administrators get. The rest of the app stays usable. */
export function ErrorState({
  text,
  code,
  details,
  onRetry,
  back,
}: {
  text: string;
  code?: string;
  details?: string;
  onRetry?: () => void;
  back?: { label: string; href: string; onClick?: (e: MouseEvent<HTMLAnchorElement>) => void };
}) {
  const tech = [code, details].filter(Boolean).join(" · ");
  return (
    <div className="ui-error-state" role="alert">
      <Icon name="alert" size={24} className="ui-error-icon" />
      <p>{text}</p>
      {tech && technicalAllowed() && (
        <details className="ui-error-details">
          <summary>Technical details</summary>
          <code className="ui-error-code">{tech}</code>
        </details>
      )}
      {back && (
        <a className="ui-btn" href={back.href} onClick={back.onClick}>
          {back.label}
        </a>
      )}
      {onRetry && (
        <button type="button" className="ui-btn" onClick={onRetry}>
          Retry
        </button>
      )}
    </div>
  );
}

/** StatusDot: verified / pending / failed, always with its text label. */
export function StatusDot({ status, label, word }: { status: "ok" | "pending" | "failed"; label: string; word?: string }) {
  return (
    <span className={`ui-status ui-status-${status}`}>
      <span className="ui-status-dot" aria-hidden="true" />
      {word && <strong className="ui-status-word">{word}:</strong>}
      {label}
    </span>
  );
}

/** SkipLink: a link that shows on keyboard focus and moves focus to the
 *  first control inside target (the record's composer, crm-ux.md 7.1),
 *  so it is not dozens of Tab presses away. */
export function SkipLink({ target, children }: { target: string; children: ReactNode }) {
  return (
    <a
      href={`#${target}`}
      className="ui-skip-inline"
      onClick={(e) => {
        e.preventDefault();
        const t = document.getElementById(target);
        const f = t?.querySelector<HTMLElement>("textarea, input:not([type=hidden]), button, [tabindex='0']") ?? t;
        t?.scrollIntoView?.({ block: "nearest" });
        f?.focus({ preventScroll: true });
      }}
    >
      {children}
    </a>
  );
}
