// Shared loading state of the publishing screens: the destinations and the
// accounts change rarely, so one fetch serves every screen of a visit.

import { useCallback, useEffect, useState } from "react";

import { contentApi } from "./api";
import type { AccountView, DestInfo, Destination } from "./types";

export interface Loaded<T> {
  data: T | null;
  error: string | null;
  reload: () => void;
}

/** useLoad runs a fetch and keeps its result, its error and a reload. */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[]): Loaded<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    let live = true;
    setError(null);
    fn().then(
      (d) => live && setData(d),
      (e: unknown) => live && setError(errorText(e)),
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, n]);
  const reload = useCallback(() => setN((x) => x + 1), []);
  return { data, error, reload };
}

let destCache: Promise<DestInfo[]> | null = null;

/** useDestinations: the destination table, fetched once per visit. */
export function useDestinations(): Loaded<DestInfo[]> {
  return useLoad(() => {
    destCache ??= contentApi.destinations().then((r) => r.destinations ?? []);
    return destCache.catch((e) => {
      destCache = null;
      throw e;
    });
  }, []);
}

/** useAccounts: the connected accounts. */
export function useAccounts(): Loaded<AccountView[]> {
  return useLoad(() => contentApi.accounts(), []);
}

export function destMap(ds: readonly DestInfo[] | null): Map<Destination, DestInfo> {
  return new Map((ds ?? []).map((d) => [d.id, d]));
}

/** errorText: what to show of a failed request. */
export function errorText(e: unknown): string {
  if (e && typeof e === "object") {
    const x = e as { detail?: string; message?: string };
    return x.detail || x.message || "The request failed.";
  }
  return String(e);
}

/** errorCode: the problem code of a failed request. */
export function errorCode(e: unknown): string {
  if (e && typeof e === "object") {
    const x = e as { code?: string };
    return x.code ?? "";
  }
  return "";
}

/** errorStatus: the HTTP status of a failed request. */
export function errorStatus(e: unknown): number {
  if (e && typeof e === "object") {
    const x = e as { status?: number };
    return x.status ?? 0;
  }
  return 0;
}
