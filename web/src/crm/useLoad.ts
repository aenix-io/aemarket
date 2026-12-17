// useLoad: one server read for a screen, with its loading and error states,
// a reload, and a setter for optimistic updates.

import { useCallback, useEffect, useRef, useState } from "react";

import { SalesError } from "../api";

export type Load<T> = { data: T | undefined; error: SalesError | null; loading: boolean; reload: () => Promise<T | undefined>; set: (fn: (d: T) => T) => void };

export function useLoad<T>(fn: () => Promise<T>, deps: readonly unknown[]): Load<T> {
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<SalesError | null>(null);
  const [loading, setLoading] = useState(true);
  const seq = useRef(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const reload = useCallback(async () => {
    const n = ++seq.current;
    setLoading(true);
    try {
      const v = await fnRef.current();
      if (n === seq.current) {
        setData(v);
        setError(null);
      }
      return v;
    } catch (e) {
      if (n === seq.current) {
        setError(e instanceof SalesError ? e : new SalesError(0, "Error", e instanceof Error ? e.message : String(e), ""));
      }
      return undefined;
    } finally {
      if (n === seq.current) {
        setLoading(false);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  useEffect(() => {
    void reload();
  }, [reload]);
  const set = useCallback((f: (d: T) => T) => setData((d) => (d === undefined ? d : f(d))), []);
  return { data, error, loading, reload, set };
}

/** errorText: what a failed call says to the user. */
export function errorText(e: unknown): string {
  if (e instanceof SalesError) {
    return e.detail || e.title;
  }
  return e instanceof Error ? e.message : String(e);
}
