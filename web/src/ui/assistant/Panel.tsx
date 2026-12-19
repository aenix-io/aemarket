// The assistant's side panel: the conversation with streamed answers, the
// tools it read, the numbers linked to their records, proposals to apply or
// discard, the history of conversations and the alerts of the user's rules.
// 440 px at the right on a wide screen, the whole screen below 900 px.

import { Fragment, useCallback, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { Icon } from "../icons";
import { IconButton, Portal } from "../Overlay";
import { useShortcut } from "../Shortcuts";
import { ask, assistantApi, AssistantError, type Alert, type ConversationBrief, type Proposal } from "./api";
import { useAssistant } from "./context";
import { EMPTY_CHAT, failLast, fromConversation, markdown, onEvent, setProposal, startQuestion, type Chat, type ChatItem, type Inline, type MdBlock } from "./logic";

type Tab = "chat" | "history" | "alerts";

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export default function Panel() {
  const a = useAssistant();
  const [tab, setTab] = useState<Tab>("chat");
  const [chat, setChat] = useState<Chat>(EMPTY_CHAT);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const ctl = useRef<AbortController | null>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const prevFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    prevFocus.current = document.activeElement as HTMLElement | null;
    input.current?.focus();
    return () => {
      ctl.current?.abort();
      prevFocus.current?.focus?.({ preventScroll: true });
    };
  }, []);

  useShortcut("escape", () => a?.closePanel(), { label: "Close the assistant", group: "Global", allowInInput: true, hidden: true });

  const send = useCallback(
    async (text: string) => {
      const q = text.trim();
      if (!q || busy || !a?.status?.connected) return;
      setTab("chat");
      setDraft("");
      setBusy(true);
      const c = new AbortController();
      ctl.current = c;
      setChat((x) => startQuestion(x, q));
      let conv = chat.conversation;
      try {
        await ask(
          { conversation: conv, text: q, route: window.location.pathname + window.location.search },
          (e) => {
            if (e.event === "conversation") conv = e.data.id;
            setChat((x) => onEvent(x, e));
          },
          c.signal,
        );
        setChat((x) => failLast(x, "The answer stopped before it was complete. Ask again."));
      } catch (e) {
        setChat((x) => failLast(x, c.signal.aborted ? "Stopped." : errText(e)));
      } finally {
        setBusy(false);
        ctl.current = null;
      }
    },
    [a?.status?.connected, busy, chat.conversation],
  );

  // A question from the palette or another screen is asked at once.
  useEffect(() => {
    if (!a?.pending || !a.status?.connected || busy) return;
    const q = a.takePending();
    if (q) {
      setChat(EMPTY_CHAT);
      void send(q);
    }
  }, [a?.pending, a?.status?.connected, busy]);

  useEffect(() => {
    const el = list.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [chat]);

  if (!a) return null;
  const connected = !!a.status?.connected;
  const go = (href: string) => {
    a.navigate(href);
    if (window.innerWidth < 900) a.closePanel();
  };

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void send(draft);
    }
  };

  return (
    <Portal>
      <aside className="ai-panel" role="dialog" aria-label="Ask AI" aria-modal="false">
        <header className="ai-head">
          <span className="ai-title">
            <Icon name="sparkle" size={16} /> Ask AI
          </span>
          <div className="ai-tabs" role="tablist" aria-label="Assistant">
            {(["chat", "history", "alerts"] as Tab[]).map((t) => (
              <button key={t} type="button" role="tab" aria-selected={tab === t} className="ai-tab" onClick={() => setTab(t)}>
                {t === "chat" ? "Chat" : t === "history" ? "History" : "Alerts"}
                {t === "alerts" && a.unread > 0 && <span className="ai-badge">{a.unread}</span>}
              </button>
            ))}
          </div>
          <IconButton
            icon="plus"
            label="New conversation"
            onClick={() => {
              ctl.current?.abort();
              setChat(EMPTY_CHAT);
              setTab("chat");
              input.current?.focus();
            }}
          />
          <IconButton icon="x" label="Close the assistant" shortcut="escape" onClick={a.closePanel} />
        </header>

        {tab === "history" && <History onOpen={(c) => (setChat(c), setTab("chat"))} current={chat.conversation} />}
        {tab === "alerts" && <Alerts go={go} />}
        {tab === "chat" && (
          <>
            <div className="ai-body" ref={list} aria-live="polite">
              {!connected && (
                <div className="ai-off" role="status">
                  <Icon name="lock" size={20} />
                  <p className="ai-off-title">The assistant is not connected</p>
                  <p>
                    It answers once an administrator adds the Claude API key to this product. Everything else works as before, and your own dashboards and settings stay available.
                  </p>
                  <p>
                    <a href="/my/dashboards" className="ui-link" onClick={(e) => (e.preventDefault(), go("/my/dashboards"))}>
                      My dashboards
                    </a>{" "}
                    ·{" "}
                    <a href="/my/settings" className="ui-link" onClick={(e) => (e.preventDefault(), go("/my/settings"))}>
                      My settings
                    </a>
                  </p>
                </div>
              )}
              {connected && chat.items.length === 0 && (
                <div className="ai-start">
                  <p className="ai-hello">Ask about your data, build a dashboard for yourself or change how {a.status?.product ?? "the product"} looks for you.</p>
                  <ul className="ai-suggest" aria-label="Suggestions">
                    {(a.status?.suggestions ?? []).map((s) => (
                      <li key={s}>
                        <button type="button" className="ai-chipbtn" onClick={() => void send(s)}>
                          {s}
                        </button>
                      </li>
                    ))}
                  </ul>
                  <p className="ai-note">Answers come from the same data and rights you have. Changes are only proposed: nothing is saved until you press Apply.</p>
                </div>
              )}
              {chat.items.map((it, i) => (
                <Item
                  key={i}
                  it={it}
                  conversation={chat.conversation}
                  go={go}
                  onProposal={(p) => setChat((x) => setProposal(x, p))}
                />
              ))}
            </div>
            <form
              className="ai-compose"
              onSubmit={(e) => {
                e.preventDefault();
                void send(draft);
              }}
            >
              <textarea
                ref={input}
                rows={1}
                value={draft}
                disabled={!connected}
                placeholder={connected ? "Ask anything about your data…" : "The assistant is not connected"}
                aria-label="Your question"
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={onKey}
              />
              {busy ? (
                <button type="button" className="ui-btn ui-btn-small" onClick={() => ctl.current?.abort()}>
                  Stop
                </button>
              ) : (
                <button type="submit" className="ui-btn ui-btn-small ui-btn-primary" disabled={!connected || !draft.trim()}>
                  Ask
                </button>
              )}
            </form>
          </>
        )}
      </aside>
    </Portal>
  );
}

