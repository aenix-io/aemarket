// The CRM data the Deals screens share: GET /api/crm once, a deal replaced
// in place when a call answers with it, a reload after the rest; the names
// of companies and people come from the outreach state the app holds.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { usePendingDeletes } from "../ui/Toast";

import { useSales } from "../context";
import { segmentLabel } from "../kinds";
import type { FieldEnv } from "../ui/fields";
import type { FieldDef, RecordRef } from "../ui/types";
import { crmApi, type CrmData, type CrmMailbox, type DealView } from "./dealsApi";
import { dealDefs, EMPTY_CRM, nextTasks, ownersOf, type Names } from "./deals";

export interface CrmCtx {
  data: CrmData;
  loading: boolean;
  error: string | null;
  reload: () => Promise<void>;
  /** putDeal replaces one deal with the server's answer. */
  putDeal: (d: DealView) => void;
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
export function CrmProvider({ children, initial }: { children: ReactNode; initial?: CrmData }) {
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

  const reload = useCallback(async () => {
    const mine = ++seq.current;
    try {
      const d = await crmApi.crm();
      if (mine === seq.current) {
        setData(d);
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

  useEffect(() => {
    if (!initial) {
      void reload();
    }
  }, [reload, initial]);

  const putDeal = useCallback((d: DealView) => {
    setData((cur) => {
      const has = cur.deals.some((x) => x.id === d.id);
      return {
        ...cur,
        deals: has ? cur.deals.map((x) => (x.id === d.id ? d : x)) : [d, ...cur.deals],
      };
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
  const owners = useMemo(() => ownersOf(data.deals, state.me), [data.deals, state.me]);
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
