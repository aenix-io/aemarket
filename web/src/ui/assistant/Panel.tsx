// The assistant's side panel: the proposals the user's own Claude made over
// MCP, each applied or discarded here as the user, and the alerts of the
// user's rules. 440 px at the right on a wide screen, the whole screen
// below 900 px.

import { useCallback, useEffect, useRef, useState } from "react";

import { Icon } from "../icons";
import { IconButton, Portal } from "../Overlay";
import { useShortcut } from "../Shortcuts";
import { assistantApi, AssistantError, type Alert, type Proposal } from "./api";
import { useAssistant } from "./context";
import { MY_BASE, proposalIcon } from "./logic";

type Tab = "proposals" | "alerts";

function errText(e: unknown): string {
  return e instanceof AssistantError || e instanceof Error ? e.message : String(e);
}

export default function Panel() {
  const a = useAssistant();
  const [tab, setTab] = useState<Tab>(a?.tab ?? "proposals");
  const head = useRef<HTMLButtonElement>(null);
  const prevFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    prevFocus.current = document.activeElement as HTMLElement | null;
    head.current?.focus();
    return () => prevFocus.current?.focus?.({ preventScroll: true });
  }, []);
  useEffect(() => {
    if (a?.tab) setTab(a.tab);
  }, [a?.tab]);

  useShortcut("escape", () => a?.closePanel(), { label: "Close the assistant", group: "Global", allowInInput: true, hidden: true });

  if (!a) return null;
  const go = (href: string) => {
    a.navigate(href);
    if (window.innerWidth < 900) a.closePanel();
  };

  return (
    <Portal>
      <aside className="ai-panel" role="dialog" aria-label="Assistant" aria-modal="false">
        <header className="ai-head">
          <span className="ai-title">
            <Icon name="sparkle" size={16} /> Assistant
          </span>
          <div className="ai-tabs" role="tablist" aria-label="Assistant">
            {(["proposals", "alerts"] as Tab[]).map((t, i) => (
              <button key={t} ref={i === 0 ? head : undefined} type="button" role="tab" aria-selected={tab === t} className="ai-tab" onClick={() => setTab(t)}>
                {t === "proposals" ? "Proposals" : "Alerts"}
                {t === "proposals" && a.pending > 0 && <span className="ai-badge">{a.pending}</span>}
                {t === "alerts" && a.unread > 0 && <span className="ai-badge">{a.unread}</span>}
              </button>
            ))}
          </div>
          <IconButton icon="x" label="Close the assistant" shortcut="escape" onClick={a.closePanel} />
        </header>
        {tab === "proposals" ? <Proposals go={go} /> : <Alerts go={go} />}
        <footer className="ai-foot">
          <a href={`${MY_BASE}/claude`} className="ui-link" onClick={(e) => (e.preventDefault(), go(`${MY_BASE}/claude`))}>
            Connect your Claude
          </a>
          <a href={`${MY_BASE}/settings`} className="ui-link" onClick={(e) => (e.preventDefault(), go(`${MY_BASE}/settings`))}>
            My settings and changes
          </a>
        </footer>
      </aside>
    </Portal>
  );
}

