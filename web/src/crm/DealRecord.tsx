// A deal's record (crm-ux.md 6, 7): the header with the account, amount and
// owner, Won, Lost, Reopen or Convert, and Write; the stage path with the
// days in the stage and the next step; the fields column (the stage's key
// facts, the card's sections edited in place, reordered by dragging, a new
// field by typing its name); the money, the people with their roles and
// the next step; the timeline with the composer (note, task, call, mail),
// the mail threads, the tasks, the notes and the files. The full page and
// the side panel share it; the panel puts the sections into a Fields tab.

import { restoreDeleted } from "./opsApi";
import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";

import { useSales } from "../context";
import { crmHref } from "../routes";
import { DatePicker } from "../ui/DatePicker";
import { formatDate, formatLong, relativeDate } from "../ui/dates";
import { Icon } from "../ui/icons";
import { CURRENCIES, formatMoney, formatNumber } from "../ui/money";
import { MoneyInput } from "../ui/MoneyInput";
import { Menu, Popover, Tooltip, type MenuItem } from "../ui/Overlay";
import { Avatar, Chip, EmptyState, ErrorState, Skeleton, SkipLink, Tabs, tabPanelProps } from "../ui/primitives";
import { usePageTitle } from "../ui/AppShell";
import { RecordFields } from "../ui/RecordFields";
import { useScreenPrefs } from "../ui/assistant/context";
import { orderFields } from "../ui/assistant/logic";
import { MultiSelect, Select } from "../ui/Select";
import { useShortcut } from "../ui/Shortcuts";
import { useCommands, usePalette } from "../ui/CommandPalette";
import type { Command } from "../ui/palette";
import { Composer, Timeline, type ComposerKind, type ComposerSubmit } from "../ui/Timeline";
import { useToast } from "../ui/Toast";
import type { FieldDef, FieldValue, Layout } from "../ui/types";
import { Cancelled, useDealActions } from "./actions";
import { useRecordDo } from "./hooks";
import { useDealSave, useDealVersion } from "./conflict";
import { crmApi, type Activity, type CrmMailbox, type DealView, type LineItem, type MailThread, type TimelineEntry } from "./dealsApi";
import { NextStepForm } from "./NextStep";
import { filled, unfilled, useTemplates, varsFor } from "./templates";
import {
  BILLING_LABEL,
  cellChange,
  DEAL_ROLES,
  dealValues,
  FORECAST_LABEL,
  itemsTotal,
  itemTotal,
  keyFactsOf,
  peekFactsOf,
  READONLY_HINT,
  recurringPreview,
  ROLE_LABEL,
  rotState,
  stageOf,
  stagePath,
  STATUS_LABEL,
  type PathStep,
} from "./deals";
import { fxText } from "./dashboard";
import { useDialogs, type Dialogs } from "./dialogs";
import { formatSize, refOf, tabCounts, timelineItems } from "./timeline";
import { itemName } from "../ui/timeline";
import { privateThreadTitle } from "./records";
import { useCrm } from "./store";
import { count, dayOf, formatConverted, formatDateTime, withZone } from "../ui/format";

import { userName } from "../users";

/** The fields the card shows but changes elsewhere. */
const RECORD_READONLY: Record<string, string> = Object.fromEntries(
  ["pipeline_id", "status", "person_ids", "primary_person_id", "items", "utm", "won_at", "lost_at", "lost_reason", "lost_note", "created_at", "currency"].map((k) => [k, READONLY_HINT[k]]),
);

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

