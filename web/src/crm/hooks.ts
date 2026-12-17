// Data hooks of the CRM screens: the configuration (shared by every screen
// and refetched after an admin edits it), the saved views of a list, and
// a whole list loaded page by page.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSales } from "../context";

import { SalesError } from "../api";
import type { SavedView } from "../ui/table";
import { useToast } from "../ui/Toast";
import { crmApi, loadAll } from "./accountsApi";
import { shippedViews } from "./records";
import type { AccountRow, ContactRow, CRMConfigView, StoredView } from "./types";

export function errorText(e: unknown): string {
  return e instanceof SalesError ? e.detail : e instanceof Error ? e.message : "The request failed.";
}

/** errorCode: the machine code of a failed request ("internal",
 *  "network"), shown under an error state (crm-ux.md 13.3). */
export function errorCode(e: unknown): string | undefined {
  if (e instanceof SalesError) {
    return e.code || (e.status ? `HTTP ${e.status}` : undefined);
  }
  return undefined;
}

// ---- configuration ----

let cfgCache: CRMConfigView | null = null;
let cfgLoading: Promise<CRMConfigView> | null = null;
const cfgListeners = new Set<(c: CRMConfigView) => void>();

/** reloadConfig refetches the configuration and tells every screen. */
export async function reloadConfig(): Promise<CRMConfigView> {
  cfgLoading = crmApi.config();
  try {
    const c = await cfgLoading;
    cfgCache = c;
    cfgListeners.forEach((f) => f(c));
    return c;
  } finally {
    cfgLoading = null;
  }
}

export function useCrmConfig(): {
  cfg: CRMConfigView | null;
  error: string | null;
  reload: () => Promise<void>;
} {
  const [cfg, setCfg] = useState<CRMConfigView | null>(cfgCache);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    cfgListeners.add(setCfg);
    if (!cfgCache) {
      (cfgLoading ?? reloadConfig()).catch((e) => setError(errorText(e)));
    }
    return () => {
      cfgListeners.delete(setCfg);
    };
  }, []);
  const reload = useCallback(async () => {
    try {
      setError(null);
      await reloadConfig();
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  return { cfg, error, reload };
}

// ---- saved views ----

export function toKit(v: StoredView): SavedView {
  return {
    id: v.id,
    name: v.name,
    shared: v.shared,
    columns: v.columns,
    filters: v.filters as SavedView["filters"],
    sorts: v.sorts,
    aggregates: (v.aggregates ?? {}) as SavedView["aggregates"],
    isDefault: v.isDefault,
    layout: v.layout === "board" ? "board" : "table",
  };
}

export function toStored(v: SavedView): StoredView {
  return {
    id: v.id,
    name: v.name,
    shared: v.shared,
    columns: v.columns,
    filters: v.filters.map((f) => ({
      field: f.field,
      op: f.op,
      values: f.values,
    })),
    sorts: v.sorts,
    aggregates: Object.fromEntries(Object.entries(v.aggregates ?? {}).filter(([, a]) => a && a !== "none")) as Record<string, string>,
    isDefault: v.isDefault || undefined,
    layout: v.layout === "board" ? "board" : undefined,
  };
}

/** useViews: a list's saved views from the server, the shipped ones until
 *  someone saves; a change is shown at once and saved for writers. The
 *  deals pass their own shipped views (the board among them). */
export function useViews(entity: "company" | "person" | "deal", canWrite: boolean, shipped?: () => SavedView[]) {
  const toast = useToast();
  const [views, setViews] = useState<SavedView[]>(() => (shipped ? shipped() : entity === "deal" ? [] : shippedViews(entity)));
  const [ready, setReady] = useState(false);
  const current = useRef(views);
  current.current = views;
  useEffect(() => {
    let live = true;
    crmApi
      .views(entity)
      .then((vs) => {
        if (live && vs.length > 0) {
          setViews(vs.map(toKit));
        }
      })
      .catch(() => undefined)
      .finally(() => live && setReady(true));
    return () => {
      live = false;
    };
  }, [entity]);
  const change = useCallback(
    (next: SavedView[]) => {
      const before = current.current;
      setViews(next);
      if (!canWrite) {
        return;
      }
      crmApi.putViews(entity, next.map(toStored)).catch((e) => {
        setViews(before);
        toast.toast({
          text: `The views were not saved: ${errorText(e)}`,
          tone: "error",
        });
      });
    },
    [entity, canWrite, toast],
  );
  return { views, setViews: change, ready };
}

// ---- whole lists ----

export interface ListState<T> {
  rows: T[] | null;
  error: string | null;
  /** errorCode: the code of the last failure, if the server gave one. */
  errorCode?: string;
  reload: () => Promise<void>;
  /** patch changes rows in place before the server answers. */
  patch: (ids: string[], f: (r: T) => T) => void;
}

function useList<T extends { id: string }>(load: () => Promise<T[]>): ListState<T> {
  const [rows, setRows] = useState<T[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [code, setCode] = useState<string | undefined>(undefined);
  const seq = useRef(0);
  const reload = useCallback(async () => {
    const mine = ++seq.current;
    try {
      const r = await load();
      if (mine === seq.current) {
        setRows(r);
        setError(null);
      }
    } catch (e) {
      if (mine === seq.current) {
        setError(errorText(e));
        setCode(errorCode(e));
      }
    }
  }, [load]);
  useEffect(() => {
    void reload();
  }, [reload]);
  const patch = useCallback((ids: string[], f: (r: T) => T) => {
    const set = new Set(ids);
    setRows((rs) => rs?.map((r) => (set.has(r.id) ? f(r) : r)) ?? rs);
  }, []);
  return { rows, error, errorCode: code, reload, patch };
}

const loadCompanies = () => loadAll<AccountRow>((offset, limit) => crmApi.companies({ offset, limit }));

/** useCompanyRefs: every company's id and name, for the record cards'
 *  company fields: the names the shell already holds (the directory), so a
 *  record page does not download every company. */
export function useCompanyRefs(): { id: string; name: string }[] {
  const { state } = useSales();
  return useMemo(() => state.companies.map((c) => ({ id: c.id, name: c.name })), [state.companies]);
}
const loadPeople = () => loadAll<ContactRow>((offset, limit) => crmApi.people({ offset, limit }));

export function useCompanies(): ListState<AccountRow> {
  return useList(loadCompanies);
}

export function usePeople(): ListState<ContactRow> {
  return useList(loadPeople);
}

// ---- actions asked through the address ----

/** RecordDo: an action the palette asks of a record before its page is
 *  open, passed as ?do= on the record's address. */
export type RecordDo = "call" | "note" | "task" | "file" | "stage";

/** useRecordDo runs the action ?do= names once the record is shown, if
 *  this part of the page handles it, and takes it out of the address. */
export function useRecordDo(handlers: Partial<Record<RecordDo, () => void>>, ready = true) {
  const { route, setQuery } = useSales();
  const want = route.query.do as RecordDo | undefined;
  const ref = useRef(handlers);
  ref.current = handlers;
  useEffect(() => {
    if (!ready || !want || !ref.current[want]) {
      return;
    }
    const t = window.setTimeout(() => {
      ref.current[want]?.();
      setQuery({ do: undefined });
    }, 0);
    return () => window.clearTimeout(t);
  }, [want, ready, setQuery]);
}
