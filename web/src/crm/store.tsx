// The CRM data the Deals screens share: GET /api/crm once, a deal replaced
// in place when a call answers with it, a reload after the rest; the names
// of companies and people come from the outreach state the app holds. A
// deal's page opened by its address reads only the deal, its company's
// other deals and its open activities (with the configuration), and the
// whole CRM is read when the list opens.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { usePendingDeletes } from "../ui/Toast";

import { useSales } from "../context";
import { segmentLabel } from "../kinds";
import type { FieldEnv } from "../ui/fields";
import type { FieldDef, RecordRef } from "../ui/types";
import { crmApi as accountsApi } from "./accountsApi";
import { crmApi, type Activity, type CrmData, type CrmMailbox, type DealView } from "./dealsApi";
import { dealDefs, EMPTY_CRM, nextTasks, ownersOf, type Names } from "./deals";

export interface CrmCtx {
  data: CrmData;
  loading: boolean;
  error: string | null;
  reload: () => Promise<void>;
  /** putDeal replaces one deal with the server's answer. */
  putDeal: (d: DealView) => void;
  /** putActivity adds or replaces one activity with the server's answer,
   *  so a planned next step shows at once. */
  putActivity: (a: Activity) => void;
  dropDeal: (id: string) => void;
  names: Names;
  env: FieldEnv;
  defs: FieldDef[];
  owners: string[];
  tasks: ReturnType<typeof nextTasks>;
  me: string;
  canWrite: boolean;
  canAdmin: boolean;
  today: string;
  /** mailboxes: the CRM's view of the mailboxes, read once on demand. */
  mailboxes: () => Promise<CrmMailbox[]>;
  segmentName: (s: string | undefined) => string;
}

const Ctx = createContext<CrmCtx | null>(null);

export function useCrm(): CrmCtx {
  const c = useContext(Ctx);
  if (!c) {
    throw new Error("useCrm outside CrmProvider");
  }
  return c;
}