/** useTimeline reads a deal's timeline; reload after a change. */
function useTimeline(dealId: string) {
  const [entries, setEntries] = useState<TimelineEntry[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const seq = useRef(0);
  const reload = useCallback(async () => {
    const mine = ++seq.current;
    try {
      const t = await crmApi.timeline({ deal_id: dealId });
      if (mine === seq.current) {
        setEntries(t);
        setError(null);
      }
    } catch (e) {
      if (mine === seq.current) {
        setError(errText(e));
      }
    }
  }, [dealId]);
  useEffect(() => {
    setEntries(null);
    void reload();
  }, [reload]);
  return { entries, error, reload, setEntries };
}

/** useMailboxes: the user's mailboxes that can send now, and the one that
 *  needs a new consent first. */
function useMailboxes() {
  const crm = useCrm();
  const [boxes, setBoxes] = useState<CrmMailbox[] | null>(null);
  useEffect(() => {
    let live = true;
    crm
      .mailboxes()
      .then((b) => live && setBoxes(b))
      .catch(() => live && setBoxes([]));
    return () => {
      live = false;
    };
  }, []);
  const mine = (boxes ?? []).filter((b) => b.mine);
  return {
    loaded: boxes !== null,
    send: mine.filter((b) => b.can_send && !b.needs_reconsent),
    reconsent: mine.find((b) => b.needs_reconsent),
  };
}

// ---------------------------------------------------------------- page

export function DealPage({ id }: { id: string }) {
  const crm = useCrm();
  const dialogs = useDialogs();
  const { navigate, setQuery } = useSales();
  const deal = crm.data.deals.find((d) => d.id === id);
  usePageTitle(deal?.title);
  useDealVersion(id);
  if (crm.loading) {
    return (
      <div className="sales-page dl-record" aria-busy="true">
        <Skeleton shape="text" count={3} />
        <div className="dl-record-cols">
          <Skeleton shape="row" count={8} columns={2} />
          <Skeleton shape="card" count={3} />
        </div>
      </div>
    );
  }
  if (!deal) {
    return (
      <div className="sales-page">
        <EmptyState
          icon="deal"
          text="This deal was not found. It may have been deleted, or the address is wrong."
          primary={{
            label: "Back to deals",
            run: () => navigate(crmHref("deals")),
          }}
        />
      </div>
    );
  }
  return (
    <div className="sales-page dl-record" data-fb="crm.deal">
      {crm.canWrite && <SkipLink target="record-composer">Skip to the composer</SkipLink>}
      <a
        href="#record-files"
        className="ui-skip-inline"
        onClick={(e) => {
          e.preventDefault();
          setQuery({ do: "file" });
        }}
      >
        Skip to the files
      </a>
      <DealHeader deal={deal} dialogs={dialogs} full />
      <div className="dl-record-cols">
        <aside className="dl-record-left" aria-label="Fields">
          <DealFields deal={deal} withSections withKeyFacts />
          <CompanyBlock deal={deal} />
        </aside>
        <div className="dl-record-main">
          <div className="dl-blocks">
            <MoneyBlock deal={deal} />
            <PeopleBlock deal={deal} />
            <NextStepBlock deal={deal} />
          </div>
          <ActivityArea deal={deal} />
        </div>
      </div>
      {dialogs.node}
    </div>
  );
}

// ---------------------------------------------------------------- peek

export function DealPeek({ id, dialogs }: { id: string; dialogs: Dialogs }) {
  const crm = useCrm();
  const deal = crm.data.deals.find((d) => d.id === id);
  useDealVersion(id);
  if (!deal) {
    return <EmptyState icon="deal" text="This deal was not found. It may have been deleted." />;
  }
  return (
    <div className="dl-peek">
      <DealHeader deal={deal} dialogs={dialogs} />
      <DealFields deal={deal} withKeyFacts />
      <ActivityArea
        key={deal.id}
        deal={deal}
        compact
        lead={<NextStepBlock deal={deal} />}
        extra={[
          { id: "money", label: "Money", node: <MoneyBlock deal={deal} /> },
          {
            id: "people",
            label: "People",
            count: deal.person_ids?.length ?? 0,
            node: <PeopleBlock deal={deal} />,
          },
          {
            id: "fields",
            label: "Fields",
            node: <DealFields deal={deal} withSections />,
          },
        ]}
      />
    </div>
  );
}

// ---------------------------------------------------------------- header

function DealHeader({ deal, dialogs, full }: { deal: DealView; dialogs: Dialogs; full?: boolean }) {
  const crm = useCrm();
  const saver = useDealSave();
  const act = useDealActions(dialogs);
  const toast = useToast();
  const { navigate, route, openPanel } = useSales();
  const [editing, setEditing] = useState(false);
  const [title, setTitle] = useState(deal.title);
  const moreRef = useRef<HTMLButtonElement>(null);
  const [more, setMore] = useState(false);
  useShortcut(".", () => setMore(true), { label: "More actions on the deal", group: "Record" });
  const pipeline = crm.data.config.pipelines.find((p) => p.id === deal.pipeline_id);
  const stage = stageOf(crm.data.config.pipelines, deal.stage_id)?.stage;
  const company = deal.company_id ? crm.names.company(deal.company_id) : undefined;
  const rot = rotState(deal, stage);
  const next = crm.tasks.get(deal.id);
  useEffect(() => setTitle(deal.title), [deal.title]);

  const guard = (p: Promise<unknown>) =>
    void p.catch((e) => {
      if (!(e instanceof Cancelled)) {
        toast.toast({ text: errText(e), tone: "error" });
      }
    });
  const open = deal.status === "open";
  const closed = deal.status === "won" || deal.status === "lost";
  useShortcut("w", () => open && guard(act.win(deal.id)), {
    label: "Mark the deal won",
    group: "Record",
    enabled: crm.canWrite && open,
  });
  useShortcut("l", () => (open || deal.status === "lead") && guard(act.lose(deal.id)), {
    label: "Mark the deal lost, with a reason",
    group: "Record",
    enabled: crm.canWrite && (open || deal.status === "lead"),
  });
  useCommands((): Command[] =>
    crm.canWrite
      ? [
          ...(deal.status === "open" ? [{ id: `deal:${deal.id}:won`, label: "Mark won", icon: "trophy" as const, kind: "command" as const, context: true, shortcut: "w", run: () => guard(act.win(deal.id)) }] : []),
          ...(deal.status === "open" || deal.status === "lead" ? [{ id: `deal:${deal.id}:lost`, label: "Mark lost", icon: "x" as const, kind: "command" as const, context: true, shortcut: "l", run: () => guard(act.lose(deal.id)) }] : []),
          ...(closed ? [{ id: `deal:${deal.id}:reopen`, label: "Reopen the deal", icon: "arrow-left" as const, kind: "command" as const, context: true, run: () => guard(act.reopen(deal.id)) }] : []),
          // the palette's Delete is the menu's, with the same Undo toast
          { id: `deal:${deal.id}:delete`, label: "Delete deal", icon: "trash" as const, kind: "command" as const, context: true, run: () => moreItems.find((x) => x.id === "delete")?.run?.() },
        ]
      : [],
  );

  const saveTitle = async () => {
    setEditing(false);
    const t = title.trim();
    if (!t || t === deal.title) {
      setTitle(deal.title);
      return;
    }
    try {
      if (!(await saver.save(deal, { title: t }))) {
        return; // a conflict: the toast reloads or keeps the typed title
      }
      toast.change("Title changed", async () => crm.putDeal(await crmApi.updateDeal(deal.id, { title: deal.title })), { toast: false });
    } catch (e) {
      setTitle(deal.title);
      toast.toast({
        text: `The title was not saved: ${errText(e)}`,
        tone: "error",
      });
    }
  };

  const moreItems: MenuItem[] = [
    ...(full
      ? []
      : [
          {
            id: "page",
            label: "Open the full page",
            icon: "expand" as const,
            run: () => navigate(crmHref("deals", deal.id)),
          },
        ]),
    {
      id: "copy",
      label: "Copy link",
      icon: "link",
      run: () => void navigator.clipboard?.writeText(`${window.location.origin}${crmHref("deals", deal.id)}`),
    },
    ...(company && deal.company_id
      ? [
          {
            id: "company",
            label: "Open the company",
            icon: "company" as const,
            run: () => openPanel("company", deal.company_id!),
          },
        ]
      : []),
    { id: "sep", label: "", divider: true },
    {
      id: "delete",
      label: "Delete deal",
      icon: "trash",
      danger: true,
      disabled: !crm.canWrite,
      run: () =>
        toast.remove({
          name: deal.title,
          key: `deal:${deal.id}`,
          hide: () => {
            if (full) {
              navigate(crmHref("deals"));
            }
          },
          // The page shows the deal at once, then reads it back so it holds
          // the version the server has now (a revert from the Trash may
          // write a new one) and the next edit is not taken for a conflict.
          restore: () => {
            crm.putDeal(deal);
            void crmApi
              .deal(deal.id)
              .then((d) => crm.putDeal(d))
              .catch(() => undefined);
          },
          commit: () => crmApi.deleteDeal(deal.id).then(() => crm.dropDeal(deal.id)),
          serverUndo: () => restoreDeleted("deal", deal.id),
        }),
    },
  ];

  const back = route.query.from ? decodeURIComponent(route.query.from) : crmHref("deals");
  return (
    <header className={`dl-head${full ? " dl-head-full" : ""}`}>
      <div className="dl-head-row">
        {full && (
          <a
            href={back}
            className="dl-back"
            onClick={(e) => {
              e.preventDefault();
              navigate(back);
            }}
          >
            <Icon name="chevron-left" size={14} />
            Deals
          </a>
        )}
        {full &&
          (editing && crm.canWrite ? (
            <input
              className="ui-input dl-title-input"
              aria-label="Deal title"
              autoFocus
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              onBlur={() => void saveTitle()}
              onKeyDown={(e) => {
                if (e.key === "Enter") void saveTitle();
                if (e.key === "Escape") {
                  setTitle(deal.title);
                  setEditing(false);
                }
              }}
            />
          ) : (
            <h1 className="dl-title" onClick={() => crm.canWrite && setEditing(true)} title={crm.canWrite ? "Click to rename" : undefined}>
              {deal.title}
            </h1>
          ))}
        <span className="ui-toolbar-gap" />
        {!crm.canWrite && (
          <span className="dl-viewonly">
            <Icon name="lock" size={12} /> View only
          </span>
        )}
        {crm.canWrite && open && (
          <>
            <Tooltip label="Mark won" shortcut="w">
              <button type="button" className="ui-btn ui-btn-small dl-won-btn" onClick={() => guard(act.win(deal.id))}>
                <Icon name="trophy" size={14} />
                Won
              </button>
            </Tooltip>
            <Tooltip label="Mark lost with a reason" shortcut="l">
              <button type="button" className="ui-btn ui-btn-small dl-lost-btn" onClick={() => guard(act.lose(deal.id))}>
                <Icon name="x" size={14} />
                Lost
              </button>
            </Tooltip>
          </>
        )}
        {crm.canWrite && deal.status === "lead" && (
          <>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => void act.convert([deal.id])}>
              <Icon name="deal" size={14} />
              Convert to deal
            </button>
            <button type="button" className="ui-btn ui-btn-small dl-lost-btn" onClick={() => guard(act.lose(deal.id))}>
              Lost
            </button>
          </>
        )}
        {crm.canWrite && closed && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => guard(act.reopen(deal.id))}>
            <Icon name="undo" size={14} />
            Reopen
          </button>
        )}
        <button ref={moreRef} type="button" className="ui-icon-btn" aria-label="More actions" aria-haspopup="menu" aria-expanded={more} aria-keyshortcuts="." onClick={() => setMore(true)}>
          <Icon name="more" />
        </button>
        <Menu open={more} onClose={() => setMore(false)} anchor={moreRef} items={moreItems} label="Deal actions" align="end" />
      </div>
      <div className="dl-facts">
        {company && deal.company_id && (
          <Chip icon="company" onClick={() => openPanel("company", deal.company_id!)} title="Open the company in the side panel">
            {company.name}
          </Chip>
        )}
        <span
          className="ui-tnum"
          title={deal.fx_missing ? `No rate for ${deal.currency}: counted at par in ${deal.report_currency}` : [`${formatMoney(deal.amount_report, deal.report_currency)} in the report currency.`, fxText(deal.fx, deal.status)].filter(Boolean).join(" ")}
        >
          {deal.amount ? formatMoney(deal.amount, deal.currency || deal.report_currency) : "No amount"}
          {deal.amount && deal.currency && deal.currency !== deal.report_currency && !deal.fx_missing ? (
            <span className="ui-faint"> ({formatConverted(deal.amount_report, deal.report_currency, deal.fx?.rate ?? (deal.amount_report && deal.amount ? deal.amount_report / deal.amount : undefined), deal.fx?.set_on, crm.today)})</span>
          ) : null}
        </span>
        {deal.owner && <span>Owner: {userName(deal.owner)}</span>}
        {deal.created_at && <span title={formatLong(dayOf(deal.created_at))}>Created {formatDate(dayOf(deal.created_at), crm.today)}</span>}
        <Chip hue={deal.status === "won" ? "green" : deal.status === "lost" ? "red" : deal.status === "lead" ? "purple" : "blue"}>{STATUS_LABEL[deal.status]}</Chip>
        {deal.status === "lost" && deal.lost_reason && <span className="ui-danger-text">Lost: {deal.lost_reason}</span>}
      </div>
      {pipeline && deal.status !== "lead" && <StagePath deal={deal} steps={stagePath(pipeline, deal)} dialogs={dialogs} compact={!full} pipelineName={pipeline.name} />}
      {deal.status === "open" && stage && (
        <p className="dl-stage-line">
          <span className={rot === "none" ? undefined : rot === "late" ? "ui-warning-text" : "ui-danger-text"}>
            {stage.name} for {count(deal.days_in_stage ?? 0, "day")}
            {rot !== "none" && ` (rotting: the stage allows ${count(stage.rotting_days ?? 0, "day")})`}
          </span>
          <span className="ui-faint"> · </span>
          {next && (
            <span>
              Next open task: {next.subject}
              {next.due && <span className={next.due < crm.today ? "ui-danger-text" : "ui-faint"}> {relativeDate(next.due, crm.today)}</span>}
            </span>
          )}
          {next && deal.next_step && <span className="ui-faint"> · </span>}
          {deal.next_step && (
            <span>
              Next step: {deal.next_step}
              {deal.next_step_at && <span className={deal.next_step_overdue ? "ui-danger-text" : "ui-faint"}> {relativeDate(deal.next_step_at, crm.today)}</span>}
            </span>
          )}
          {!next && !deal.next_step && <span className="ui-warning-text">No next step and no open task</span>}
        </p>
      )}
    </header>
  );
}

