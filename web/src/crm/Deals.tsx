// The Deals screen (crm-ux.md 4, 5): saved views as tabs over one list of
// deals; a board view draws the chosen pipeline's open deals as columns
// (count, total and weighted in the report currency, rotting, drag to move
// with undo, Won and Lost while dragging, quick add); a table view filters,
// sorts, edits in place and acts on a selection; Leads converts. A deal
// opens in the side panel (?deal=) or as its own page (/crm/deals/<id>).

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { salesApi } from "../api";
import { useSales } from "../context";
import { crmHref, type Route } from "../routes";
import { Board, type QuickAddInput } from "../ui/Board";
import { DataTable, type BulkAction } from "../ui/DataTable";
import { formatCompact, formatNumber } from "../ui/money";
import { EmptyState, ErrorState } from "../ui/primitives";
import { Select } from "../ui/Select";
import { useShortcut } from "../ui/Shortcuts";
import { PeekPanel, peekNeighbours } from "../ui/SidePanel";
import type { Row } from "../ui/table";
import { useToast } from "../ui/Toast";
import type { Money } from "../ui/types";
import { Cancelled, useDealActions } from "./actions";
import { crmApi, type CrmData } from "./dealsApi";
import { useViews } from "./hooks";
import { useScreenPrefs } from "../ui/assistant/context";
import type { CrmScreenProps } from "./screens";
import { boardDeals, boardOrder, boardStages, cellChange, DEAL_VIEW_PREFIX, dealCard, dealColumns, dealRows, LEADS_VIEW, listedDeals, livePipelines, pipelineTotals, shippedViews } from "./deals";
import { useDialogs } from "./dialogs";
import { DealPage, DealPeek } from "./DealRecord";
import { NextStepPopover } from "./NextStep";
import { CrmProvider, useCrm } from "./store";
import "./deals.css";
import { count } from "../ui/format";

const PIPELINE_KEY = "aemarket.crm.pipeline";
const BIG_KEY = "aemarket.crm.board.big";
const COMPACT_KEY = "aemarket.crm.board.compact";

