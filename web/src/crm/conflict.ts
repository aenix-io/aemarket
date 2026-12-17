// Concurrent edits of a record (docs/design/crm.md, "Concurrent edits"): an
// edit names the version of the record it was made on; when someone changed
// the same field meanwhile, the server answers 409 recordChanged with the
// record as it is now, and the page offers to reload it or to keep its own
// value.

import { useCallback, useEffect } from "react";
import { SalesError } from "../api";
import { useToast } from "../ui/Toast";
import { crmApi, type DealInput, type DealView } from "./dealsApi";
import { useCrm } from "./store";

/** Conflict is what a 409 recordChanged carries. */
export interface Conflict<T> {
  /** by: the login of whoever changed the record; "" when not known. */
  by: string;
  /** fields: the record's fields both edits changed. */
  fields: string[];
  /** version and current: the record as it is now. */
  version: string;
  current: T;
}

/** conflictOf reads a 409 recordChanged; null for any other error. */
export function conflictOf<T>(e: unknown): Conflict<T> | null {
  if (!(e instanceof SalesError) || e.status !== 409 || e.code !== "recordChanged" || !e.body) {
    return null;
  }
  const b = e.body;
  return {
    by: typeof b.by === "string" ? b.by : "",
    fields: Array.isArray(b.fields) ? b.fields.filter((f): f is string => typeof f === "string") : [],
    version: typeof b.version === "string" ? b.version : "",
    current: b.current as T,
  };
}

/** conflictText says who changed the record and what the user can do. */
export function conflictText(kind: string, by: string, name?: (login: string) => string): string {
  const who = by ? (name ? name(by) : by) : "Someone";
  return `${who} changed this ${kind}. Reload to see their version, or keep yours.`;
}

/** withBase adds the record's version to an edit, when the page has one. */
export function withBase<B extends object>(body: B, version: string | undefined): B & { base_version?: string } {
  return version ? { ...body, base_version: version } : body;
}

/** useDealVersion reads the deal by id once, so the page holds its
 *  version: the deals list leaves versions out. */
export function useDealVersion(id: string) {
  const crm = useCrm();
  useEffect(() => {
    let live = true;
    crmApi
      .deal(id)
      .then((d) => live && crm.putDeal(d))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [id]);
}

/** useDealSave saves an edit of a deal on the version the page holds. It
 *  answers the saved deal, or null when someone changed the same field
 *  meanwhile: then a toast offers Reload (show their version) and Keep mine
 *  (save again on their version). Other errors are thrown. */
export function useDealSave() {
  const crm = useCrm();
  const toast = useToast();
  const save = useCallback(
    async (deal: DealView, body: DealInput): Promise<DealView | null> => {
      try {
        const d = await crmApi.updateDeal(deal.id, withBase(body, deal.version));
        crm.putDeal(d);
        return d;
      } catch (e) {
        const c = conflictOf<DealView>(e);
        if (!c) {
          throw e;
        }
        toast.toast({
          text: conflictText("deal", c.by),
          tone: "error",
          ms: 0,
          actions: [
            { label: "Reload", run: () => crm.putDeal(c.current) },
            {
              label: "Keep mine",
              run: () =>
                void crmApi
                  .updateDeal(deal.id, withBase(body, c.version))
                  .then((d) => crm.putDeal(d))
                  .catch((err: unknown) => toast.toast({ text: `Your change was not saved: ${err instanceof Error ? err.message : String(err)}`, tone: "error" })),
            },
          ],
        });
        return null;
      }
    },
    [crm, toast],
  );
  /** saveValues sets custom field values on the deal's version and reads
   *  the deal back. */
  const saveValues = useCallback(
    async (deal: DealView, fields: Record<string, unknown>): Promise<DealView | null> => {
      try {
        await crmApi.setValues("deal", deal.id, fields, deal.version);
        const d = await crmApi.deal(deal.id);
        crm.putDeal(d);
        return d;
      } catch (e) {
        const c = conflictOf<DealView>(e);
        if (!c) {
          throw e;
        }
        toast.toast({
          text: conflictText("deal", c.by),
          tone: "error",
          ms: 0,
          actions: [
            { label: "Reload", run: () => crm.putDeal(c.current) },
            {
              label: "Keep mine",
              run: () =>
                void crmApi
                  .setValues("deal", deal.id, fields, c.version)
                  .then(() => crmApi.deal(deal.id))
                  .then((d) => crm.putDeal(d))
                  .catch((err: unknown) => toast.toast({ text: `Your change was not saved: ${err instanceof Error ? err.message : String(err)}`, tone: "error" })),
            },
          ],
        });
        return null;
      }
    },
    [crm, toast],
  );
  return { save, saveValues };
}
