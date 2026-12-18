// Board: the pipeline kanban (crm-ux.md 5). Columns show count, total and
// weighted totals with the stage's probability bar; cards show rotting as a
// graded left stripe plus "N days in Stage"; cards move by pointer drag (a
// 4 px threshold separates a drag from the click that opens the card) or by
// keyboard (Space picks up, arrows move, Space drops, Esc cancels, a live
// region announces); Won and Lost drop zones appear while dragging; quick add
// opens an inline card editor at the bottom of a column. A click opens the
// card in the side panel; Enter or a double click opens its own page, and
// Shift+Enter the side panel.

import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";

import { announce, columnsOf, columnTotals, kbdMove, kbdPick, moveCard, rotLabel, rotting, type BoardCard, type KbdDrag, type Stage } from "./board";
import { formatDate, formatLong, relativeDate } from "./dates";
import { Icon } from "./icons";
import { formatCompact, formatMoney, parseAmount } from "./money";
import { Menu, type MenuItem } from "./Overlay";
import { AvatarStack, Avatar, Chip } from "./primitives";
import { useShortcutDocs } from "./Shortcuts";
import { useToast } from "./Toast";
import { measureTargets, useDrag } from "./useDrag";
import { count, formatNumber } from "./format";
import { userName } from "../users";

export const WON = "__won";
export const LOST = "__lost";

export interface QuickAddInput {
  title: string;
  company: string;
  amount: number | null;
}

export interface BoardProps {
  stages: Stage[];
  cards: BoardCard[];
  currency: string;
  today: string;
  /** onMove saves a move; a rejected promise sends the card back with the reason. */
  onMove: (cardId: string, stage: string, index: number) => void | Promise<void>;
  onWon: (cardId: string) => void;
  onLost: (cardId: string) => void;
  onOpen: (cardId: string, opts: { full: boolean }) => void;
  /** onQuickAdd creates a card and returns its id. */
  onQuickAdd?: (stage: string, input: QuickAddInput) => string | Promise<string>;
  rate?: (currency: string) => number;
  /** big: which total the column header shows large. */
  big?: "weighted" | "total";
  compact?: boolean;
  openCard?: string;
  label?: string;
  /** onPlan: a card without a next step offers to plan one; the anchor is
   *  the button the form opens beside. */
  onPlan?: (cardId: string, anchor: HTMLElement) => void;
}