function Item({ it, conversation, go, onProposal }: { it: ChatItem; conversation?: string; go: (href: string) => void; onProposal: (p: Proposal) => void }) {
  if (it.kind === "user") {
    return <div className="ai-q">{it.text}</div>;
  }
  return (
    <div className="ai-a" aria-busy={it.streaming}>
      {it.tools.length > 0 && (
        <ul className="ai-steps" aria-label="What the assistant read">
          {it.tools.map((t) => (
            <li key={t.id} className={`ai-step ai-step-${t.status}`}>
              <Icon name={t.status === "running" ? "spinner" : t.status === "done" ? "check" : "alert"} size={12} />
              {t.label}
            </li>
          ))}
        </ul>
      )}
      {it.text ? <Answer text={it.text} go={go} /> : it.streaming && !it.tools.length && <p className="ai-thinking">Thinking…</p>}
      {it.proposals.map((p) => (
        <ProposalCard key={p.id} p={p} conversation={conversation} onChange={onProposal} />
      ))}
      {it.error && (
        <p className="ai-error" role="alert">
          {it.error}
        </p>
      )}
    </div>
  );
}

function ProposalCard({ p, conversation, onChange }: { p: Proposal; conversation?: string; onChange: (p: Proposal) => void }) {
  const a = useAssistant();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [undone, setUndone] = useState(false);
  const run = async (what: "apply" | "discard" | "undo") => {
    if (!conversation) return;
    setBusy(true);
    setErr(null);
    try {
      if (what === "apply") {
        const r = await assistantApi.apply(conversation, p.id);
        onChange(r.proposal);
        await a?.reloadSpace();
      } else if (what === "discard") {
        onChange((await assistantApi.discard(conversation, p.id)).proposal);
      } else if (p.change_id) {
        a?.setSpace(await assistantApi.undo(p.change_id));
        setUndone(true);
      }
    } catch (e) {
      setErr(e instanceof AssistantError ? e.message : errText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className={`ai-prop ai-prop-${p.status}`}>
      <div className="ai-prop-head">
        <Icon name={p.kind === "dashboard" ? "chart" : p.kind === "rule" ? "bell" : p.kind.startsWith("action:") ? "task" : "settings"} size={14} />
        <span>{p.summary}</span>
      </div>
      <div className="ai-prop-actions">
        {p.status === "pending" && (
          <>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={busy} onClick={() => void run("apply")}>
              Apply
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={busy} onClick={() => void run("discard")}>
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
      </div>
      {err && (
        <p className="ai-error" role="alert">
          {err}
        </p>
      )}
    </div>
  );
}

export function Answer({ text, go }: { text: string; go: (href: string) => void }) {
  return (
    <div className="ai-md">
      {markdown(text).map((b, i) => (
        <Block key={i} b={b} go={go} />
      ))}
    </div>
  );
}

function Block({ b, go }: { b: MdBlock; go: (href: string) => void }) {
  switch (b.type) {
    case "p":
      return <p>{inl(b.parts, go)}</p>;
    case "h":
      return <p className="ai-md-h">{inl(b.parts, go)}</p>;
    case "ul":
      return (
        <ul>
          {b.items.map((x, i) => (
            <li key={i}>{inl(x, go)}</li>
          ))}
        </ul>
      );
    case "ol":
      return (
        <ol>
          {b.items.map((x, i) => (
            <li key={i}>{inl(x, go)}</li>
          ))}
        </ol>
      );
    case "code":
      return <pre className="ai-md-code">{b.text}</pre>;
    case "table":
      return (
        <div className="ai-md-table">
          <table>
            <thead>
              <tr>
                {b.head.map((h, i) => (
                  <th key={i} style={{ textAlign: b.align[i] ?? "left" }}>
                    {inl(h, go)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {b.rows.map((r, i) => (
                <tr key={i}>
                  {r.map((c, j) => (
                    <td key={j} style={{ textAlign: b.align[j] ?? "left" }}>
                      {inl(c, go)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
  }
}

function inl(parts: Inline[], go: (href: string) => void): ReactNode {
  return parts.map((p, i) => {
    switch (p.t) {
      case "text":
        return <Fragment key={i}>{p.text}</Fragment>;
      case "b":
        return <strong key={i}>{inl(p.parts, go)}</strong>;
      case "i":
        return <em key={i}>{inl(p.parts, go)}</em>;
      case "code":
        return <code key={i}>{p.text}</code>;
      case "link":
        return (
          <a
            key={i}
            href={p.href}
            className="ui-link"
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              go(p.href);
            }}
          >
            {p.text}
          </a>
        );
    }
  });
}

function History({ onOpen, current }: { onOpen: (c: Chat) => void; current?: string }) {
  const [items, setItems] = useState<ConversationBrief[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const load = useCallback(() => {
    assistantApi.conversations().then(setItems, (e) => setErr(errText(e)));
  }, []);
  useEffect(load, [load]);
  if (err) return <p className="ai-error ai-pad">{err}</p>;
  if (!items) return <p className="ai-pad ui-faint">Loading…</p>;
  if (items.length === 0) return <p className="ai-pad ui-faint">No conversations yet. Your questions are kept here, only for you.</p>;
  return (
    <ul className="ai-list">
      {items.map((c) => (
        <li key={c.id} className={c.id === current ? "ai-list-current" : undefined}>
          <button
            type="button"
            className="ai-list-main"
            onClick={() =>
              void assistantApi.conversation(c.id).then(
                (x) => onOpen(fromConversation(x)),
                (e) => setErr(errText(e)),
              )
            }
          >
            <span className="ai-list-title">{c.title}</span>
            <span className="ai-list-meta">{new Date(c.updated).toLocaleString()}</span>
          </button>
          <IconButton
            icon="trash"
            label={`Delete “${c.title}”`}
            onClick={() => void assistantApi.deleteConversation(c.id).then(load, (e) => setErr(errText(e)))}
          />
        </li>
      ))}
    </ul>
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
        No alerts. Ask for one, for example “tell me when a deal over $50k moves”; your rules are in{" "}
        <a href="/my/settings" className="ui-link" onClick={(e) => (e.preventDefault(), go("/my/settings"))}>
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