/** CrmProvider loads the CRM, or takes it from `initial` (tests). */
export function CrmProvider({ children, initial, focus }: { children: ReactNode; initial?: CrmData; focus?: string }) {
  const { state, companies, people, today, canWrite } = useSales();
  const [raw, setData] = useState<CrmData>(initial ?? EMPTY_CRM);
  // a deal deleted a moment ago stays off the screens while its Undo is
  // offered, even when the CRM loads again meanwhile
  const pending = usePendingDeletes();
  const data = useMemo(() => (pending.size ? { ...raw, deals: raw.deals.filter((d) => !pending.has(`deal:${d.id}`)) } : raw), [raw, pending]);
  const [loading, setLoading] = useState(!initial);
  const [error, setError] = useState<string | null>(null);
  const seq = useRef(0);
  const boxes = useRef<Promise<CrmMailbox[]> | null>(null);
  // partial: data holds one deal's record, not the whole CRM.
  const [partial, setPartial] = useState(false);
  const [configOwners, setConfigOwners] = useState<string[]>([]);
  const focusRef = useRef(focus);
  focusRef.current = focus;

  const loadRecord = useCallback(async (id: string) => {
    const mine = ++seq.current;
    try {
      const [cfg, rec] = await Promise.all([accountsApi.config(), crmApi.dealRecord(id)]);
      if (mine === seq.current) {
        setData({
          config: cfg.config as unknown as CrmData["config"],
          layouts: cfg.layouts,
          report_currency: cfg.report_currency,
          targets: cfg.targets,
          counts: {},
          deals: [rec.deal, ...rec.related],
          activities: rec.activities,
        });
        setConfigOwners(cfg.owners ?? []);
        setPartial(true);
        setError(null);
      }
    } catch (e) {
      if (mine === seq.current) {
        setError(e instanceof Error ? e.message : "The deal could not be loaded.");
      }
    } finally {
      if (mine === seq.current) {
        setLoading(false);
      }
    }
  }, []);

  const loadAll = useCallback(async () => {
    const mine = ++seq.current;
    try {
      const d = await crmApi.crm();
      if (mine === seq.current) {
        setData(d);
        setPartial(false);
        setError(null);
      }
    } catch (e) {
      if (mine === seq.current) {
        setError(e instanceof Error ? e.message : "The CRM could not be loaded.");
      }
    } finally {
      if (mine === seq.current) {
        setLoading(false);
      }
    }
  }, []);

  // reload: the deal's record while only it is held, else the whole CRM.
  const reload = useCallback(async () => {
    const id = focusRef.current;
    if (id && (partial || seq.current === 0)) {
      return loadRecord(id);
    }
    return loadAll();
  }, [partial, loadRecord, loadAll]);

  // The first load, and the move between a deal's page and the list: a
  // page reads its record unless the whole CRM is held; the list reads the
  // whole CRM once.
  const started = useRef(false);
  useEffect(() => {
    if (initial) {
      return;
    }
    if (!started.current) {
      started.current = true;
      void (focus ? loadRecord(focus) : loadAll());
      return;
    }
    if (!focus && partial) {
      setLoading(true);
      void loadAll();
    } else if (focus && partial && !data.deals.some((d) => d.id === focus)) {
      setLoading(true);
      void loadRecord(focus);
    }
  }, [focus, initial, partial, data.deals, loadAll, loadRecord]);

  const putDeal = useCallback((d: DealView) => {
    setData((cur) => {
      const has = cur.deals.some((x) => x.id === d.id);
      return {
        ...cur,
        deals: has ? cur.deals.map((x) => (x.id === d.id ? d : x)) : [d, ...cur.deals],
      };
    });
  }, []);
  const putActivity = useCallback((a: Activity) => {
    setData((cur) => {
      const has = cur.activities.some((x) => x.id === a.id);
      return { ...cur, activities: has ? cur.activities.map((x) => (x.id === a.id ? a : x)) : [...cur.activities, a] };
    });
  }, []);
  const dropDeal = useCallback(
    (id: string) =>
      setData((cur) => ({
        ...cur,
        deals: cur.deals.filter((x) => x.id !== id),
      })),
    [],
  );

  const names: Names = useMemo(
    () => ({
      company: (id) => {
        const c = companies.get(id);
        return c ? { name: c.name, segment: c.segment } : undefined;
      },
      person: (id) => {
        const p = people.get(id);
        return p
          ? {
              name: p.name,
              title: p.title,
              email: p.email,
              company_id: p.company_id,
            }
          : undefined;
      },
    }),
    [companies, people],
  );
  const records: RecordRef[] = useMemo(
    () => [
      ...state.companies.map((c) => ({
        id: c.id,
        name: c.name,
        kind: "company" as const,
      })),
      ...state.people.map((p) => ({
        id: p.id,
        name: p.name,
        kind: "person" as const,
      })),
    ],
    [state.companies, state.people],
  );
  const owners = useMemo(() => {
    const own = ownersOf(data.deals, state.me);
    return partial ? [...own, ...configOwners.filter((o) => !own.includes(o)).sort()] : own;
  }, [data.deals, state.me, partial, configOwners]);
  const defs = useMemo(
    () =>
      dealDefs({
        pipelines: data.config.pipelines,
        fields: data.config.fields,
        lists: data.config.lists,
        owners,
        reportCurrency: data.report_currency,
      }),
    [data.config, owners, data.report_currency],
  );
  const tasks = useMemo(() => nextTasks(data.activities), [data.activities]);
  const env: FieldEnv = useMemo(() => ({ today, currency: data.report_currency, records }), [today, data.report_currency, records]);

  const value: CrmCtx = {
    data,
    loading,
    error,
    reload,
    putDeal,
    putActivity,
    dropDeal,
    names,
    env,
    defs,
    owners,
    tasks,
    me: state.me,
    canWrite,
    canAdmin: !!state.can_admin,
    today,
    mailboxes: () => {
      if (!boxes.current) {
        boxes.current = crmApi.mailboxes().catch((e) => {
          boxes.current = null;
          throw e;
        });
      }
      return boxes.current;
    },
    segmentName: (s) => segmentLabel(s),
  };
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