export function Board(p: BoardProps) {
  const toastApi = useToast();
  const [local, setLocal] = useState<BoardCard[] | null>(null);
  const cards = local ?? p.cards;
  useEffect(() => setLocal(null), [p.cards]);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [adding, setAdding] = useState<string | null>(p.cards.length === 0 && p.stages[0] ? p.stages[0].id : null);
  const [kbd, setKbd] = useState<KbdDrag | null>(null);
  const [live, setLive] = useState("");
  const [focus, setFocus] = useState<{ col: number; index: number }>({ col: 0, index: 0 });
  const [menuFor, setMenuFor] = useState<string | null>(null);
  const boardRef = useRef<HTMLDivElement>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const cardRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const headRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const colScrollers = useRef<Map<string, HTMLDivElement>>(new Map());
  const stageById = useMemo(() => new Map(p.stages.map((s) => [s.id, s])), [p.stages]);
  const cols = useMemo(() => columnsOf(cards, p.stages), [cards, p.stages]);
  const byId = useMemo(() => new Map(cards.map((c) => [c.id, c])), [cards]);

  useShortcutDocs("Lists and boards", [
    { keys: "left", label: "Previous column on the board" },
    { keys: "right", label: "Next column on the board" },
    { keys: "space", label: "Pick up or drop a card" },
  ]);

  const doMove = async (id: string, stage: string, index: number) => {
    const before = cards;
    const card = byId.get(id);
    if (!card) {
      return;
    }
    const fromStage = card.stage;
    const fromIndex = cols[fromStage].indexOf(id);
    if (fromStage === stage && fromIndex === index) {
      return;
    }
    setLocal(moveCard(cards, id, stage, index));
    try {
      await p.onMove(id, stage, index);
      if (fromStage !== stage) {
        toastApi.change(`${card.title} moved to ${stageById.get(stage)?.label ?? stage}`, () => p.onMove(id, fromStage, fromIndex));
      }
    } catch (err) {
      setLocal(before);
      const el = cardRefs.current.get(id);
      el?.classList.add("ui-shake");
      window.setTimeout(() => el?.classList.remove("ui-shake"), 400);
      toastApi.toast({ text: `${card.title} was not moved: ${err instanceof Error ? err.message : String(err)}`, tone: "error", actions: [{ label: "Open deal", run: () => p.onOpen(id, { full: false }) }] });
    }
  };

  // The Won and Lost zones float over the bottom of the board while a card
  // is dragged; they are measured first, so a drop on them wins over the
  // column under them.
  const drag = useDrag({
    getTargets: (item) => {
      const all = measureTargets(rootRef.current, item, "y");
      return [...all.filter((t) => t.id === WON || t.id === LOST), ...all.filter((t) => t.id !== WON && t.id !== LOST)];
    },
    onDrop: (item, hit) => {
      if (!hit) {
        return;
      }
      if (hit.target === WON) {
        p.onWon(item);
      } else if (hit.target === LOST) {
        p.onLost(item);
      } else {
        void doMove(item, hit.target, hit.index);
      }
    },
    onClick: (item) => p.onOpen(item, { full: false }),
    autoScroll: () => [boardRef.current, ...colScrollers.current.values()],
  });

  const visibleStages = p.stages;
  const sizes = visibleStages.map((s) => cols[s.id].filter((id) => id !== kbd?.card).length);

  const focusCard = (col: number, index: number) => {
    const s = visibleStages[col];
    const id = s && cols[s.id][index];
    setFocus({ col, index });
    if (id) {
      requestAnimationFrame(() => cardRefs.current.get(id)?.focus());
      // with a card open in the side panel, the panel follows the focus
      // (crm-ux.md 3.1), as J/K do in the lists
      if (p.openCard && p.openCard !== id) {
        p.onOpen(id, { full: false });
      }
    }
  };

  const onCardKey = (e: KeyboardEvent<HTMLDivElement>, card: BoardCard, col: number, index: number) => {
    if (kbd) {
      if (e.key === "ArrowLeft" || e.key === "ArrowRight" || e.key === "ArrowUp" || e.key === "ArrowDown") {
        e.preventDefault();
        const next = kbdMove(kbd, e.key, sizes);
        setKbd(next);
        const st = visibleStages[next.col];
        setLive(announce(card.title, st.label, next.index, sizes[next.col] + 1, "moved"));
      } else if (e.key === " " || e.key === "Enter") {
        e.preventDefault();
        const st = visibleStages[kbd.col];
        setLive(announce(card.title, st.label, kbd.index, sizes[kbd.col] + 1, "dropped"));
        setKbd(null);
        void doMove(card.id, st.id, kbd.index);
        requestAnimationFrame(() => cardRefs.current.get(card.id)?.focus());
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setLive(announce(card.title, visibleStages[kbd.fromCol].label, kbd.fromIndex, sizes[kbd.fromCol] + 1, "cancelled"));
        setKbd(null);
      }
      return;
    }
    switch (e.key) {
      case " ":
        e.preventDefault();
        setKbd(kbdPick(card.id, col, index));
        setLive(`${announce(card.title, visibleStages[col].label, index, cols[card.stage].length, "picked up")} Use the arrow keys to move, Space to drop, Escape to cancel.`);
        return;
      case "Enter":
        e.preventDefault();
        p.onOpen(card.id, { full: !e.shiftKey });
        return;
      case "ArrowDown":
      case "j":
        e.preventDefault();
        focusCard(col, Math.min(cols[visibleStages[col].id].length - 1, index + 1));
        return;
      case "ArrowUp":
      case "k":
        e.preventDefault();
        focusCard(col, Math.max(0, index - 1));
        return;
      case "ArrowRight":
      case "ArrowLeft": {
        e.preventDefault();
        let c = col;
        do {
          c += e.key === "ArrowRight" ? 1 : -1;
        } while (c >= 0 && c < visibleStages.length && cols[visibleStages[c].id].length === 0);
        if (c >= 0 && c < visibleStages.length) {
          focusCard(c, Math.min(index, cols[visibleStages[c].id].length - 1));
        }
        return;
      }
    }
  };

  // the card that takes Tab: the remembered one, or the first card on the board
  const tabStop = (() => {
    const s = visibleStages[focus.col];
    if (s && cols[s.id][focus.index]) {
      return focus;
    }
    const c = visibleStages.findIndex((st) => cols[st.id].length > 0);
    return { col: Math.max(0, c), index: 0 };
  })();
  const draggingId = drag.state?.item ?? kbd?.card;
  const dragging = !!drag.state;
  const hit = drag.state?.hit;

  const stageMenu = (s: Stage): MenuItem[] => [
    { id: "collapse", label: collapsed[s.id] ? "Expand column" : "Collapse column", icon: collapsed[s.id] ? "expand" : "minus", run: () => setCollapsed((c) => ({ ...c, [s.id]: !c[s.id] })) },
    { id: "add", label: "Add deal here", icon: "plus", disabled: !p.onQuickAdd, run: () => setAdding(s.id) },
  ];

  return (
    <div ref={rootRef} className={`ui-board${p.compact ? " ui-board-compact" : ""}${dragging ? " ui-board-dragging" : ""}`} aria-label={p.label ?? "Pipeline board"}>
      <div ref={boardRef} className="ui-board-cols" role="list">
        {visibleStages.map((s, ci) => {
          const t = columnTotals(cards, s, p.rate);
          const ids = cols[s.id];
          const isTarget = hit?.target === s.id;
          const isKbdTarget = kbd?.col === ci;
          if (collapsed[s.id]) {
            return (
              <div key={s.id} role="listitem" className={`ui-bcol ui-bcol-collapsed${isTarget ? " ui-bcol-target" : ""}`} data-drop-id={s.id}>
                <button type="button" className="ui-bcol-strip" aria-label={`${s.label}, ${count(t.count, "deal")}. Expand column`} onClick={() => setCollapsed((c) => ({ ...c, [s.id]: false }))}>
                  <span className="ui-bcol-strip-text">
                    {s.label} · <span className="ui-tnum">{t.count}</span>
                  </span>
                </button>
              </div>
            );
          }
          let slot = 0;
          const shownIds = ids;
          return (
            <section key={s.id} role="listitem" aria-label={`${s.label}: ${count(t.count, "deal")}`} className={`ui-bcol${isTarget || isKbdTarget ? " ui-bcol-target" : ""}`}>
              <header className="ui-bcol-head">
                <div className="ui-bcol-title">
                  <h3 title={s.label}>{s.label}</h3>
                  <button
                    ref={(el) => {
                      if (el) headRefs.current.set(s.id, el);
                    }}
                    type="button"
                    className="ui-icon-btn"
                    aria-label={`${s.label}: column menu`}
                    aria-haspopup="menu"
                    onClick={() => setMenuFor(s.id)}
                  >
                    <Icon name="more" size={14} />
                  </button>
                </div>
                <div className="ui-bcol-stats ui-tnum" title={`${count(t.count, "deal")}, total ${formatMoney(t.sum, p.currency)}, weighted at ${s.probability}%: ${formatMoney(Math.round(t.weighted), p.currency)}`}>
                  <span>{formatNumber(t.count)}</span>
                  <span className={p.big === "total" ? "ui-strong" : undefined}>{formatCompact(t.sum, p.currency)}</span>
                  <span className={p.big !== "total" ? "ui-strong" : undefined} aria-label={`weighted ${formatCompact(t.weighted, p.currency)}`}>weighted {formatCompact(t.weighted, p.currency)}</span>
                </div>
                <div className="ui-prob" role="img" aria-label={`Probability ${s.probability}%`}>
                  <span style={{ width: `${s.probability}%` }} />
                </div>
              </header>
              <div
                ref={(el) => {
                  if (el) colScrollers.current.set(s.id, el);
                }}
                className="ui-bcol-body"
                data-drop-id={s.id}
              >
                {shownIds.length === 0 && <div className="ui-bcol-empty">Drop deals here</div>}
                {shownIds.map((id, index) => {
                  const c = byId.get(id) as BoardCard;
                  const src = id === draggingId;
                  const before = !src && ((isTarget && hit?.index === slot) || (kbd && isKbdTarget && kbd.index === slot && kbd.card !== id));
                  if (!src) {
                    slot++;
                  }
                  return (
                    <div key={id} className="ui-bcard-slot">
                      {before && <div className="ui-drop-line" aria-hidden="true" />}
                      <CardView
                        card={c}
                        stage={s}
                        today={p.today}
                        compact={p.compact}
                        open={p.openCard === id}
                        source={src && !!drag.state}
                        picked={kbd?.card === id}
                        tabIndex={tabStop.col === ci && tabStop.index === index ? 0 : -1}
                        refCb={(el) => {
                          if (el) cardRefs.current.set(id, el);
                          else cardRefs.current.delete(id);
                        }}
                        handle={drag.handleProps(id)}
                        onKeyDown={(e) => onCardKey(e, c, ci, index)}
                        onFocus={() => setFocus({ col: ci, index })}
                        onDoubleClick={() => p.onOpen(id, { full: true })}
                        onPlan={p.onPlan ? (el) => p.onPlan!(id, el) : undefined}
                      />
                    </div>
                  );
                })}
                {((isTarget && hit?.index === slot) || (kbd && isKbdTarget && kbd.index === slot)) && <div className="ui-drop-line" aria-hidden="true" />}
                {adding === s.id && p.onQuickAdd ? (
                  <QuickAdd
                    stage={s}
                    currency={p.currency}
                    onCancel={() => setAdding(null)}
                    onSubmit={async (input, open) => {
                      const id = await p.onQuickAdd!(s.id, input);
                      if (open) {
                        setAdding(null);
                        p.onOpen(id, { full: false });
                      }
                    }}
                  />
                ) : (
                  p.onQuickAdd && (
                    <button type="button" className="ui-bcol-add" onClick={() => setAdding(s.id)}>
                      <Icon name="plus" size={14} />
                      Add deal
                    </button>
                  )
                )}
              </div>
            </section>
          );
        })}
      </div>
      <div className={`ui-terminal${dragging ? " ui-terminal-on" : ""}`} aria-hidden={!dragging}>
        <div className={`ui-dropzone ui-dropzone-won${hit?.target === WON ? " ui-dropzone-hot" : ""}`} data-drop-id={WON}>
          <Icon name="trophy" size={18} />
          Won
        </div>
        <div className={`ui-dropzone ui-dropzone-lost${hit?.target === LOST ? " ui-dropzone-hot" : ""}`} data-drop-id={LOST}>
          <Icon name="x" size={18} />
          Lost
        </div>
      </div>
      {drag.state && byId.get(drag.state.item) && (
        <div className="ui-drag-ghost ui-bcard-ghost" style={{ left: drag.state.point.x - drag.state.offset.x, top: drag.state.point.y - drag.state.offset.y, width: drag.state.size.w }}>
          <CardView card={byId.get(drag.state.item)!} stage={stageById.get(byId.get(drag.state.item)!.stage)!} today={p.today} compact={p.compact} tabIndex={-1} />
        </div>
      )}
      <div className="ui-visually-hidden" aria-live="assertive" role="status">
        {live}
      </div>
      {menuFor && <Menu open onClose={() => setMenuFor(null)} anchor={{ current: headRefs.current.get(menuFor) ?? null }} items={stageMenu(stageById.get(menuFor)!)} label="Column menu" />}
    </div>
  );
}