function Proposals({ go }: { go: (href: string) => void }) {
  const a = useAssistant();
  const [items, setItems] = useState<Proposal[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const load = useCallback(() => {
    setErr(null);
    assistantApi.proposals("pending").then(
      (list) => {
        setItems(list);
        a?.setPending(list.length);
      },
      (e) => setErr(errText(e)),
    );
  }, [a?.setPending]);
  useEffect(load, [load]);

  if (err)
    return (
      <p className="ai-error ai-pad" role="alert">
        {err}{" "}
        <button type="button" className="ui-btn ui-btn-small" onClick={load}>
          Retry
        </button>
      </p>
    );
  if (!items) return <p className="ai-pad ui-faint">Loading…</p>;
  const update = (p: Proposal) => {
    setItems((list) => (list ?? []).map((x) => (x.id === p.id ? p : x)));
    if (p.status !== "pending") a?.setPending(Math.max(0, (a?.pending ?? 1) - 1));
  };
  if (items.length === 0)
    return (
      <div className="ai-body">
        <div className="ai-start">
          <p className="ai-hello">No proposals wait for you.</p>
          <p className="ai-note">
            When your own Claude builds a dashboard, an alert or a change of your settings for you, it puts it here; nothing changes until you press Apply.{" "}
            <a href={`${MY_BASE}/claude`} className="ui-link" onClick={(e) => (e.preventDefault(), go(`${MY_BASE}/claude`))}>
              Connect your Claude
            </a>{" "}
            if you have not yet.
          </p>
        </div>
      </div>
    );
  return (
    <div className="ai-body" aria-live="polite">
      {items.map((p) => (
        <ProposalCard key={p.id} p={p} onChange={update} />
      ))}
    </div>
  );
}

function ProposalCard({ p, onChange }: { p: Proposal; onChange: (p: Proposal) => void }) {
  const a = useAssistant();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [undone, setUndone] = useState(false);
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const run = async (what: "apply" | "discard" | "undo") => {
    setBusy(true);
    setErr(null);
    try {
      if (what === "apply") {
        onChange((await assistantApi.apply(p.id)).proposal);
        await a?.reloadSpace();
      } else if (what === "discard") {
        onChange((await assistantApi.discard(p.id, reason.trim())).proposal);
        setAsking(false);
      } else if (p.change_id) {
        a?.setSpace(await assistantApi.undo(p.change_id));
        setUndone(true);
      }
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <article className={`ai-prop ai-prop-${p.status}`} aria-label={p.summary}>
      <div className="ai-prop-head">
        <Icon name={proposalIcon(p.kind)} size={14} />
        <span>{p.summary}</span>
      </div>
      {p.reason && <p className="ai-prop-reason">{p.reason}</p>}
      {p.details && p.details.length > 0 && (
        <ul className="ai-prop-details">
          {p.details.map((d, i) => (
            <li key={i}>{d}</li>
          ))}
        </ul>
      )}
      <p className="ai-prop-when">Proposed by your Claude · {new Date(p.at).toLocaleString()}</p>
      {asking && p.status === "pending" && (
        <form
          className="ai-prop-why"
          onSubmit={(e) => {
            e.preventDefault();
            void run("discard");
          }}
        >
          <input className="ui-input" autoFocus aria-label="Why discard it (optional)" placeholder="Why not? Your Claude reads this (optional)" value={reason} onChange={(e) => setReason(e.target.value)} onKeyDown={(e) => e.key === "Escape" && (e.stopPropagation(), setAsking(false))} />
          <button type="submit" className="ui-btn ui-btn-small" disabled={busy}>
            Discard
          </button>
        </form>
      )}
      <div className="ai-prop-actions">
        {p.status === "pending" && !asking && (
          <>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={busy} onClick={() => void run("apply")}>
              Apply
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={busy} onClick={() => setAsking(true)}>
              Discard
            </button>
          </>
        )}
        {p.status === "applied" && (
          <>
            <span className="ai-prop-state">
              <Icon name="check" size={12} /> {undone ? "Applied, then undone" : "Applied"}
            </span>
            {!undone && p.change_id && (
              <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={busy} onClick={() => void run("undo")}>
                Undo
              </button>
            )}
          </>
        )}
        {p.status === "discarded" && <span className="ai-prop-state">Discarded</span>}
        {p.status === "withdrawn" && <span className="ai-prop-state">Withdrawn by your Claude</span>}
      </div>
      {err && (
        <p className="ai-error" role="alert">
          {err}
        </p>
      )}
    </article>
  );
}

function Alerts({ go }: { go: (href: string) => void }) {
  const a = useAssistant();
  const [items, setItems] = useState<Alert[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    assistantApi.alerts().then(
      (r) => {
        setItems(r.alerts);
        if (r.unread > 0) void assistantApi.readAlerts().then(() => a?.setUnread(0));
      },
      (e) => setErr(errText(e)),
    );
  }, []);
  if (err) return <p className="ai-error ai-pad">{err}</p>;
  if (!items) return <p className="ai-pad ui-faint">Loading…</p>;
  if (items.length === 0)
    return (
      <p className="ai-pad ui-faint">
        No alerts. Ask your Claude for one, for example “tell me when a deal over $50k moves”; your rules are in{" "}
        <a href={`${MY_BASE}/settings`} className="ui-link" onClick={(e) => (e.preventDefault(), go(`${MY_BASE}/settings`))}>
          My settings
        </a>
        .
      </p>
    );
  return (
    <ul className="ai-list">
      {items.map((x) => (
        <li key={x.id} className={x.read ? undefined : "ai-list-unread"}>
          <button type="button" className="ai-list-main" onClick={() => x.link && go(x.link)} disabled={!x.link}>
            <span className="ai-list-title">{x.title}</span>
            <span className="ai-list-meta">
              {x.rule} · {new Date(x.at).toLocaleString()}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}
