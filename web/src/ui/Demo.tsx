// The /ui review page: every shared component of the CRM UI kit with fixture
// data, in the app's shell, so the look and the interactions can be checked
// in light and dark before the CRM screens use them. Admin only.

import { useMemo, useRef, useState, type ReactNode } from "react";

import { Board, type QuickAddInput } from "./Board";
import type { BoardCard } from "./board";
import { useCommands } from "./CommandPalette";
import { DataTable } from "./DataTable";
import { DatePicker } from "./DatePicker";
import { COLUMNS, DEAL_DEFS, DEAL_LAYOUT, DEAL_VALUES, DEMO_TODAY, demoCards, demoRows, ENV, KEY_FACTS, RECORDS, STAGES, TIMELINE, VIEWS } from "./demoData";
import { FieldView } from "./FieldEditor";
import { Icon, ICON_NAMES } from "./icons";
import { MoneyInput } from "./MoneyInput";
import { IconButton, Kbd, MenuButton, Modal, Popover, Tooltip } from "./Overlay";
import type { Command } from "./palette";
import { Avatar, AvatarStack, Badge, Chip, EmptyState, ErrorState, Skeleton, StatusDot, Tabs, tabPanelProps } from "./primitives";
import { RecordFields } from "./RecordFields";
import { MultiSelect, Select } from "./Select";
import { PeekPanel, peekNeighbours } from "./SidePanel";
import { Composer, Timeline } from "./Timeline";
import type { TimelineItem } from "./timeline";
import { useToast } from "./Toast";
import { HUES, type FieldDef, type FieldValue, type Layout, type Money } from "./types";
import type { Row, SavedView } from "./table";