interface CardViewProps {
  card: BoardCard;
  stage: Stage;
  today: string;
  compact?: boolean;
  open?: boolean;
  source?: boolean;
  picked?: boolean;
  tabIndex: number;
  refCb?: (el: HTMLDivElement | null) => void;
  handle?: { onPointerDown: (e: ReactPointerEvent<HTMLElement>) => void };
  onKeyDown?: (e: KeyboardEvent<HTMLDivElement>) => void;
  onFocus?: () => void;
  /** onDoubleClick opens the card's own page. */
  onDoubleClick?: () => void;
  /** onPlan turns "No next step" into a button that plans one. */
  onPlan?: (anchor: HTMLElement) => void;
}

/** CardView: one deal card (crm-ux.md 5.2). */
export function CardView({ card, stage, today, compact, open, source, picked, tabIndex, refCb, handle, onKeyDown, onFocus, onDoubleClick, onPlan }: CardViewProps) {
  const rot = rotting(card, stage);
  const pastClose = card.close ? card.close < today : false;
  return (
    <div
      ref={refCb}
      role="button"
      aria-roledescription="Draggable deal"
      aria-pressed={picked || undefined}
      aria-current={open || undefined}
      tabIndex={tabIndex}
      data-drag-id={card.id}
      className={`ui-bcard ui-rot-${rot}${source ? " ui-dragging-src" : ""}${picked ? " ui-bcard-picked" : ""}${open ? " ui-bcard-open" : ""}`}
      onKeyDown={onKeyDown}
      onFocus={onFocus}
      onDoubleClick={onDoubleClick}
      aria-keyshortcuts="Enter Shift+Enter Space"
      {...handle}
    >
      <div className="ui-bcard-title">
        <span className="ui-clamp-2">{card.title}</span>
        {rot !== "none" && (
          <span className={`ui-rot-mark ui-rot-mark-${rot}`} title={rotLabel(card, stage)}>
            <Icon name="alert" size={14} label={rotLabel(card, stage)} />
          </span>
        )}
        {card.priority ? (
          <span className="ui-bcard-prio" title={`Priority ${card.priority}`}>
            {Array.from({ length: card.priority }, (_, i) => (
              <Icon key={i} name="star" size={12} />
            ))}
          </span>
        ) : null}
      </div>
      {card.company && (
        <div>
          <Chip icon="company">{card.company}</Chip>
        </div>
      )}
      <div className="ui-bcard-meta ui-tnum">
        <span>{card.amount ? formatMoney(card.amount.amount, card.amount.currency) : "—"}</span>
        {card.close && (
          <span className={pastClose ? "ui-danger-text" : undefined} title={formatLong(card.close)}>
            · {formatDate(card.close, today)}
          </span>
        )}
      </div>
      {!compact && (
        <>
          {card.nextTask ? (
            <div className={`ui-bcard-next${card.nextTask.due && card.nextTask.due < today ? " ui-danger-text" : ""}`}>
              <Icon name={card.nextTask.kind === "call" ? "call" : card.nextTask.kind === "meeting" || card.nextTask.kind === "lunch" ? "meeting" : card.nextTask.kind === "email" ? "mail" : "task"} size={14} />
              <span className="ui-ellipsis">{card.nextTask.text}</span>
              {card.nextTask.due && <span className="ui-faint"> · {relativeDate(card.nextTask.due, today)}</span>}
            </div>
          ) : onPlan ? (
            <div className="ui-bcard-next ui-warning-text">
              <button
                type="button"
                className="ui-bcard-plan"
                aria-label={`Plan the next step for ${card.title}`}
                onPointerDown={(e) => e.stopPropagation()}
                onKeyDown={(e) => e.stopPropagation()}
                onClick={(e) => {
                  e.stopPropagation();
                  onPlan(e.currentTarget);
                }}
              >
                <Icon name="plus" size={14} />
                Plan the next step
              </button>
            </div>
          ) : (
            <div className="ui-bcard-next ui-warning-text">
              <Icon name="alert" size={14} />
              No next step
            </div>
          )}
          {rot !== "none" && <div className={`ui-bcard-rot ui-rot-text-${rot}`}>{rotLabel(card, stage)}</div>}
          {(card.people?.length || card.owner) && (
            <div className="ui-bcard-people">
              {card.people?.length ? <AvatarStack names={card.people} size={22} /> : <span />}
              {card.owner && <Avatar name={userName(card.owner)} size={20} title={`Owner: ${userName(card.owner)}`} />}
            </div>
          )}
        </>
      )}
    </div>
  );
}