/** StagePath: Salesforce's Path. A click on a stage moves the deal; the
 *  won and lost ends close it. In the panel it folds into the current
 *  stage's chip with a menu. */
function lostStepOf(): PathStep {
  return { id: "__lost", name: "Lost", state: "todo", kind: "lost" };
}

function StagePath({ deal, steps, dialogs, compact, pipelineName }: { deal: DealView; steps: PathStep[]; dialogs: Dialogs; compact?: boolean; pipelineName: string }) {
  const crm = useCrm();
  const act = useDealActions(dialogs);
  const toast = useToast();
  const ref = useRef<HTMLButtonElement>(null);
  const [menu, setMenu] = useState(false);
  const go = (s: PathStep) => {
    if (!crm.canWrite || s.state === "current") {
      return;
    }
    let p: Promise<unknown>;
    if (s.id === "__won") {
      p = act.win(deal.id);
    } else if (s.id === "__lost") {
      p = act.lose(deal.id);
    } else if (deal.status !== "open" && s.kind === "open") {
      p = act.reopen(deal.id).then(() => act.move(deal.id, s.id));
    } else {
      p = act.move(deal.id, s.id);
    }
    void p.catch((e) => !(e instanceof Cancelled) && toast.toast({ text: errText(e), tone: "error" }));
  };
  // "Move to stage…": a context command of the palette, and what S opens
  const palette = usePalette();
  const stageCmd = (): Command => ({
    id: `deal:${deal.id}:stage`,
    label: "Move to stage…",
    icon: "pipeline",
    kind: "command",
    context: true,
    shortcut: "s",
    placeholder: "Stage",
    steps: () =>
      [...steps, ...(deal.status === "open" && !steps.some((x) => x.kind === "lost") ? [lostStepOf()] : [])]
        .filter((x) => x.state !== "current")
        .map((x) => ({ id: `deal:${deal.id}:stage:${x.id}`, label: x.name, kind: "command" as const, icon: x.kind === "won" ? ("trophy" as const) : x.kind === "lost" ? ("x" as const) : ("arrow-right" as const), run: () => go(x) })),
  });
  useCommands(() => (crm.canWrite && deal.status !== "lead" ? [stageCmd()] : []));
  useRecordDo({ stage: () => palette?.open(stageCmd()) }, crm.canWrite && deal.status !== "lead" && !compact);
  useShortcut("s", () => palette?.open(stageCmd()), {
    label: "Change the stage",
    group: "Record",
    enabled: crm.canWrite,
  });
  const lostStep: PathStep = lostStepOf();
  if (compact) {
    const cur = steps.find((s) => s.state === "current");
    const items: MenuItem[] = [...steps, ...(deal.status === "open" && !steps.some((s) => s.kind === "lost") ? [lostStep] : [])].map((s) => ({
      id: s.id,
      label: s.name,
      checked: s.state === "current",
      danger: s.kind === "lost",
      disabled: !crm.canWrite,
      run: () => go(s),
    }));
    return (
      <div className="dl-path-compact">
        <span className="ui-faint">{pipelineName}</span>
        <button ref={ref} type="button" className="dl-stage-chip" aria-haspopup="menu" onClick={() => setMenu(true)}>
          <Chip hue={cur?.kind === "won" ? "green" : cur?.kind === "lost" ? "red" : "blue"}>{cur?.name ?? "No stage"}</Chip>
          <Icon name="chevron-down" size={12} />
        </button>
        <Menu open={menu} onClose={() => setMenu(false)} anchor={ref} items={items} label="Move to stage" />
      </div>
    );
  }
  return (
    <nav className="dl-path" aria-label={`${pipelineName}: stages`}>
      <ol>
        {steps.map((s) => (
          <li key={s.id} className={`dl-step dl-step-${s.state} dl-step-${s.kind}`}>
            <button
              type="button"
              aria-current={s.state === "current" ? "step" : undefined}
              disabled={!crm.canWrite}
              onClick={() => go(s)}
              title={s.state === "current" ? `The deal is in ${s.name}` : `Move to ${s.name}`}
            >
              {s.state === "done" && <Icon name="check" size={12} />}
              <span className="ui-ellipsis">{s.name}</span>
            </button>
          </li>
        ))}
        {deal.status === "open" && !steps.some((s) => s.kind === "lost") && (
          <li className="dl-step dl-step-todo dl-step-lost">
            <button type="button" disabled={!crm.canWrite} onClick={() => go(lostStep)} title="Mark lost with a reason">
              <span>Lost</span>
            </button>
          </li>
        )}
      </ol>
    </nav>
  );
}

// ---------------------------------------------------------------- fields

function DealFields({ deal, withSections, withKeyFacts }: { deal: DealView; withSections?: boolean; withKeyFacts?: boolean }) {
  const crm = useCrm();
  const saver = useDealSave();
  const toast = useToast();
  const dialogs = useDialogs();
  const act = useDealActions(dialogs);
  const layout: Layout = crm.data.layouts.deal ?? {
    entity: "deal",
    sections: [{ title: "Details", fields: crm.defs.map((d) => d.key) }],
  };
  const known = useMemo(() => new Set(crm.defs.map((d) => d.key)), [crm.defs]);
  const customDefs = useMemo(() => crm.data.config.fields.filter((f) => f.entity === "deal"), [crm.data.config.fields]);
  const customKeys = useMemo(() => new Set(customDefs.map((f) => f.key)), [customDefs]);
  const values = useMemo(() => dealValues(deal, crm.names, crm.tasks.get(deal.id), customDefs), [deal, crm.names, crm.tasks, customDefs]);
  const keyFacts = withKeyFacts ? keyFactsOf(crm.data.config.pipelines, deal, known) : [];
  // the chooser edits the stage's own key fields; the side panel adds the source to what it shows
  const shownFacts = withKeyFacts && !withSections ? peekFactsOf(keyFacts, known) : keyFacts;
  const [localLayout, setLocalLayout] = useState<Layout | null>(null);
  // O, A and E open the owner, the amount or the first empty key fact
  const [edit, setEdit] = useState<{ key: string; n: number } | null>(null);
  const editField = (key: string | undefined) => key && setEdit((e) => ({ key, n: (e?.n ?? 0) + 1 }));
  const firstEmpty = () => [...shownFacts, ...layout.sections.flatMap((s) => s.fields)].find((k) => known.has(k) && !RECORD_READONLY[k] && (values[k] === null || values[k] === undefined || values[k] === "" || (Array.isArray(values[k]) && (values[k] as unknown[]).length === 0)));
  useShortcut("o", () => editField("owner"), { label: "Change the owner", group: "Record", enabled: crm.canWrite && !!withKeyFacts });
  useShortcut("a", () => editField("amount"), { label: "Change the amount", group: "Record", enabled: crm.canWrite && !!withKeyFacts });
  useShortcut("e", () => editField(firstEmpty()), { label: "Fill in the first empty key field", group: "Record", enabled: crm.canWrite && !!withKeyFacts });
  const fieldOrder = useScreenPrefs("deals").fieldOrder;
  const baseLayout = withSections ? (localLayout ?? layout) : { ...layout, sections: [] };
  const shownLayout = fieldOrder.length ? { ...baseLayout, sections: baseLayout.sections.map((sec) => ({ ...sec, fields: orderFields(sec.fields, (k) => k, fieldOrder) })) } : baseLayout;
  useEffect(() => setLocalLayout(null), [crm.data.layouts.deal]);

  const save = async (key: string, v: FieldValue) => {
    const ch = cellChange(key, v, crm.data.config.pipelines, customKeys);
    switch (ch.kind) {
      case "readonly":
        throw new Error(ch.hint);
      case "move":
        try {
          await act.move(deal.id, ch.stageId);
        } catch (e) {
          throw e instanceof Cancelled ? new Error("Moving was cancelled.") : e;
        }
        return;
      case "values":
        await saver.saveValues(deal, ch.fields);
        return;
      case "deal":
        await saver.save(deal, ch.body);
    }
  };

  const putLayout = async (l: Layout) => {
    setLocalLayout(l);
    try {
      await crmApi.putLayout("deal", l);
      await crm.reload();
    } catch (e) {
      setLocalLayout(null);
      toast.toast({
        text: `The layout was not saved: ${errText(e)}`,
        tone: "error",
      });
    }
  };

  const addField = async (def: FieldDef, l: Layout) => {
    const made = await crmApi.createField("deal", {
      label: def.label,
      type: def.type,
      options: def.options,
      required: def.required,
      help: def.help,
    });
    const swapped: Layout = {
      ...l,
      sections: l.sections.map((s) => ({
        ...s,
        fields: s.fields.map((k) => (k === def.key ? made.key : k)),
        hidden: s.hidden?.map((k) => (k === def.key ? made.key : k)),
      })),
    };
    setLocalLayout(swapped);
    await crmApi.putLayout("deal", swapped);
    await crm.reload();
  };

  const stage = stageOf(crm.data.config.pipelines, deal.stage_id);
  const keyFactsAction =
    withKeyFacts && crm.canAdmin && stage ? (
      <KeyFactsChooser
        stageName={stage.stage.name}
        defs={crm.defs}
        current={keyFacts}
        onSave={async (keys) => {
          try {
            await crmApi.updateStage(stage.pipeline.id, stage.stage.id, {
              key_fields: keys,
            });
            await crm.reload();
            toast.toast({
              text: `Key facts of ${stage.stage.name} saved for every deal in it.`,
              tone: "success",
            });
          } catch (e) {
            toast.toast({
              text: `The key facts were not saved: ${errText(e)}`,
              tone: "error",
            });
          }
        }}
      />
    ) : undefined;

  return (
    <>
      <RecordFields
        entity="deal"
        layout={shownLayout}
        defs={crm.defs}
        values={values}
        env={crm.env}
        canEdit={crm.canWrite}
        canEditLayout={crm.canWrite && !!withSections}
        onChange={save}
        onLayoutChange={(l) => void putLayout(l)}
        onAddField={addField}
        onCreateOption={(_k, label) => ({ value: label, label, color: "gray" })}
        keyFacts={shownFacts}
        keyFactsAction={keyFactsAction}
        readOnly={RECORD_READONLY}
        noSearch={!withSections}
        edit={edit}
      />
      {dialogs.node}
    </>
  );
}