const TOKENS = ["--bg", "--bg-subtle", "--bg-raised", "--bg-hover", "--bg-selected", "--fg", "--fg-muted", "--fg-faint", "--line", "--line-strong", "--accent", "--accent-fg", "--accent-soft", "--success", "--warning", "--danger", "--success-soft", "--warning-soft", "--danger-soft"];

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-h`}>
      <h2 id={`${id}-h`}>{title}</h2>
      {children}
    </section>
  );
}

export function UIKitDemo({ today = DEMO_TODAY }: { today?: string }) {
  const toastApi = useToast();
  const [rows, setRows] = useState<Row[]>(() => demoRows());
  const [views, setViews] = useState<SavedView[]>(VIEWS);
  const [view, setView] = useState(VIEWS[0].id);
  const [peek, setPeek] = useState<string | null>(null);
  const [cards, setCards] = useState<BoardCard[]>(() => demoCards(demoRows()));
  const [layout, setLayout] = useState<Layout>(DEAL_LAYOUT);
  const [defs, setDefs] = useState<FieldDef[]>(DEAL_DEFS);
  const [values, setValues] = useState<Record<string, FieldValue>>(DEAL_VALUES);
  const [timeline, setTimeline] = useState<TimelineItem[]>(TIMELINE);
  const [tab, setTab] = useState("activity");
  const [sel, setSel] = useState<string | null>("demo");
  const [multi, setMulti] = useState<string[]>(["gpu"]);
  const [date, setDate] = useState<string | null>("2027-01-15");
  const [money, setMoney] = useState<Money>({ amount: 24000, currency: "EUR" });
  const [modal, setModal] = useState(false);
  const [pop, setPop] = useState(false);
  const popRef = useRef<HTMLButtonElement>(null);
  const env = { ...ENV, today };
  const stageOptions = STAGES.map((s, i) => ({ value: s.id, label: s.label, color: HUES[i + 1] }));
  const ids = useMemo(() => rows.map((r) => r.id), [rows]);

  // demo commands: a nested "Move to stage…" and context actions for the peeked deal
  useCommands((): Command[] => {
    const peeked = rows.find((r) => r.id === peek);
    const list: Command[] = rows.slice(0, 60).map((r) => ({
      id: `deal:${r.id}`,
      kind: "deal",
      label: String(r.values.title),
      detail: `deal · ${STAGES.find((s) => s.id === r.values.stage)?.label}`,
      run: () => setPeek(r.id),
      actions: () => STAGES.map((s) => ({ id: `move:${r.id}:${s.id}`, label: `Move to ${s.label}`, run: () => setRows((rs) => rs.map((x) => (x.id === r.id ? { ...x, values: { ...x.values, stage: s.id } } : x))) })),
    }));
    list.push(...RECORDS.map((rec) => ({ id: `rec:${rec.id}`, kind: rec.kind, label: rec.name, detail: rec.kind })));
    list.push({ id: "demo:toast", label: "Show an undo toast", run: () => toastApi.change("3 deals moved to Demo", () => undefined) });
    if (peeked) {
      list.push({
        id: "ctx:move",
        context: true,
        label: `Move “${String(peeked.values.title)}” to stage…`,
        placeholder: "Choose a stage",
        steps: () => STAGES.map((s) => ({ id: `ctx:move:${s.id}`, label: s.label, run: () => setRows((rs) => rs.map((x) => (x.id === peeked.id ? { ...x, values: { ...x.values, stage: s.id } } : x))) })),
      });
    }
    return list;
  });

  const peekRow = rows.find((r) => r.id === peek);
  const nav = peek ? peekNeighbours(ids, peek) : null;

  return (
    <div className="ui-demo">
      <h1>CRM UI kit</h1>
      <p className="ui-demo-lead">
        Every shared component of the CRM with fixture data. Press <Kbd keys="?" /> for the shortcuts, <Kbd keys="mod+k" /> for the command palette, <Kbd keys="[" /> to slide the sidebar out.
      </p>

      <Section id="type" title="Type, colour and tokens">
        <div className="ui-demo-two">
          <div className="ui-demo-type">
            <div style={{ font: "var(--t-display)" }} className="ui-tnum">€84 000</div>
            <div style={{ font: "var(--t-h1)" }}>Acme — Cozystack PoC</div>
            <div style={{ font: "var(--t-h2)" }}>Section title</div>
            <div style={{ font: "var(--t-h3)" }}>Group header</div>
            <div style={{ font: "var(--t-body)" }}>Body text for notes and mail. Юлия Смирнова, Ærø, Łódź, Straße.</div>
            <div style={{ font: "var(--t-ui)" }}>Table, fields, buttons and menus</div>
            <div style={{ font: "var(--t-small)", color: "var(--fg-muted)" }}>Metadata and timestamps · 3 Dec 14:02</div>
            <div className="ui-micro">Column header</div>
            <div className="ui-tnum" style={{ font: "var(--t-ui)" }}>
              1 111 111.00
              <br />
              8 888 888.00
            </div>
          </div>
          <div>
            <div className="ui-demo-swatches">
              {TOKENS.map((t) => (
                <div key={t} className="ui-swatch">
                  <span style={{ background: `var(${t})` }} />
                  <code>{t}</code>
                </div>
              ))}
            </div>
            <div className="ui-demo-row">
              {HUES.map((h) => (
                <Chip key={h} hue={h}>
                  {h[0].toUpperCase() + h.slice(1)}
                </Chip>
              ))}
            </div>
            <p>
              <a href="#type">A link uses the link token.</a>
            </p>
          </div>
        </div>
      </Section>

      <Section id="icons" title={`Icons (${ICON_NAMES.length})`}>
        <div className="ui-demo-icons">
          {ICON_NAMES.map((n) => (
            <div key={n}>
              <Icon name={n} size={20} />
              {n}
            </div>
          ))}
        </div>
      </Section>

      <Section id="controls" title="Buttons, chips, badges, avatars">
        <div className="ui-demo-row">
          <button type="button" className="ui-btn ui-btn-primary">
            <Icon name="plus" size={14} />
            New deal
          </button>
          <button type="button" className="ui-btn">
            Import
          </button>
          <button type="button" className="ui-btn ui-btn-ghost">
            Cancel
          </button>
          <button type="button" className="ui-btn" disabled title="Only editors can import.">
            Disabled
          </button>
          <IconButton icon="filter" label="Add filter" shortcut="f" />
          <IconButton icon="star" label="Add to favourites" pressed />
          <Tooltip label="Open the full page" shortcut="mod+enter">
            <button type="button" className="ui-btn ui-btn-small">
              Hover me
            </button>
          </Tooltip>
        </div>
        <div className="ui-demo-row">
          <Badge>12</Badge>
          <Badge tone="accent">3 new</Badge>
          <Badge tone="success">Won</Badge>
          <Badge tone="warning">Due today</Badge>
          <Badge tone="danger">Overdue</Badge>
          <Chip icon="company">Acme GmbH</Chip>
          <Chip hue="blue" onRemove={() => undefined}>
            Removable
          </Chip>
          <Chip dashed>new@unknown.example</Chip>
          <StatusDot status="ok" label="Verified" />
          <StatusDot status="pending" label="Pending" />
          <StatusDot status="failed" label="Failed" />
        </div>
        <div className="ui-demo-row">
          <Avatar name="Anna Schmidt" size={32} />
          <Avatar name="Юлия Смирнова" size={32} />
          <Avatar name="Timur Tukaev" size={24} />
          <AvatarStack names={["Anna Schmidt", "Max Bauer", "Lee Chen", "Olga Petrova", "Jonas Weber"]} />
        </div>
      </Section>

      <Section id="inputs" title="Select, multi-select, date, money, menu, popover, modal, tabs">
        <div className="ui-demo-grid">
          <div className="ui-demo-card">
            <div className="ui-micro">Select with search</div>
            <div className="ui-demo-row">
              <Select label="Stage" options={stageOptions} value={sel} onChange={setSel} clearable onCreate={(l) => toastApi.toast({ text: `Option “${l}” would be created.` })} />
            </div>
            <div className="ui-micro">Multi-select</div>
            <div className="ui-demo-row">
              <MultiSelect label="Labels" options={DEAL_DEFS.find((d) => d.key === "labels")!.options!} value={multi} onChange={setMulti} />
            </div>
          </div>
          <div className="ui-demo-card">
            <div className="ui-micro">Date picker (try “next fri”, “+2w”, “15.01”)</div>
            <div className="ui-demo-row">
              <DatePicker label="Expected close" value={date} onChange={setDate} today={today} />
              <DatePicker label="Overdue" value="2026-12-02" onChange={() => undefined} today={today} danger />
            </div>
            <div className="ui-micro">Money (try “24k”, “1.5m”)</div>
            <div className="ui-demo-row">
              <MoneyInput label="Amount" value={money} onChange={setMoney} />
            </div>
          </div>
          <div className="ui-demo-card">
            <div className="ui-micro">Menu, popover, modal</div>
            <div className="ui-demo-row">
              <MenuButton
                label="More actions"
                className="ui-btn"
                items={[
                  { id: "edit", label: "Edit", icon: "edit", shortcut: "e" },
                  { id: "dup", label: "Duplicate", icon: "copy" },
                  { id: "move", label: "Move to stage", icon: "arrow-right", items: STAGES.map((s) => ({ id: s.id, label: s.label })) },
                  { id: "sep", label: "", divider: true },
                  { id: "arch", label: "Archive", icon: "archive", danger: true, shortcut: "mod+backspace" },
                  { id: "no", label: "Merge", icon: "split", disabled: true, hint: "Select two companies to merge." },
                ]}
              >
                Actions <Icon name="chevron-down" size={14} />
              </MenuButton>
              <button ref={popRef} type="button" className="ui-btn" aria-expanded={pop} onClick={() => setPop(true)}>
                Popover
              </button>
              <Popover open={pop} onClose={() => setPop(false)} anchor={popRef} label="Lost reason" width={280}>
                <div className="ui-addfield">
                  <h3 className="ui-h3">Why was it lost?</h3>
                  <Select label="Reason" options={[{ value: "price", label: "Price", color: "red" }, { value: "timing", label: "Timing", color: "yellow" }]} value={null} onChange={() => setPop(false)} />
                </div>
              </Popover>
              <button type="button" className="ui-btn" onClick={() => setModal(true)}>
                Modal
              </button>
              <Modal
                open={modal}
                onClose={() => setModal(false)}
                title="New deal"
                footer={
                  <>
                    <button type="button" className="ui-btn ui-btn-ghost" onClick={() => setModal(false)}>
                      Cancel
                    </button>
                    <button type="button" className="ui-btn ui-btn-primary" onClick={() => setModal(false)}>
                      Create
                    </button>
                  </>
                }
              >
                <label className="ui-form-row">
                  <span>Title</span>
                  <input className="ui-input" data-autofocus placeholder="Acme — Cozystack PoC" />
                </label>
              </Modal>
            </div>
            <div className="ui-micro">Tabs</div>
            <Tabs
              label="Record"
              idBase="demo-tabs"
              value={tab}
              onChange={setTab}
              items={[
                { id: "activity", label: "Activity" },
                { id: "mail", label: "Mail", count: 3 },
                { id: "tasks", label: "Tasks", count: 2 },
                { id: "notes", label: "Notes", count: 5 },
              ]}
            />
            <div {...tabPanelProps("demo-tabs", tab)} className="ui-faint" style={{ padding: "8px 0" }}>
              The {tab} tab.
            </div>
          </div>
          <div className="ui-demo-card">
            <div className="ui-micro">Toasts and undo</div>
            <div className="ui-demo-row">
              <button type="button" className="ui-btn" onClick={() => toastApi.change("3 deals moved to Demo", () => undefined)}>
                Undo toast
              </button>
              <button type="button" className="ui-btn" onClick={() => toastApi.toast({ text: "The deal was not moved: the stage Proposal requires an amount.", tone: "error", actions: [{ label: "Retry", run: () => undefined }] })}>
                Error toast
              </button>
              <button type="button" className="ui-btn" onClick={() => toastApi.toast({ text: "Call Anna Schmidt · Acme — PoC", tone: "reminder", ms: 0, actions: [{ label: "Done", run: () => undefined }, { label: "Snooze", run: () => undefined }] })}>
                Reminder
              </button>
            </div>
          </div>
        </div>
      </Section>

      <Section id="table" title="Record table">
        <DataTable
          noun={["deal", "deals"]}
          icon="deal"
          columns={COLUMNS}
          rows={rows}
          env={env}
          views={views}
          activeView={view}
          onActiveViewChange={setView}
          onViewsChange={setViews}
          pinned="title"
          openRow={peek ?? undefined}
          onOpen={(id, { full }) => (full ? toastApi.toast({ text: "The full deal page opens here." }) : setPeek(id))}
          onCellChange={(id, key, value) => {
            if (key === "amount" && value && (value as Money).amount !== null && ((value as Money).amount as number) < 0) {
              return Promise.reject(new Error("an amount cannot be negative"));
            }
            setRows((rs) => rs.map((r) => (r.id === id ? { ...r, values: { ...r.values, [key]: value } } : r)));
          }}
          onCreateOption={(_key, label) => ({ value: label.toLowerCase(), label, color: "gray" })}
          onNew={() => setModal(true)}
          bulkActions={[
            { id: "stage", label: "Move stage", icon: "arrow-right", run: (sel) => toastApi.change(`${sel.length} deals moved to Demo`, () => undefined) },
            { id: "owner", label: "Owner", icon: "person", run: () => undefined },
            { id: "seq", label: "Add to sequence", icon: "sequence", run: () => undefined },
            { id: "task", label: "Task", icon: "task", run: () => undefined },
            { id: "csv", label: "Export CSV", icon: "file", run: () => undefined },
            { id: "archive", label: "Archive", icon: "archive", danger: true, run: (sel) => toastApi.change(`${sel.length} deals archived`, () => undefined) },
          ]}
          height={440}
        />
        {peekRow && nav && (
          <PeekPanel
            label={String(peekRow.values.title)}
            title={String(peekRow.values.title)}
            subtitle={
              <>
                <FieldView def={COLUMNS[2]} value={peekRow.values.stage} env={env} />
                <FieldView def={COLUMNS[3]} value={peekRow.values.amount} env={env} />
              </>
            }
            position={nav.position}
            onClose={() => setPeek(null)}
            onPrev={nav.prev ? () => setPeek(nav.prev!) : undefined}
            onNext={nav.next ? () => setPeek(nav.next!) : undefined}
            onExpand={() => toastApi.toast({ text: "The full deal page opens here." })}
          >
            <RecordFields
              entity="deal"
              layout={layout}
              defs={defs}
              values={{ ...values, amount: peekRow.values.amount, expected_close: peekRow.values.close }}
              env={env}
              canEdit
              canEditLayout
              keyFacts={KEY_FACTS}
              onChange={(k, v) => setValues((x) => ({ ...x, [k]: v }))}
              onLayoutChange={setLayout}
              onAddField={(d, l) => {
                setDefs((x) => [...x, d]);
                setLayout(l);
              }}
            />
          </PeekPanel>
        )}
      </Section>

      <Section id="board" title="Pipeline board">
        <Board
          stages={STAGES}
          cards={cards}
          currency="EUR"
          today={today}
          rate={(c) => (c === "USD" ? 0.92 : 1)}
          onMove={(id, stage, index) => {
            if (stage === "negotiation" && !cards.find((c) => c.id === id)?.amount?.amount) {
              return Promise.reject(new Error("the stage Negotiation requires an amount"));
            }
            setCards((cs) => {
              const card = cs.find((c) => c.id === id)!;
              const rest = cs.filter((c) => c.id !== id);
              const inStage = rest.filter((c) => c.stage === stage);
              const at = index < inStage.length ? rest.indexOf(inStage[index]) : rest.length;
              rest.splice(at, 0, { ...card, stage, daysInStage: card.stage === stage ? card.daysInStage : 0 });
              return rest;
            });
          }}
          onWon={(id) => {
            const c = cards.find((x) => x.id === id);
            setCards((cs) => cs.filter((x) => x.id !== id));
            toastApi.change(`${c?.title} won`, () => setCards((cs) => [...cs, c!]));
          }}
          onLost={(id) => {
            const c = cards.find((x) => x.id === id);
            setCards((cs) => cs.filter((x) => x.id !== id));
            toastApi.change(`${c?.title} lost`, () => setCards((cs) => [...cs, c!]));
          }}
          onOpen={(id) => setPeek(id)}
          openCard={peek ?? undefined}
          onQuickAdd={(stage, input: QuickAddInput) => {
            const id = `n${Date.now()}`;
            setCards((cs) => [...cs, { id, stage, title: input.title, company: input.company || undefined, amount: input.amount === null ? undefined : { amount: input.amount, currency: "EUR" }, daysInStage: 0 }]);
            return id;
          }}
        />
      </Section>

      <Section id="record" title="Record fields, timeline and composer">
        <div className="ui-demo-two">
          <RecordFields
            entity="deal"
            layout={layout}
            defs={defs}
            values={values}
            env={env}
            canEdit
            canEditLayout
            keyFacts={KEY_FACTS}
            onChange={(k, v) => {
              if (k === "billing_email" && typeof v === "string" && v.endsWith("@example.org")) {
                return Promise.reject(new Error("the server rejected this address"));
              }
              setValues((x) => ({ ...x, [k]: v }));
            }}
            onLayoutChange={setLayout}
            onAddField={(d, l) => {
              setDefs((x) => [...x, d]);
              setLayout(l);
            }}
            onCreateOption={(_k, label) => ({ value: label.toLowerCase(), label, color: "gray" })}
          />
          <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
            <Composer
              recordKey="demo-deal"
              today={today}
              mailboxes={["timur@aenix.io"]}
              defaultTo="anna@acme.example"
              startOpen
              onSubmit={(s) => {
                setTimeline((t) => [{ id: `x${Date.now()}`, kind: s.kind === "mail" ? "mail" : s.kind === "task" ? "task" : s.kind === "call" ? "call" : s.kind === "meeting" ? "meeting" : "note", at: `${s.due ?? today}T${s.time ?? "12:00"}:00Z`, title: s.subject ?? s.text.split("\n")[0], body: s.kind === "task" ? undefined : s.text, by: "TT" }, ...t]);
                toastApi.toast({ text: s.kind === "mail" ? "Message sent." : "Saved.", tone: "success" });
              }}
            />
            <Timeline
              items={timeline}
              today={today}
              onPin={(id, pinned) => setTimeline((t) => t.map((i) => (i.id === id ? { ...i, pinned } : i)))}
              onDelete={(id) => {
                const before = timeline;
                setTimeline((t) => t.filter((i) => i.id !== id));
                toastApi.change("Item deleted", () => setTimeline(before));
              }}
              onCopyLink={() => toastApi.toast({ text: "Link copied.", ms: 2000 })}
              onToggleTask={(id, done) => setTimeline((t) => t.map((i) => (i.id === id ? { ...i, done } : i)))}
            />
          </div>
        </div>
      </Section>

      <Section id="states" title="Empty, loading and error states">
        <div className="ui-demo-grid">
          <div className="ui-demo-card">
            <EmptyState icon="deal" text="No deals yet. Import them from Pipedrive or create the first one." primary={{ label: "New deal", run: () => undefined }} secondary={{ label: "Import", run: () => undefined }} />
          </div>
          <div className="ui-demo-card">
            <ErrorState text="The deals could not be loaded: the server did not answer in 15 seconds." code="GET /api/crm/deals · 504" onRetry={() => undefined} />
          </div>
          <div className="ui-demo-card">
            <Skeleton shape="text" count={4} delay={0} />
          </div>
          <div className="ui-demo-card">
            <Skeleton shape="card" count={2} delay={0} />
          </div>
          <div className="ui-demo-card">
            <Skeleton shape="chart" delay={0} />
          </div>
          <div className="ui-demo-card">
            <Skeleton shape="row" count={4} columns={3} delay={0} />
          </div>
        </div>
      </Section>
    </div>
  );
}