/** QuickAdd: the inline card editor (5.4). Enter creates and opens a fresh
 *  editor for the next deal; ⌘Enter creates and opens the deal. */
function QuickAdd({ stage, currency, onSubmit, onCancel }: { stage: Stage; currency: string; onSubmit: (input: QuickAddInput, open: boolean) => Promise<void>; onCancel: () => void }) {
  const [title, setTitle] = useState("");
  const [company, setCompany] = useState("");
  const [amount, setAmount] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const first = useRef<HTMLInputElement>(null);
  const submit = async (open: boolean) => {
    if (!title.trim()) {
      setError("A deal needs a title.");
      first.current?.focus();
      return;
    }
    const n = amount.trim() ? parseAmount(amount) : null;
    if (amount.trim() && n === null) {
      setError("Type the amount as a number, such as 24000 or 24k.");
      return;
    }
    setBusy(true);
    try {
      await onSubmit({ title: title.trim(), company: company.trim(), amount: n }, open);
      setTitle("");
      setCompany("");
      setAmount("");
      setError(null);
      first.current?.focus();
    } catch (err) {
      setError(`The deal was not created: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setBusy(false);
    }
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void submit(e.metaKey || e.ctrlKey);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    }
  };
  return (
    <div className="ui-quickadd" role="group" aria-label={`New deal in ${stage.label}`}>
      <input ref={first} className="ui-input" autoFocus aria-label="Deal title" placeholder="Deal title" value={title} onChange={(e) => setTitle(e.target.value)} onKeyDown={onKey} aria-invalid={!!error && !title.trim()} />
      <input className="ui-input" aria-label="Company" placeholder="Company" value={company} onChange={(e) => setCompany(e.target.value)} onKeyDown={onKey} />
      <span className="ui-quickadd-row">
        <input className="ui-input ui-tnum" aria-label={`Amount in ${currency}`} placeholder={`Amount, ${currency}`} inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} onKeyDown={onKey} />
      </span>
      {error && (
        <span className="ui-field-error" role="alert">
          {error}
        </span>
      )}
      <span className="ui-quickadd-actions">
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={busy} onClick={() => void submit(false)}>
          Add
        </button>
      </span>
    </div>
  );
}