function KeyFactsChooser({ stageName, defs, current, onSave }: { stageName: string; defs: FieldDef[]; current: string[]; onSave: (keys: string[]) => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [keys, setKeys] = useState(current);
  const [q, setQ] = useState("");
  useEffect(() => setKeys(current), [current.join(",")]);
  const list = defs.filter((d) => d.label.toLowerCase().includes(q.trim().toLowerCase()));
  return (
    <>
      <Tooltip label={`Choose the key facts of ${stageName}`}>
        <button ref={ref} type="button" className="ui-icon-btn" aria-label={`Choose the key facts of ${stageName}`} onClick={() => setOpen(true)}>
          <Icon name="settings" size={14} />
        </button>
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label={`Key facts of ${stageName}`} width={300} align="end">
        <div className="dl-keyfacts-pick">
          <p className="ui-faint">Up to five fields shown on top of every deal in {stageName}.</p>
          <input className="ui-input" placeholder="Search fields" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search fields" />
          <div className="dl-keyfacts-list">
            {list.map((d) => (
              <label key={d.key} className="dl-check">
                <input
                  type="checkbox"
                  checked={keys.includes(d.key)}
                  disabled={!keys.includes(d.key) && keys.length >= 5}
                  onChange={() => setKeys((k) => (k.includes(d.key) ? k.filter((x) => x !== d.key) : [...k, d.key]))}
                />
                {d.label}
              </label>
            ))}
          </div>
          <div className="dl-row-end">
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setOpen(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="ui-btn ui-btn-small ui-btn-primary"
              onClick={() => {
                setOpen(false);
                onSave(keys);
              }}
            >
              Save
            </button>
          </div>
        </div>
      </Popover>
    </>
  );
}

// ---------------------------------------------------------------- money

function Block({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <section className="dl-block" aria-label={title}>
      <header className="dl-block-head">
        <h3 className="ui-micro">{title}</h3>
        {action}
      </header>
      {children}
    </section>
  );
}

function MoneyBlock({ deal }: { deal: DealView }) {
  const crm = useCrm();
  const saver = useDealSave();
  const toast = useToast();
  const products = crm.data.config.lists.products ?? [];
  const [items, setItems] = useState<LineItem[]>(deal.items ?? []);
  useEffect(() => setItems(deal.items ?? []), [JSON.stringify(deal.items ?? [])]);
  const stage = stageOf(crm.data.config.pipelines, deal.stage_id)?.stage;
  const [prob, setProb] = useState(deal.probability === undefined ? "" : String(deal.probability));
  useEffect(() => setProb(deal.probability === undefined ? "" : String(deal.probability)), [deal.probability]);
  const cur = deal.currency || crm.data.report_currency;
  const rc = crm.data.report_currency;
  const ro = !crm.canWrite;

  const patch = async (body: Parameters<typeof crmApi.updateDeal>[1], what: string) => {
    try {
      if (!(await saver.save(deal, body))) {
        setItems(deal.items ?? []);
      }
    } catch (e) {
      toast.toast({
        text: `${what} was not saved: ${errText(e)}`,
        tone: "error",
        actions: [{ label: "Retry", run: () => void patch(body, what) }],
      });
      setItems(deal.items ?? []);
    }
  };
  const saveItems = (next: LineItem[]) => {
    setItems(next);
    const bad = next.find((li) => !li.product.trim() || !(li.quantity > 0));
    if (bad) {
      return;
    }
    void patch(
      {
        items: next,
        ...(next.length === 0 ? { amount: itemsTotal(items) } : {}),
      },
      "The line items",
    );
  };
  const setItem = (i: number, p: Partial<LineItem>) => saveItems(items.map((li, j) => (j === i ? { ...li, ...p } : li)));
  const preview = recurringPreview({ ...deal, items });
  const productOptions = products.map((p) => ({
    value: p.name,
    label: p.name,
    color: "teal",
  }));

  return (
    <Block title="Money">
      <div className="dl-money">
        <div className="dl-kv">
          <span>Amount</span>
          {items.length > 0 ? (
            <span className="ui-tnum" title="The total of the line items">
              {formatMoney(itemsTotal(items), cur)}{" "}
              <span className="ui-faint">
                from {items.length} line {items.length === 1 ? "item" : "items"}
              </span>
            </span>
          ) : (
            <MoneyInput
              label="Amount"
              disabled={ro}
              value={{ amount: deal.amount || null, currency: cur }}
              onChange={(m) => void patch({ amount: m.amount ?? 0, currency: m.currency }, "The amount")}
            />
          )}
        </div>
        <div className="dl-items-wrap">
          <table className="dl-items">
            <caption className="ui-visually-hidden">Line items</caption>
            {items.length > 0 && (
              <thead>
                <tr>
                  <th scope="col">Product</th>
                  <th scope="col" className="ui-tnum">
                    Qty
                  </th>
                  <th scope="col" className="ui-tnum">
                    Price
                  </th>
                  <th scope="col" className="ui-tnum">
                    Disc. %
                  </th>
                  <th scope="col">Billing</th>
                  <th scope="col" className="ui-tnum">
                    Total
                  </th>
                  <th scope="col">
                    <span className="ui-visually-hidden">Remove</span>
                  </th>
                </tr>
              </thead>
            )}
            <tbody>
              {items.map((li, i) => (
                <tr key={i}>
                  <td>
                    {products.length ? (
                      <Select
                        label="Product"
                        options={productOptions}
                        value={li.product || null}
                        disabled={ro}
                        onChange={(v) => {
                          const p = products.find((x) => x.name === v);
                          setItem(i, {
                            product: v ?? "",
                            ...(p?.price !== undefined && !li.unit_price ? { unit_price: p.price } : {}),
                            ...(p?.billing ? { billing: p.billing } : {}),
                          });
                        }}
                      />
                    ) : (
                      <ItemInput label="Product" value={li.product} disabled={ro} onCommit={(v) => setItem(i, { product: v })} />
                    )}
                  </td>
                  <td>
                    <ItemInput label="Quantity" num value={String(li.quantity)} disabled={ro} onCommit={(v) => setItem(i, { quantity: Number(v) || 0 })} />
                  </td>
                  <td>
                    <ItemInput label="Unit price" num value={String(li.unit_price)} disabled={ro} onCommit={(v) => setItem(i, { unit_price: Number(v) || 0 })} />
                  </td>
                  <td>
                    <ItemInput label="Discount, percent" num value={li.discount_pct ? String(li.discount_pct) : ""} disabled={ro} onCommit={(v) => setItem(i, { discount_pct: Number(v) || 0 })} />
                  </td>
                  <td>
                    <select
                      className="ui-input ui-input-small"
                      aria-label="Billing"
                      value={li.billing ?? ""}
                      disabled={ro}
                      onChange={(e) =>
                        setItem(i, {
                          billing: (e.target.value || undefined) as LineItem["billing"],
                        })
                      }
                    >
                      <option value="">As the deal</option>
                      {Object.entries(BILLING_LABEL).map(([v, l]) => (
                        <option key={v} value={v}>
                          {l}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="ui-tnum">{formatMoney(itemTotal(li), cur)}</td>
                  <td>
                    {!ro && (
                      <button type="button" className="ui-icon-btn" aria-label={`Remove ${li.product || "the line item"}`} onClick={() => saveItems(items.filter((_, j) => j !== i))}>
                        <Icon name="x" size={12} />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {!ro && (
          <button
            type="button"
            className="ui-btn ui-btn-small ui-btn-ghost"
            onClick={() => {
              const p = products[0];
              setItems([
                ...items,
                {
                  product: p?.name ?? "",
                  quantity: 1,
                  unit_price: p?.price ?? 0,
                  billing: p?.billing,
                },
              ]);
            }}
          >
            <Icon name="plus" size={14} />
            Add line item
          </button>
        )}
        {!ro && products.length === 0 && items.length > 0 && <p className="ui-faint dl-note">The products list is empty, so any product name is accepted. An admin fills the list in Settings.</p>}
        <div className="dl-kv-grid">
          <div className="dl-kv">
            <span>Billing</span>
            <Select
              label="Billing"
              clearable
              disabled={ro}
              options={Object.entries(BILLING_LABEL).map(([value, label]) => ({
                value,
                label,
                color: "teal",
              }))}
              value={deal.billing ?? null}
              onChange={(v) => void patch({ billing: v ?? "" } as never, "The billing")}
            />
          </div>
          <div className="dl-kv">
            <span>Contract</span>
            <span className="dl-inline">
              <ItemInput
                label="Contract length, months"
                num
                value={deal.contract_months ? String(deal.contract_months) : ""}
                disabled={ro}
                onCommit={(v) => void patch({ contract_months: Number(v) || 0 }, "The contract term")}
              />
              <span className="ui-faint">months</span>
            </span>
          </div>
          <div className="dl-kv">
            <span>Probability</span>
            <span className="dl-inline">
              <input
                className="ui-input ui-input-small ui-tnum dl-num"
                inputMode="numeric"
                aria-label="Probability, percent"
                placeholder={String(stage?.probability ?? "")}
                value={prob}
                disabled={ro}
                onChange={(e) => setProb(e.target.value.replace(/\D/g, "").slice(0, 3))}
                onBlur={() => {
                  const v = prob === "" ? -1 : Math.min(100, Number(prob));
                  if ((deal.probability ?? -1) !== v) {
                    void patch({ probability: v }, "The probability");
                  }
                }}
                onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
              />
              <span className="ui-faint">%</span>
              {deal.probability !== undefined ? (
                <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={ro} onClick={() => void patch({ probability: -1 }, "The probability")}>
                  Use the stage's {stage?.probability ?? 0}%
                </button>
              ) : (
                <span className="ui-faint">from the stage</span>
              )}
            </span>
          </div>
          <div className="dl-kv">
            <span>Forecast</span>
            <Select
              label="Forecast"
              clearable
              disabled={ro}
              placeholder={deal.effective_forecast ? `${FORECAST_LABEL[deal.effective_forecast]} (from the probability)` : "Choose…"}
              options={Object.entries(FORECAST_LABEL).map(([value, label]) => ({
                value,
                label,
                color: value === "commit" ? "green" : "gray",
              }))}
              value={deal.forecast ?? null}
              onChange={(v) => void patch({ forecast: v ?? "" } as never, "The forecast")}
            />
          </div>
          <div className="dl-kv">
            <span>Expected close</span>
            <DatePicker
              value={deal.expected_close ?? null}
              today={crm.today}
              label="Expected close"
              danger={deal.past_expected_close}
              disabled={ro}
              onChange={(v) => void patch({ expected_close: v ?? "" }, "The expected close")}
            />
          </div>
        </div>
        <dl className="dl-derived ui-tnum">
          <div>
            <dt>{cur && cur !== rc ? `Weighted, in ${rc}` : "Weighted"}</dt>
            <dd title={`${formatMoney(deal.amount_report, rc)} × ${deal.effective_probability}%`}>{cur && cur !== rc && deal.weighted ? formatConverted(deal.weighted, rc) : formatMoney(deal.weighted, rc)}</dd>
          </div>
          <div>
            <dt>MRR</dt>
            <dd title={preview.mrr ? `${formatMoney(preview.mrr, cur)} a month in ${cur}` : "Not a recurring deal"}>{deal.mrr ? formatMoney(deal.mrr, rc) : "—"}</dd>
          </div>
          <div>
            <dt>ARR</dt>
            <dd>{deal.arr ? formatMoney(deal.arr, rc) : "—"}</dd>
          </div>
          <div>
            <dt>Probability</dt>
            <dd>{deal.effective_probability}%</dd>
          </div>
        </dl>
        {deal.fx_missing ? (
          <p className="ui-warning-text dl-note">
            There is no rate for {deal.currency}, so it counts at par in {rc}. An admin adds the rate in Settings.
          </p>
        ) : (
          fxText(deal.fx, deal.status) && <p className="ui-faint dl-note">{fxText(deal.fx, deal.status)}</p>
        )}
      </div>
    </Block>
  );
}

/** ItemInput: a small input that saves on Enter or blur. */
function ItemInput({ label, value, onCommit, num, disabled }: { label: string; value: string; onCommit: (v: string) => void; num?: boolean; disabled?: boolean }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  return (
    <input
      className={`ui-input ui-input-small${num ? " ui-tnum dl-num" : ""}`}
      aria-label={label}
      inputMode={num ? "decimal" : undefined}
      value={v}
      disabled={disabled}
      onChange={(e) => setV(num ? e.target.value.replace(/[^\d.,]/g, "").replace(",", ".") : e.target.value)}
      onBlur={() => v !== value && onCommit(v.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") (e.target as HTMLInputElement).blur();
        if (e.key === "Escape") setV(value);
      }}
    />
  );
}

// ---------------------------------------------------------------- people

function PeopleBlock({ deal }: { deal: DealView }) {
  const crm = useCrm();
  const saver = useDealSave();
  const toast = useToast();
  const { openPanel, state } = useSales();
  const addRef = useRef<HTMLButtonElement>(null);
  const [adding, setAdding] = useState(false);
  const [q, setQ] = useState("");
  const ids = deal.person_ids ?? [];
  const roles = deal.person_roles ?? {};
  const ro = !crm.canWrite;

  const save = async (
    body: {
      person_ids?: string[];
      primary_person_id?: string;
      person_roles?: Record<string, string[]>;
    },
    label: string,
  ) => {
    const before = {
      person_ids: ids,
      primary_person_id: deal.primary_person_id ?? "",
      person_roles: roles,
    };
    try {
      if (await saver.save(deal, body)) {
        toast.change(label, async () => crm.putDeal(await crmApi.updateDeal(deal.id, before)));
      }
    } catch (e) {
      toast.toast({ text: `${label} failed: ${errText(e)}`, tone: "error" });
    }
  };

  const candidates = useMemo(() => {
    const t = q.trim().toLowerCase();
    const pool = state.people.filter((p) => !ids.includes(p.id));
    const own = pool.filter((p) => p.company_id && p.company_id === deal.company_id);
    const match = (p: (typeof pool)[number]) => !t || p.name.toLowerCase().includes(t) || (p.email ?? "").toLowerCase().includes(t);
    const first = own.filter(match);
    const rest = t.length >= 2 ? pool.filter((p) => p.company_id !== deal.company_id && match(p)).slice(0, 20) : [];
    return { first, rest };
  }, [q, state.people, ids.join(","), deal.company_id]);

  const add = (pid: string) => {
    setAdding(false);
    setQ("");
    const name = crm.names.person(pid)?.name ?? "The person";
    void save(
      {
        person_ids: [...ids, pid],
        ...(ids.length === 0 ? { primary_person_id: pid } : {}),
      },
      `${name} added to the deal`,
    );
  };

  return (
    <Block
      title={`People (${ids.length})`}
      action={
        !ro && (
          <>
            <Tooltip label="Add a person to the deal">
              <button ref={addRef} type="button" className="ui-icon-btn" aria-label="Add a person to the deal" onClick={() => setAdding(true)}>
                <Icon name="plus" size={14} />
              </button>
            </Tooltip>
            <Popover open={adding} onClose={() => setAdding(false)} anchor={addRef} label="Add a person" width={320} align="end">
              <div className="dl-person-pick">
                <input className="ui-input" autoFocus placeholder="Search people by name or email" aria-label="Search people" value={q} onChange={(e) => setQ(e.target.value)} />
                <div className="dl-person-list" role="listbox" aria-label="People">
                  {candidates.first.length > 0 && <div className="ui-micro">At the company</div>}
                  {candidates.first.map((p) => (
                    <button key={p.id} type="button" role="option" aria-selected={false} className="dl-person-opt" onClick={() => add(p.id)}>
                      <Avatar name={p.name} size={20} />
                      <span>{p.name}</span>
                      {p.title && <span className="ui-faint ui-ellipsis">{p.title}</span>}
                    </button>
                  ))}
                  {candidates.rest.length > 0 && <div className="ui-micro">Everyone else</div>}
                  {candidates.rest.map((p) => (
                    <button key={p.id} type="button" role="option" aria-selected={false} className="dl-person-opt" onClick={() => add(p.id)}>
                      <Avatar name={p.name} size={20} />
                      <span>{p.name}</span>
                      <span className="ui-faint ui-ellipsis">{[p.title, p.company_id ? crm.names.company(p.company_id)?.name : ""].filter(Boolean).join(", ")}</span>
                    </button>
                  ))}
                  {candidates.first.length === 0 && candidates.rest.length === 0 && (
                    <p className="ui-faint">{q.trim().length < 2 ? "Type two letters to search everyone." : "Nobody matches. Add the person in People first."}</p>
                  )}
                </div>
              </div>
            </Popover>
          </>
        )
      }
    >
      {ids.length === 0 ? (
        <p className="ui-faint">Nobody is on the deal yet.</p>
      ) : (
        <ul className="dl-people">
          {ids.map((pid) => {
            const p = crm.names.person(pid);
            const primary = deal.primary_person_id === pid;
            const name = p?.name ?? pid;
            return (
              <li key={pid} className="dl-person">
                <Avatar name={name} size={28} />
                <div className="dl-person-main">
                  <button type="button" className="dl-link" onClick={() => openPanel("person", pid)}>
                    {name}
                  </button>
                  {p?.title && <span className="ui-faint ui-ellipsis"> {p.title}</span>}
                  <MultiSelect
                    label={`Roles of ${name}`}
                    placeholder="Add role"
                    disabled={ro}
                    options={DEAL_ROLES.map((r) => ({
                      value: r,
                      label: ROLE_LABEL[r],
                      color: r === "decision_maker" ? "purple" : r === "champion" ? "green" : "blue",
                    }))}
                    value={roles[pid] ?? []}
                    onChange={(v) => void save({ person_roles: { ...roles, [pid]: v } }, `Roles of ${name} changed`)}
                  />
                </div>
                <Tooltip label={primary ? "The main contact" : "Make the main contact"}>
                  <button
                    type="button"
                    className={`ui-icon-btn dl-star${primary ? " dl-star-on" : ""}`}
                    aria-pressed={primary}
                    aria-label={primary ? `${name} is the main contact` : `Make ${name} the main contact`}
                    disabled={ro || primary}
                    onClick={() => void save({ primary_person_id: pid }, `${name} is the main contact`)}
                  >
                    <Icon name="star" size={14} />
                  </button>
                </Tooltip>
                {!ro && (
                  <Tooltip label="Take off the deal">
                    <button
                      type="button"
                      className="ui-icon-btn"
                      aria-label={`Take ${name} off the deal`}
                      onClick={() => {
                        const rest = ids.filter((x) => x !== pid);
                        void save(
                          {
                            person_ids: rest,
                            ...(primary ? { primary_person_id: rest[0] ?? "" } : {}),
                          },
                          `${name} taken off the deal`,
                        );
                      }}
                    >
                      <Icon name="x" size={12} />
                    </button>
                  </Tooltip>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Block>
  );
}

// ---------------------------------------------------------------- next step

function NextStepBlock({ deal }: { deal: DealView }) {
  const crm = useCrm();
  const saver = useDealSave();
  const toast = useToast();
  const ro = !crm.canWrite;
  const task = crm.tasks.get(deal.id);
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const links = { deal_id: deal.id, company_id: deal.company_id, person_ids: deal.person_ids };
  // A next step written as text before tasks existed becomes a task: the
  // form starts from its words, and the text is cleared once planned.
  const saved = async (a: Activity) => {
    crm.putActivity(a);
    setAdding(false);
    if (deal.next_step || deal.next_step_at) {
      try {
        await saver.save(deal, { next_step: "", next_step_at: "" });
      } catch (e) {
        toast.toast({ text: `The old next step text stays on the deal: ${errText(e)}`, tone: "error" });
      }
    }
  };
  const done = async () => {
    if (!task) {
      return;
    }
    setBusy(true);
    try {
      await crmApi.completeActivity(task.id, true);
      crm.putActivity({ ...task, done: true });
      toast.toast({ text: `Done: ${task.subject}. Plan what comes next.` });
      setAdding(true);
    } catch (e) {
      toast.toast({ text: `“${task.subject}” was not marked done: ${errText(e)}`, tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const overdue = !!task?.due && task.due < crm.today;
  const open = deal.status === "open";
  return (
    <Block title="Next step">
      {task ? (
        <div className="ns-next">
          <Icon name={task.kind === "call" ? "call" : task.kind === "meeting" ? "meeting" : task.kind === "email" ? "mail" : "task"} size={16} />
          <span className="ns-next-subject">{task.subject}</span>
          {task.due && (
            <span className={overdue ? "ui-danger-text" : "ui-faint"}>
              {relativeDate(task.due, crm.today)}
              {task.due_time ? ` ${task.due_time}` : ""}
            </span>
          )}
          {!ro && (
            <>
              <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void done()}>
                <Icon name="check" size={14} /> Done
              </button>
              {!adding && (
                <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setAdding(true)}>
                  Plan another
                </button>
              )}
            </>
          )}
        </div>
      ) : ro || !open ? (
        <p className={open ? "ui-warning-text" : "ui-faint"}>
          {deal.next_step ? `${deal.next_step}${deal.next_step_at ? `, ${relativeDate(deal.next_step_at, crm.today)}` : ""}` : open ? "Nothing is planned on this deal." : "The deal is closed."}
        </p>
      ) : null}
      {!ro && open && (adding || !task) && (
        <>
          {!task && deal.next_step && <p className="ui-faint dl-next-task">Written before as text: “{deal.next_step}”. Plan it as a call, a meeting or a task.</p>}
          <NextStepForm today={crm.today} links={links} subject={task ? "" : (deal.next_step ?? "")} autoFocus={adding} onSaved={(a) => void saved(a)} onCancel={task ? () => setAdding(false) : undefined} />
        </>
      )}
    </Block>
  );
}

// ---------------------------------------------------------------- company

function CompanyBlock({ deal }: { deal: DealView }) {
  const crm = useCrm();
  const { openPanel, setQuery } = useSales();
  if (!deal.company_id) {
    return null;
  }
  const c = crm.names.company(deal.company_id);
  const others = crm.data.deals.filter((d) => d.company_id === deal.company_id && d.id !== deal.id);
  return (
    <section className="dl-side-block" aria-label="Company">
      <h3 className="ui-micro">Company</h3>
      <button type="button" className="dl-link" onClick={() => openPanel("company", deal.company_id!)}>
        <Icon name="company" size={14} /> {c?.name ?? deal.company_id}
      </button>
      {c?.segment && <span className="ui-faint"> · {crm.segmentName(c.segment)}</span>}
      {others.length > 0 && (
        <>
          <h3 className="ui-micro">Other deals ({others.length})</h3>
          <ul className="dl-other-deals">
            {others.map((d) => (
              <li key={d.id}>
                <a
                  href={crmHref("deals", d.id)}
                  className="dl-link"
                  onClick={(e) => {
                    e.preventDefault();
                    setQuery({ deal: d.id });
                  }}
                >
                  {d.title}
                </a>
                <span className="ui-faint">
                  {" "}
                  · {d.status === "open" ? d.stage_name : STATUS_LABEL[d.status]}
                  {d.amount ? ` · ${formatMoney(d.amount, d.currency || d.report_currency)}` : ""}
                </span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

// ---------------------------------------------------------------- activity

type ActTab = string;

interface ExtraTab {
  id: string;
  label: string;
  count?: number;
  node: ReactNode;
}

/** ActivityArea: the record's tabs. The page has Activity, Mail, Tasks,
 *  Notes and Files; the side panel, narrower, has Activity (with the
 *  timeline's own filters for mail, tasks and notes), its extra tabs and
 *  Files. */
function ActivityArea({ deal, compact, extra = [], lead }: { deal: DealView; compact?: boolean; extra?: ExtraTab[]; lead?: ReactNode }) {
  const crm = useCrm();
  const toast = useToast();
  const { navigate } = useSales();
  const tl = useTimeline(deal.id);
  const boxes = useMailboxes();
  const [tab, setTab] = useState<ActTab>("activity");
  const [composerKind, setComposerKind] = useState<{
    kind: ComposerKind;
    n: number;
  } | null>(null);
  const [thread, setThread] = useState<MailThread | null>(null);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const idBase = useId();
  const items = useMemo(
    () => (tl.entries ? timelineItems(tl.entries, deal, crm.names, crm.data.config.pipelines).filter((i) => !hidden.has(i.id)) : []),
    [tl.entries, deal, crm.names, crm.data.config.pipelines, hidden],
  );
  const counts = tl.entries ? tabCounts(tl.entries) : null;
  const ro = !crm.canWrite;
  const people = (deal.person_ids ?? []).map((id) => crm.names.person(id)).filter(Boolean);
  const primary = deal.primary_person_id ? crm.names.person(deal.primary_person_id) : undefined;
  const defaultTo = (primary?.email ?? people.find((p) => p?.email)?.email) || "";
  const addressee = primary ?? people.find((p) => p?.email) ?? people[0];
  const allTemplates = useTemplates();
  const templates = useMemo(
    () =>
      filled(
        allTemplates,
        varsFor({ person: addressee?.name, company: deal.company_id ? crm.names.company(deal.company_id)?.name : undefined, deal: deal.title, me: userName(crm.me) }),
      ),
    [allTemplates, addressee?.name, deal.company_id, deal.title, crm.me, crm.names],
  );

  const compose = (kind: ComposerKind) => {
    setTab("activity");
    setComposerKind((c) => ({ kind, n: (c?.n ?? 0) + 1 }));
  };
  // Attach file opens the Files tab with its upload button focused, so
  // Enter or a click picks the files.
  const [attachAsk, setAttachAsk] = useState(0);
  const attach = () => {
    setTab("files");
    setAttachAsk((n) => n + 1);
  };
  useShortcut("f", attach, {
    label: "Attach a file",
    group: "Record",
    enabled: !ro,
  });
  useRecordDo(ro ? { file: () => setTab("files") } : { call: () => compose("call"), note: () => compose("note"), task: () => compose("task"), file: attach });
  useShortcut("n", () => compose("note"), {
    label: "New note",
    group: "Record",
    enabled: !ro,
  });
  useShortcut("t", () => compose("task"), {
    label: "New task",
    group: "Record",
    enabled: !ro,
  });
  useShortcut("m", () => compose("mail"), {
    label: "New mail",
    group: "Record",
    enabled: !ro,
  });
  useShortcut("shift+c", () => compose("call"), {
    label: "Log a call",
    group: "Record",
    enabled: !ro,
  });
  useCommands((): Command[] =>
    ro
      ? []
      : [
          { id: `deal:${deal.id}:call`, label: "Log call", icon: "phone", kind: "command", context: true, create: true, shortcut: "shift+c", run: () => compose("call") },
          { id: `deal:${deal.id}:note`, label: "Log note", icon: "note", kind: "command", context: true, create: true, shortcut: "n", run: () => compose("note") },
          { id: `deal:${deal.id}:task`, label: "New task on this deal", icon: "check", kind: "command", context: true, create: true, shortcut: "t", run: () => compose("task") },
          { id: `deal:${deal.id}:mail`, label: "New email on this deal", icon: "mail", kind: "command", context: true, create: true, shortcut: "m", run: () => compose("mail") },
          { id: `deal:${deal.id}:file`, label: "Attach file", icon: "attach", kind: "command", context: true, keywords: ["upload", "files", "document"], shortcut: "f", run: attach },
        ],
  );
  const tabItems = compact
    ? [{ id: "activity", label: "Activity" }, ...extra.map((x) => ({ id: x.id, label: x.label, count: x.count })), { id: "files", label: "Files", count: counts?.files }]
    : [
        { id: "activity", label: "Activity" },
        { id: "mail", label: "Mail", count: counts?.mail },
        { id: "tasks", label: "Tasks", count: counts?.tasks },
        { id: "notes", label: "Notes", count: counts?.notes },
        { id: "files", label: "Files", count: counts?.files },
      ];
  const tabAt = (i: number) => tabItems[i]?.id;
  useShortcut("1", () => tabAt(0) && setTab(tabAt(0)!), {
    label: "First tab of the record",
    group: "Record",
  });
  useShortcut("2", () => tabAt(1) && setTab(tabAt(1)!), {
    label: "Second tab of the record",
    group: "Record",
  });
  useShortcut("3", () => tabAt(2) && setTab(tabAt(2)!), {
    label: "Third tab of the record",
    group: "Record",
  });
  useShortcut("4", () => tabAt(3) && setTab(tabAt(3)!), {
    label: "Fourth tab of the record",
    group: "Record",
  });
  useShortcut("5", () => tabAt(4) && setTab(tabAt(4)!), {
    label: "Fifth tab of the record",
    group: "Record",
  });

  const after = async () => {
    await tl.reload();
    void crm.reload();
  };

  const submit = async (s: ComposerSubmit) => {
    const base = {
      deal_id: deal.id,
      company_id: deal.company_id,
      person_ids: deal.person_ids,
    };
    if (s.kind === "note") {
      await crmApi.createNote({ body: s.text, ...base });
    } else if (s.kind === "task") {
      await crmApi.createActivity({
        kind: "task",
        subject: s.text,
        due: s.due,
        due_time: s.time,
        ...base,
      });
    } else if (s.kind === "call" || s.kind === "meeting") {
      const a = await crmApi.createActivity({
        kind: s.kind,
        subject: `${s.kind === "call" ? "Call" : "Meeting"}: ${s.outcome ?? "held"}`,
        due: s.due ?? crm.today,
        duration_min: s.duration,
        note: s.text || undefined,
        ...base,
      });
      await crmApi.completeActivity(a.id, true);
      if (s.followUp) {
        await crmApi.createActivity({
          kind: "task",
          subject: s.followUp.subject,
          due: s.followUp.due,
          ...base,
        });
      }
    } else if (s.kind === "mail") {
      const gaps = unfilled(`${s.subject ?? ""}\n${s.text}`);
      if (gaps.length) {
        throw new Error(`Replace ${gaps.map((g) => `{{${g}}}`).join(", ")} with the real text before sending.`);
      }
      const box = boxes.send.find((b) => b.email === s.from);
      if (!box) {
        throw new Error("Choose one of your mailboxes that can send.");
      }
      const to = (s.to ?? "").split(/[,;\s]+/).filter(Boolean);
      const p = await crmApi.sendMail({
        mailbox_id: box.id,
        to,
        subject: s.subject ?? "",
        body_text: s.text,
        deal_id: deal.id,
      });
      toast.toast({
        text: `Message to ${to.join(", ")} goes out in 10 seconds.`,
        ms: 10000,
        actions: [
          {
            label: "Undo",
            run: () =>
              void crmApi
                .cancelMail(p.pending_id)
                .then(() => toast.toast({ text: "The message was not sent." }))
                .catch((e) =>
                  toast.toast({
                    text: `It could not be stopped: ${errText(e)}`,
                    tone: "error",
                  }),
                ),
          },
        ],
      });
      window.setTimeout(() => void tl.reload(), 12000);
      return;
    }
    await after();
  };

  const toggleTask = async (itemId: string, done: boolean) => {
    const r = refOf(itemId);
    try {
      await crmApi.completeActivity(r.id, done);
      toast.change(done ? "Task done" : "Task reopened", async () => {
        await crmApi.completeActivity(r.id, !done);
        await after();
      });
      await after();
    } catch (e) {
      toast.toast({
        text: `The task was not changed: ${errText(e)}`,
        tone: "error",
      });
    }
  };

  const pin = async (itemId: string, pinned: boolean) => {
    const r = refOf(itemId);
    if (r.kind !== "note") {
      return;
    }
    try {
      await crmApi.updateNote(r.id, { pinned });
      await tl.reload();
    } catch (e) {
      toast.toast({
        text: `The note was not ${pinned ? "pinned" : "unpinned"}: ${errText(e)}`,
        tone: "error",
      });
    }
  };

  /** remove: the kit's soft delete: hidden at once, deleted when the
   *  Undo toast is gone. */
  const remove = (itemId: string) => {
    const r = refOf(itemId);
    const del = r.kind === "note" ? crmApi.deleteNote : r.kind === "activity" ? crmApi.deleteActivity : r.kind === "file" ? crmApi.deleteFile : null;
    if (!del) {
      toast.toast({
        text: "Only notes, tasks, logged calls and files are deleted here.",
      });
      return;
    }
    const item = items.find((i) => i.id === itemId);
    const unhide = () =>
      setHidden((h) => {
        const n = new Set(h);
        n.delete(itemId);
        return n;
      });
    toast.remove({
      name: item ? itemName(item) : r.kind === "file" ? "The file" : "The entry",
      hide: () => setHidden((h) => new Set(h).add(itemId)),
      restore: unhide,
      commit: () => del(r.id).then(after),
      serverUndo: () => restoreDeleted(r.kind, r.id).then(after),
    });
  };

  const connect =
    !boxes.loaded || boxes.send.length > 0
      ? {}
      : boxes.reconsent
        ? {
            connectText: `${boxes.reconsent.email} needs your consent again before it can send.`,
            connectLabel: "Sign in again",
            onConnectMailbox: () =>
              void crmApi
                .reconsent(boxes.reconsent!.id)
                .then((r) => (window.location.href = r.url))
                .catch((e) => toast.toast({ text: errText(e), tone: "error" })),
          }
        : {
            connectText: "Connect your Google mailbox in Mailboxes to send from aemarket.",
            connectLabel: "Open Mailboxes",
            onConnectMailbox: () => navigate("/mailboxes"),
          };

  const filtered = (kinds: string[]) => items.filter((i) => kinds.includes(i.kind));
  return (
    <section className="dl-activity" aria-label="Activity">
      <Tabs
        label="Record"
        idBase={idBase}
        value={tab}
        onChange={(t) => {
          setTab(t as ActTab);
          setThread(null);
        }}
        items={tabItems}
      />
      <div {...tabPanelProps(idBase, tab)} className="dl-activity-panel">
        {tab === "activity" && lead}
        {extra.find((x) => x.id === tab)?.node}
        {!ro && (tab === "activity" || tab === "notes" || tab === "tasks") && (
          <div id="record-composer">
          <Composer
            key={composerKind ? `${composerKind.kind}-${composerKind.n}` : "c"}
            recordKey={`deal.${deal.id}`}
            today={crm.today}
            mailboxes={boxes.send.map((b) => b.email)}
            defaultTo={defaultTo}
            startKind={composerKind?.kind ?? (tab === "tasks" ? "task" : undefined)}
            focusOnOpen={!!composerKind}
            kinds={["note", "task", "mail", "call", "meeting"]}
            templates={templates}
            onSubmit={submit}
            {...connect}
          />
          </div>
        )}
        {tl.error && !tl.entries && (tab === "activity" || tab === "mail" || tab === "tasks" || tab === "notes" || tab === "files") && (
          <ErrorState text={`The timeline could not be loaded. ${tl.error}`} onRetry={() => void tl.reload()} />
        )}
        {!tl.entries && !tl.error && !extra.some((x) => x.id === tab) && <Skeleton shape="text" count={compact ? 3 : 6} />}
        {tl.entries && tab === "activity" && (
          <Timeline
            items={items}
            today={crm.today}
            onToggleTask={ro ? undefined : (id, done) => void toggleTask(id, done)}
            onPin={ro ? undefined : (id, p) => void pin(id, p)}
            onDelete={ro ? undefined : remove}
          />
        )}
        {tl.entries && tab === "tasks" && (
          <Timeline items={filtered(["task", "call", "meeting"])} today={crm.today} onToggleTask={ro ? undefined : (id, done) => void toggleTask(id, done)} onDelete={ro ? undefined : remove} />
        )}
        {tl.entries && tab === "notes" && <Timeline items={filtered(["note"])} today={crm.today} onPin={ro ? undefined : (id, p) => void pin(id, p)} onDelete={ro ? undefined : remove} />}
        {tl.entries &&
          tab === "mail" &&
          (thread ? <ThreadView thread={thread} onBack={() => setThread(null)} /> : <MailList entries={tl.entries} onOpen={setThread} onWrite={ro ? undefined : () => compose("mail")} />)}
        {tl.entries && tab === "files" && <FilesTab deal={deal} entries={tl.entries} onChange={after} onDelete={ro ? undefined : (id) => remove(`f:${id}`)} hidden={hidden} focusUpload={attachAsk} />}
      </div>
    </section>
  );
}

function MailList({ entries, onOpen, onWrite }: { entries: TimelineEntry[]; onOpen: (t: MailThread) => void; onWrite?: () => void }) {
  const crm = useCrm();
  const threads = entries.filter((e) => e.mail).map((e) => e.mail!);
  if (threads.length === 0) {
    return <EmptyState icon="mail" text="No mail on this deal yet. Mail with its people appears here once their mailboxes sync." primary={onWrite ? { label: "Write", run: onWrite } : undefined} />;
  }
  return (
    <ul className="dl-threads">
      {threads.map((t) => {
        if (t.private) {
          return (
            <li key={t.id}>
              <span className="dl-thread dl-thread-private">
                <span className="dl-thread-top">
                  <span className="ui-ellipsis">
                    <Icon name="lock" size={12} /> {privateThreadTitle(t.owner)}
                  </span>
                  <span className="ui-faint ui-tnum">{formatDate(t.at.slice(0, 10), crm.today)}</span>
                </span>
              </span>
            </li>
          );
        }
        const last = t.messages[t.messages.length - 1];
        return (
          <li key={t.id}>
            <button type="button" className="dl-thread" onClick={() => onOpen(t)}>
              <span className="dl-thread-top">
                <strong className="ui-ellipsis">{t.subject || "(no subject)"}</strong>
                <span className="ui-faint ui-tnum">{formatDate(dayOf(t.at), crm.today)}</span>
              </span>
              <span className="ui-faint ui-ellipsis">
                {(t.participants ?? []).join(", ")} · {t.messages.length} {t.messages.length === 1 ? "message" : "messages"}
                {last?.file_ids?.length ? " · attachments" : ""}
              </span>
              {last?.body_text && <span className="ui-clamp-2 dl-excerpt">{last.body_text.slice(0, 300)}</span>}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

/** ThreadView: the conversation; older messages fold to one line, the
 *  last two are open (the Gmail convention). Bodies are shown as text. */
function ThreadView({ thread, onBack }: { thread: MailThread; onBack: () => void }) {
  const crm = useCrm();
  const n = thread.messages.length;
  const [open, setOpen] = useState<Record<number, boolean>>(() => Object.fromEntries(thread.messages.map((_, i) => [i, i >= n - 2])));
  return (
    <div className="dl-threadview">
      <button type="button" className="dl-link" onClick={onBack}>
        <Icon name="chevron-left" size={14} /> Threads
      </button>
      <h3>{thread.subject || "(no subject)"}</h3>
      <ol className="dl-messages">
        {thread.messages.map((m, i) => (
          <li key={i} className="dl-message">
            <button type="button" className="dl-message-head" aria-expanded={!!open[i]} onClick={() => setOpen((o) => ({ ...o, [i]: !o[i] }))}>
              <strong>{m.from}</strong>
              <span className="ui-faint"> → {(m.to ?? []).join(", ")}</span>
              <span className="ui-toolbar-gap" />
              <span className="ui-faint ui-tnum" title={withZone(formatDateTime(m.at, crm.today))}>
                {formatDateTime(m.at, crm.today)}
              </span>
            </button>
            {open[i] ? <pre className="dl-message-body">{m.body_text || "(no text part)"}</pre> : <p className="ui-faint ui-ellipsis">{(m.body_text ?? "").slice(0, 160)}</p>}
            {open[i] && m.file_ids && m.file_ids.length > 0 && (
              <p>
                {m.file_ids.map((f) => (
                  <a key={f} href={crmApi.fileUrl(f, true)} className="dl-link">
                    <Icon name="attach" size={12} /> attachment
                  </a>
                ))}
              </p>
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

function FilesTab({ deal, entries, onChange, onDelete, hidden, focusUpload = 0 }: { deal: DealView; entries: TimelineEntry[]; onChange: () => Promise<void>; onDelete?: (id: string) => void; hidden: Set<string>; focusUpload?: number }) {
  const crm = useCrm();
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const uploadBtn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (focusUpload > 0) {
      uploadBtn.current?.scrollIntoView?.({ block: "nearest" });
      uploadBtn.current?.focus();
    }
  }, [focusUpload]);
  const [busy, setBusy] = useState(0);
  const [over, setOver] = useState(false);
  const files = entries.filter((e) => e.file && !hidden.has(`f:${e.file.id}`)).map((e) => e.file!);
  const upload = async (list: FileList | File[]) => {
    const arr = Array.from(list);
    setBusy((b) => b + arr.length);
    for (const f of arr) {
      try {
        await crmApi.uploadFile(f, {
          deal_id: deal.id,
          company_id: deal.company_id,
        });
      } catch (e) {
        toast.toast({
          text: `${f.name} was not uploaded: ${errText(e)}`,
          tone: "error",
        });
      } finally {
        setBusy((b) => b - 1);
      }
    }
    await onChange();
  };
  return (
    <div
      className={`dl-files${over ? " dl-files-over" : ""}`}
      onDragOver={(e) => {
        if (crm.canWrite && e.dataTransfer.types.includes("Files")) {
          e.preventDefault();
          setOver(true);
        }
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        if (crm.canWrite && e.dataTransfer.files.length) {
          void upload(e.dataTransfer.files);
        }
      }}
    >
      {crm.canWrite && (
        <div className="dl-files-drop">
          <input ref={input} type="file" multiple hidden onChange={(e) => e.target.files && void upload(e.target.files).then(() => input.current && (input.current.value = ""))} />
          <button ref={uploadBtn} type="button" className="ui-btn ui-btn-small" disabled={busy > 0} onClick={() => input.current?.click()}>
            <Icon name={busy ? "spinner" : "attach"} size={14} />
            {busy ? `Uploading ${busy}…` : "Upload files"}
          </button>
          <span className="ui-faint">or drop them here, up to 50 MB each</span>
        </div>
      )}
      {files.length === 0 ? (
        <p className="ui-faint">No files on this deal.</p>
      ) : (
        <ul className="dl-file-list">
          {files.map((f) => (
            <li key={f.id} className="dl-file">
              <Icon name="file" size={16} />
              <a href={crmApi.fileUrl(f.id, true)} className="dl-link ui-ellipsis" download={f.name} title={`Download ${f.name}`}>
                {f.name}
              </a>
              <span className="ui-faint ui-tnum">{formatSize(f.size)}</span>
              <span className="ui-faint">
                {f.by ? `${f.by}, ` : ""}
                {formatDate(dayOf(f.at), crm.today)}
              </span>
              {f.type?.startsWith("image/") && (
                <a href={crmApi.fileUrl(f.id)} target="_blank" rel="noreferrer" className="dl-link">
                  View
                </a>
              )}
              {onDelete && (
                <button type="button" className="ui-icon-btn" aria-label={`Delete ${f.name}`} onClick={() => onDelete(f.id)}>
                  <Icon name="trash" size={14} />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export { formatNumber, CURRENCIES };
