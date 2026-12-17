// Small shared pieces of the CRM screens (crm-ux.md section 14): a value
// with its copy button, a segmented switch, and a sandboxed frame that
// shows HTML we did not write (a mail body, a rendered email, a form page).

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";

import { Icon } from "./icons";

/** copyText puts text on the clipboard; false when the browser refused. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {
      ok = false;
    }
    ta.remove();
    return ok;
  }
}

/** CopyButton: copies text; its label turns into "Copied" for 1.5 s. */
export function CopyButton({ text, label = "Copy", what, small = true }: { text: string; label?: string; what?: string; small?: boolean }) {
  const [done, setDone] = useState<"" | "ok" | "fail">("");
  useEffect(() => {
    if (!done) {
      return;
    }
    const t = window.setTimeout(() => setDone(""), 1500);
    return () => window.clearTimeout(t);
  }, [done]);
  return (
    <button
      type="button"
      className={`ui-btn${small ? " ui-btn-small" : ""} ui-copy-btn`}
      aria-label={what ? `${label} ${what}` : label}
      onClick={async () => setDone((await copyText(text)) ? "ok" : "fail")}
    >
      <Icon name={done === "ok" ? "check" : "copy"} size={14} />
      <span aria-live="polite">{done === "ok" ? "Copied" : done === "fail" ? "Select and copy" : label}</span>
    </button>
  );
}

/** CopyField: a value in monospace, wrapped whole (never truncated), with
 *  its copy button: DNS records, embed snippets, links. */
export function CopyField({ value, what, block }: { value: string; what: string; block?: boolean }) {
  return (
    <span className={`ui-copy-field${block ? " ui-copy-block" : ""}`}>
      <code className="ui-copy-value">{value}</code>
      <CopyButton text={value} what={what} />
    </span>
  );
}

export interface SegItem<T extends string> {
  id: T;
  label: ReactNode;
  title?: string;
}

/** Segmented: one choice of a few, as pressed buttons. */
export function Segmented<T extends string>({ items, value, onChange, label }: { items: SegItem<T>[]; value: T; onChange: (v: T) => void; label: string }) {
  return (
    <div className="ui-seg ui-seg-inline" role="group" aria-label={label}>
      {items.map((it) => (
        <button key={it.id} type="button" className={it.id === value ? "ui-seg-on" : ""} aria-pressed={it.id === value} title={it.title} onClick={() => onChange(it.id)}>
          {it.label}
        </button>
      ))}
    </div>
  );
}

/** SandboxFrame: HTML in an iframe sandboxed without scripts (same origin
 *  only so the height can follow the content), on its own sheet. width
 *  narrows it to a phone; height "fit" grows it to the document. */
export function SandboxFrame({
  doc,
  title,
  width,
  minHeight = 120,
  maxHeight,
  className,
  onLayout,
}: {
  doc: string;
  title: string;
  width?: number;
  minHeight?: number;
  maxHeight?: number;
  className?: string;
  /** onLayout: called with the frame's document after it loads and whenever its size changes. */
  onLayout?: (d: Document, frame: HTMLIFrameElement) => void;
}) {
  const ref = useRef<HTMLIFrameElement>(null);
  const [h, setH] = useState(minHeight);
  const layoutRef = useRef(onLayout);
  layoutRef.current = onLayout;
  const measure = useCallback(() => {
    const f = ref.current;
    const d = f?.contentDocument;
    if (!f || !d?.documentElement) {
      return;
    }
    const next = Math.max(minHeight, d.documentElement.scrollHeight, d.body?.scrollHeight ?? 0);
    setH(maxHeight ? Math.min(next, maxHeight) : next);
    layoutRef.current?.(d, f);
  }, [minHeight, maxHeight]);
  useEffect(() => {
    const f = ref.current;
    if (!f) {
      return;
    }
    let ro: ResizeObserver | null = null;
    const onLoad = () => {
      measure();
      const d = f.contentDocument;
      if (d?.body && typeof ResizeObserver !== "undefined") {
        ro?.disconnect();
        ro = new ResizeObserver(measure);
        ro.observe(d.body);
      }
      d?.querySelectorAll("img").forEach((img) => img.addEventListener("load", measure, { once: true }));
    };
    f.addEventListener("load", onLoad);
    return () => {
      f.removeEventListener("load", onLoad);
      ro?.disconnect();
    };
  }, [measure, doc]);
  useEffect(() => {
    measure();
  }, [width, measure]);
  return (
    <iframe
      ref={ref}
      className={`ui-sandbox${className ? ` ${className}` : ""}`}
      title={title}
      sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
      referrerPolicy="no-referrer"
      srcDoc={doc}
      style={{ width: width ? `${width}px` : "100%", height: `${h}px` }}
    />
  );
}