function stored(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function store(key: string, v: string) {
  try {
    window.localStorage.setItem(key, v);
  } catch {
    // a preference; storage may be off
  }
}

export function DealsScreen({ route, id, initial }: CrmScreenProps & { initial?: CrmData }) {
  const r = id && !route.id ? { ...route, id } : route;
  return (
    <CrmProvider initial={initial} focus={r.id}>
      <DealsRoute route={r} />
    </CrmProvider>
  );
}

function DealsRoute({ route }: { route: Route }) {
  const crm = useCrm();
  if (crm.error && crm.data.deals.length === 0 && !crm.loading) {
    return (
      <div className="sales-page">
        <ErrorState text={`The deals could not be loaded. ${crm.error}`} onRetry={() => void crm.reload()} />
      </div>
    );
  }
  if (route.id) {
    return <DealPage id={route.id} />;
  }
  return <DealsList route={route} />;
}

export function DealsList({ route }: { route: Route }) {
  const crm = useCrm();
  const { navigate, setQuery, run, state } = useSales();
  const toast = useToast();
  const dialogs = useDialogs();
  const act = useDealActions(dialogs);
  // The deal list's views live with the other lists' (GET and PUT
  // /api/crm/views/deal); the shipped ones show until someone saves.
  const { views: saved, setViews: changeViews } = useViews("deal", crm.canWrite, () => shippedViews(crm.me, crm.today));
  // The user's own columns (My settings) replace those of the shipped views.
  const myCols = useScreenPrefs("deals").columns;
  const all = useMemo(() => withMyColumns(saved, myCols), [saved, myCols]);

  const activeView = all.find((v) => v.id === route.query.view) ?? all.find((v) => v.isDefault) ?? all[0];
  const pipelines = useMemo(() => livePipelines(crm.data.config.pipelines), [crm.data.config.pipelines]);
  const pipelineId = (() => {
    const asked = pipelines.find((p) => p.id === route.query.pipeline);
    const kept = pipelines.find((p) => p.id === stored(PIPELINE_KEY) && p.kind !== "cfp");
    return (asked ?? kept ?? pipelines[0])?.id ?? "";
  })();
  const pipeline = pipelines.find((p) => p.id === pipelineId);
  // Weighted is the large number unless the pipeline's stages carry no
  // probability (then every weighted sum is zero and says nothing).
  const [bigPick, setBig] = useState<"weighted" | "total" | null>(() => {
    const v = stored(BIG_KEY);
    return v === "total" || v === "weighted" ? v : null;
  });
  const big = bigPick ?? (pipeline && pipeline.stages.some((s) => (s.probability ?? 0) > 0) ? "weighted" : "total");
  const [compact, setCompact] = useState(() => stored(COMPACT_KEY) === "1");
  const switcher = useRef<HTMLSpanElement>(null);
  useShortcut("mod+shift+p", () => switcher.current?.querySelector<HTMLButtonElement>("button")?.click(), { label: "Switch the pipeline", group: "Lists and boards" });

  const columns = useMemo(
    () =>
      dealColumns({
        pipelines: crm.data.config.pipelines,
        fields: crm.data.config.fields,
        lists: crm.data.config.lists,
        owners: crm.owners,
        reportCurrency: crm.data.report_currency,
      }),
    [crm.data.config, crm.owners, crm.data.report_currency],
  );
  const customDefs = useMemo(() => crm.data.config.fields.filter((f) => f.entity === "deal"), [crm.data.config.fields]);
  const customKeys = useMemo(() => new Set(customDefs.map((f) => f.key)), [customDefs]);
  // Talk proposals are no sales: they show only on the board of their own pipeline.
  const onBoard = activeView?.layout === "board";
  const listed = useMemo(() => listedDeals(crm.data.deals, onBoard ? pipeline : undefined), [crm.data.deals, onBoard, pipeline]);
  const rows = useMemo(() => dealRows(listed, crm.names, crm.tasks, customDefs), [listed, crm.names, crm.tasks, customDefs]);
  const byId = useMemo(() => new Map(crm.data.deals.map((d) => [d.id, d])), [crm.data.deals]);
  // The board's Undo calls the onMove it captured before the move: it
  // reads the deals as they are now.
  const latest = useRef(byId);
  latest.current = byId;
  const openId = route.query.deal;
  const lastShown = useRef<string[]>([]);

  const open = useCallback(
    (id: string, opts: { full: boolean }) => {
      if (opts.full) {
        navigate(crmHref("deals", id));
      } else {
        setQuery({ deal: id });
      }
    },
    [navigate, setQuery],
  );

  const onCellChange = async (rowId: string, key: string, value: unknown) => {
    const ch = cellChange(key, value as never, crm.data.config.pipelines, customKeys);
    switch (ch.kind) {
      case "readonly":
        throw new Error(ch.hint);
      case "move":
        try {
          await act.move(rowId, ch.stageId, true);
        } catch (e) {
          if (e instanceof Cancelled) {
            throw new Error("Moving was cancelled.");
          }
          throw e;
        }
        return;
      case "values":
        await crmApi.setValues("deal", rowId, ch.fields);
        crm.putDeal(await crmApi.deal(rowId));
        return;
      case "deal":
        crm.putDeal(await crmApi.updateDeal(rowId, ch.body));
        return;
    }
  };

  const companyOptions = useMemo(() => state.companies.map((c) => ({ value: c.id, label: c.name, color: "blue" })).sort((a, b) => a.label.localeCompare(b.label)), [state.companies]);

  const newDeal = async (pid?: string) => {
    const a = await dialogs.newDeal({
      pipelines: crm.data.config.pipelines,
      companies: companyOptions,
      pipelineId: pid ?? pipelineId,
      currency: crm.data.report_currency,
    });
    if (!a) {
      return;
    }
    try {
      const d = await crmApi.createDeal({
        title: a.title,
        company_id: a.companyId ?? undefined,
        ...(a.lead ? { status: "lead" } : { pipeline_id: a.pipelineId, stage_id: a.stageId }),
        ...(a.amount.amount ? { amount: a.amount.amount, currency: a.amount.currency } : {}),
      });
      crm.putDeal(d);
      setQuery({ deal: d.id });
      toast.toast({
        text: `${d.title} created${a.lead ? " as a lead" : ` in ${d.stage_name}`}.`,
        tone: "success",
      });
    } catch (e) {
      toast.toast({
        text: `The deal was not created: ${e instanceof Error ? e.message : String(e)}`,
        tone: "error",
      });
    }
  };

  // "New deal" from the palette or the Create menu arrives as ?new=1
  useEffect(() => {
    if (route.query.new && crm.canWrite) {
      setQuery({ new: undefined });
      void newDeal();
    }
  }, [route.query.new]);

  // planning: the deal whose next step is being planned from its card.
  const [planning, setPlanning] = useState<string | null>(null);
  const planAnchor = useRef<HTMLElement | null>(null);
  const planned = planning ? byId.get(planning) : undefined;
  const planPopover = planned ? (
    <NextStepPopover
      open
      anchor={planAnchor}
      title={planned.title}
      today={crm.today}
      subject={planned.next_step ?? ""}
      links={{ deal_id: planned.id, company_id: planned.company_id, person_ids: planned.person_ids }}
      onClose={() => setPlanning(null)}
      onSaved={(a) => crm.putActivity(a)}
    />
  ) : null;

  const quickAdd = async (stage: string, input: QuickAddInput): Promise<string> => {
    let companyId = "";
    if (input.company) {
      const q = input.company.toLowerCase();
      const exact = state.companies.filter((c) => c.name.toLowerCase() === q);
      const prefix = exact.length ? exact : state.companies.filter((c) => c.name.toLowerCase().startsWith(q));
      if (prefix.length === 1) {
        companyId = prefix[0].id;
      } else if (prefix.length > 1) {
        throw new Error(`${count(prefix.length, "company")} start with “${input.company}”: type the whole name.`);
      } else {
        const c = (await salesApi.createCompany({ name: input.company })) as {
          id: string;
        };
        companyId = c.id;
        void run(() => Promise.resolve(null));
      }
    } else {
      throw new Error("Name the company the deal is with.");
    }
    const d = await crmApi.createDeal({
      title: input.title,
      company_id: companyId,
      pipeline_id: pipelineId,
      stage_id: stage,
      ...(input.amount ? { amount: input.amount, currency: crm.data.report_currency } : {}),
    });
    crm.putDeal(d);
    return d.id;
  };

  const renderBoard = (shown: Row[]) => {
    if (!pipeline) {
      return <EmptyState icon="pipeline" text="There is no pipeline yet. An admin adds one in Settings." />;
    }
    const ids = new Set(shown.map((r) => r.id));
    const deals = boardDeals(crm.data.deals, pipeline.id, ids);
    lastShown.current = boardOrder(deals, pipeline);
    const cards = deals.map((d) => dealCard(d, crm.names, crm.tasks.get(d.id)));
    return (
      <Board
        key={pipeline.id}
        stages={boardStages(pipeline)}
        cards={cards}
        currency={crm.data.report_currency}
        today={crm.today}
        big={big}
        compact={compact}
        openCard={openId}
        label={`${pipeline.name} pipeline`}
        onOpen={open}
        onMove={async (id, stage) => {
          if (latest.current.get(id)?.stage_id === stage) {
            return;
          }
          await act.move(id, stage, true);
        }}
        onWon={(id) =>
          void act.win(id).catch(
            (e) =>
              !(e instanceof Cancelled) &&
              toast.toast({
                text: `Not won: ${e instanceof Error ? e.message : String(e)}`,
                tone: "error",
              }),
          )
        }
        onLost={(id) =>
          void act.lose(id).catch(
            (e) =>
              !(e instanceof Cancelled) &&
              toast.toast({
                text: `Not lost: ${e instanceof Error ? e.message : String(e)}`,
                tone: "error",
              }),
          )
        }
        onQuickAdd={crm.canWrite ? quickAdd : undefined}
        onPlan={
          crm.canWrite
            ? (id, el) => {
                planAnchor.current = el;
                setPlanning(id);
              }
            : undefined
        }
      />
    );
  };

  const isBoard = activeView?.layout === "board";
  const summaryText = (shown: Row[], board: boolean) => {
    const cur = crm.data.report_currency;
    if (board && pipeline) {
      const t = pipelineTotals(boardDeals(crm.data.deals, pipeline.id, new Set(shown.map((r) => r.id))));
      return `${formatNumber(t.count)} open · ${formatCompact(t.total, cur)} · weighted ${formatCompact(t.weighted, cur)}`;
    }
    // The table's filtered and sorted rows: the side panel steps through them.
    lastShown.current = shown.map((r) => r.id);
    let sum = 0;
    for (const r of shown) {
      sum += byId.get(r.id)?.amount_report ?? 0;
    }
    return `${formatNumber(shown.length)} ${shown.length === 1 ? "deal" : "deals"} · ${formatCompact(sum, cur)}`;
  };

  const bulkActions: BulkAction[] = [
    {
      id: "move",
      label: "Move stage",
      icon: "arrow-right",
      run: (ids) => void act.bulkMove(ids),
    },
    {
      id: "owner",
      label: "Owner",
      icon: "person",
      run: (ids) => void act.bulkOwner(ids),
    },
    {
      id: "lost",
      label: "Mark lost",
      icon: "x",
      danger: true,
      run: (ids) => void act.bulkLose(ids),
    },
    ...(activeView?.id === LEADS_VIEW
      ? [
          {
            id: "convert",
            label: "Convert to deal",
            icon: "deal" as const,
            run: (ids: string[]) => void act.convert(ids),
          },
        ]
      : []),
  ];

  const toolbarStart = isBoard ? (
    <span ref={switcher} className="dl-pipeline-switch" title="Switch the pipeline (⌘⇧P)">
      <Select
        label="Pipeline"
        options={pipelines.map((p) => ({
          value: p.id,
          label: `${p.name}${p.kind === "cfp" ? " (call for papers)" : ""} · ${crm.data.deals.filter((d) => d.status === "open" && d.pipeline_id === p.id).length}`,
          color: "blue",
        }))}
        value={pipelineId}
        onChange={(v) => {
          if (v) {
            if (pipelines.find((p) => p.id === v)?.kind !== "cfp") {
              store(PIPELINE_KEY, v);
            }
            setQuery({ pipeline: v });
          }
        }}
      />
    </span>
  ) : null;
  const toolbarEnd = isBoard ? (
    <>
      <span className="dl-seg" role="group" aria-label="Column total shown large">
        <button type="button" aria-pressed={big === "weighted"} onClick={() => (setBig("weighted"), store(BIG_KEY, "weighted"))}>
          Weighted
        </button>
        <button type="button" aria-pressed={big === "total"} onClick={() => (setBig("total"), store(BIG_KEY, "total"))}>
          Total
        </button>
      </span>
      <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-pressed={compact} onClick={() => (setCompact(!compact), store(COMPACT_KEY, compact ? "0" : "1"))}>
        {compact ? "Full cards" : "Compact cards"}
      </button>
    </>
  ) : null;

  const peekDeal = openId ? byId.get(openId) : undefined;
  const order = lastShown.current.includes(peekDeal?.id ?? "") ? lastShown.current : isBoard && pipeline ? boardOrder(boardDeals(crm.data.deals, pipeline.id, null), pipeline) : rows.map((r) => r.id);
  const nav = peekDeal ? peekNeighbours(order, peekDeal.id) : null;

  return (
    <div className="sales-page dl-deals" data-fb="crm.deals">
      <DataTable
        noun={["deal", "deals"]}
        icon="deal"
        columns={columns}
        rows={rows}
        env={crm.env}
        views={all}
        activeView={activeView?.id ?? ""}
        onActiveViewChange={(id) => setQuery({ view: id })}
        onViewsChange={changeViews}
        onCellChange={onCellChange}
        onOpen={open}
        openRow={openId}
        bulkActions={crm.canWrite ? bulkActions : []}
        onNew={crm.canWrite ? () => void newDeal() : undefined}
        height={Math.max(360, (typeof window === "undefined" ? 800 : window.innerHeight) - 210)}
        loading={crm.loading}
        pinned="title"
        renderBoard={renderBoard}
        toolbarStart={toolbarStart}
        toolbarEnd={toolbarEnd}
        summaryText={summaryText}
        onCreateOption={(_key, label) => ({
          value: label,
          label,
          color: "gray",
        })}
      />
      {peekDeal && (
        <PeekPanel
          title={peekDeal.title}
          label={peekDeal.title}
          onClose={() => setQuery({ deal: undefined })}
          onExpand={() => navigate(crmHref("deals", peekDeal.id))}
          expandLabel="Open the deal page"
          onPrev={nav?.prev ? () => setQuery({ deal: nav.prev }) : undefined}
          onNext={nav?.next ? () => setQuery({ deal: nav.next }) : undefined}
          position={nav?.position}
        >
          <DealPeek id={peekDeal.id} dialogs={dialogs} />
        </PeekPanel>
      )}
      {planPopover}
      {dialogs.node}
    </div>
  );
}

/** moneyOf: a cell's money value, for tests. */
export function moneyOf(v: unknown): Money | null {
  return v && typeof v === "object" && "amount" in (v as Money) ? (v as Money) : null;
}

/** withMyColumns gives the shipped views the user's own columns, in the
 *  user's order, keeping each column's width where the view had it. */
export function withMyColumns<V extends { id: string; columns: { key: string; width?: number }[] }>(views: V[], keys: readonly string[]): V[] {
  if (keys.length === 0) return views;
  return views.map((v) => {
    if (!v.id.startsWith(DEAL_VIEW_PREFIX)) return v;
    const width = new Map(v.columns.map((c) => [c.key, c.width]));
    return { ...v, columns: keys.map((key) => ({ key, width: width.get(key) ?? 140 })) };
  });
}
