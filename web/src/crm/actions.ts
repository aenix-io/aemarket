// What a user does to deals, shared by the board, the table, the record
// and the bulk bar: move a stage (a lost stage asks the reason), win (an
// empty amount asks the final one), lose, reopen, convert a lead, change
// the owner. Each change offers Undo in its toast.

import { useMemo } from "react";

import { useToast } from "../ui/Toast";
import { crmApi, type DealView } from "./dealsApi";
import { stageOf } from "./deals";
import type { Dialogs } from "./dialogs";
import { useCrm } from "./store";

export class Cancelled extends Error {
  constructor() {
    super("cancelled");
    this.name = "Cancelled";
  }
}

function plural(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`;
}

export function useDealActions(dialogs: Dialogs) {
  const crm = useCrm();
  const toast = useToast();
  return useMemo(() => {
    const find = (id: string) => crm.data.deals.find((d) => d.id === id);
    const reasons = crm.data.config.lists.lost_reasons;
    const pipelines = crm.data.config.pipelines;

    /** back: put a deal where it stood before a change, for Undo. */
    const back = async (before: DealView) => {
      // Read the deal as the server has it: this closure was made before
      // the change it undoes.
      let cur = await crmApi.deal(before.id);
      if (cur.status !== "open" && cur.status !== "lead" && (before.status === "open" || before.status === "lead")) {
        cur = await crmApi.reopenDeal(before.id);
      }
      if (before.stage_id && before.stage_id !== cur.stage_id) {
        cur = await crmApi.moveDeal(before.id, {
          stage_id: before.stage_id,
          pipeline_id: before.pipeline_id,
        });
      }
      if ((before.owner ?? "") !== (cur.owner ?? "")) {
        cur = await crmApi.updateDeal(before.id, { owner: before.owner ?? "" });
      }
      crm.putDeal(cur);
    };

    const lose = async (id: string, quiet = false): Promise<DealView> => {
      const d = find(id);
      const a = await dialogs.lost({ title: d?.title ?? "deal", reasons });
      if (!a) {
        throw new Cancelled();
      }
      const out = await crmApi.loseDeal(id, {
        reason: a.reason,
        note: a.note || undefined,
      });
      crm.putDeal(out);
      if (!quiet && d) {
        toast.change(`${d.title} marked lost: ${a.reason}`, () => back(d));
      }
      return out;
    };

    const win = async (id: string): Promise<DealView> => {
      const d = find(id);
      if (d && !d.amount) {
        const m = await dialogs.won({
          title: d.title,
          currency: d.currency || crm.data.report_currency,
        });
        if (!m) {
          throw new Cancelled();
        }
        if (m.amount) {
          crm.putDeal(
            await crmApi.updateDeal(id, {
              amount: m.amount,
              currency: m.currency,
            }),
          );
        }
      }
      const out = await crmApi.winDeal(id);
      crm.putDeal(out);
      if (d) {
        toast.change(`${d.title} won`, () => back(d));
      }
      return out;
    };

    /** move: into a stage of any pipeline; won and lost stages close the deal. */
    const move = async (id: string, stageId: string, quiet = false): Promise<DealView> => {
      const d = find(id);
      const at = stageOf(pipelines, stageId);
      if (!at) {
        throw new Error("That stage no longer exists. Reload the page.");
      }
      let body: {
        stage_id: string;
        pipeline_id: string;
        lost_reason?: string;
        lost_note?: string;
      } = { stage_id: stageId, pipeline_id: at.pipeline.id };
      if (at.stage.kind === "lost") {
        const a = await dialogs.lost({ title: d?.title ?? "deal", reasons });
        if (!a) {
          throw new Cancelled();
        }
        body = {
          ...body,
          lost_reason: a.reason,
          lost_note: a.note || undefined,
        };
      }
      if (at.stage.kind === "won" && d && !d.amount) {
        const m = await dialogs.won({
          title: d.title,
          currency: d.currency || crm.data.report_currency,
        });
        if (!m) {
          throw new Cancelled();
        }
        if (m.amount) {
          crm.putDeal(
            await crmApi.updateDeal(id, {
              amount: m.amount,
              currency: m.currency,
            }),
          );
        }
      }
      const out = await crmApi.moveDeal(id, body);
      crm.putDeal(out);
      if (!quiet && d) {
        toast.change(`${d.title} moved to ${at.stage.name}`, () => back(d));
      }
      return out;
    };

    const reopen = async (id: string) => {
      const d = find(id);
      const out = await crmApi.reopenDeal(id);
      crm.putDeal(out);
      toast.toast({
        text: `${d?.title ?? "The deal"} is open again in ${out.stage_name ?? "its pipeline"}.`,
        ms: 4000,
      });
      return out;
    };

    const convert = async (ids: string[]) => {
      const leads = ids.map(find).filter((d): d is DealView => !!d && d.status === "lead");
      if (leads.length === 0) {
        toast.toast({
          text: "Only leads are converted, and none is selected.",
          tone: "error",
        });
        return;
      }
      const place = await dialogs.place({
        title: leads.length === 1 ? `Convert “${leads[0].title}” to a deal` : `Convert ${leads.length} leads to deals`,
        action: "Convert",
        pipelines,
        allStages: false,
      });
      if (!place) {
        return;
      }
      let done = 0;
      for (const l of leads) {
        try {
          crm.putDeal(
            await crmApi.convertLead(l.id, {
              pipeline_id: place.pipelineId,
              stage_id: place.stageId,
            }),
          );
          done++;
        } catch (e) {
          toast.toast({
            text: `${l.title} was not converted: ${e instanceof Error ? e.message : String(e)}`,
            tone: "error",
          });
        }
      }
      if (done) {
        const st = stageOf(pipelines, place.stageId);
        toast.toast({
          text: `${plural(done, "lead", "leads")} converted into ${st?.pipeline.name ?? "the pipeline"} · ${st?.stage.name ?? ""}`,
          tone: "success",
        });
      }
    };

    const bulk = async (ids: string[], label: (n: number) => string, one: (d: DealView) => Promise<DealView>) => {
      const before = ids.map(find).filter((d): d is DealView => !!d);
      const ok: DealView[] = [];
      for (const d of before) {
        try {
          crm.putDeal(await one(d));
          ok.push(d);
        } catch (e) {
          if (e instanceof Cancelled) {
            return;
          }
          toast.toast({
            text: `${d.title}: ${e instanceof Error ? e.message : String(e)}`,
            tone: "error",
          });
        }
      }
      if (ok.length) {
        toast.change(label(ok.length), async () => {
          for (const d of ok) {
            await back(d);
          }
        });
      }
    };

    const bulkMove = async (ids: string[]) => {
      const first = find(ids[0]);
      const place = await dialogs.place({
        title: `Move ${plural(ids.length, "deal", "deals")} to a stage`,
        action: "Move",
        pipelines,
        initial: first?.pipeline_id,
        allStages: true,
      });
      if (!place) {
        return;
      }
      const at = stageOf(pipelines, place.stageId);
      let lost: { reason: string; note: string } | null = null;
      if (at?.stage.kind === "lost") {
        lost = await dialogs.lost({
          title: plural(ids.length, "deal", "deals"),
          reasons,
        });
        if (!lost) {
          return;
        }
      }
      await bulk(
        ids,
        (n) => `${plural(n, "deal", "deals")} moved to ${at?.stage.name ?? "the stage"}`,
        (d) =>
          crmApi.moveDeal(d.id, {
            stage_id: place.stageId,
            pipeline_id: place.pipelineId,
            ...(lost ? { lost_reason: lost.reason, lost_note: lost.note || undefined } : {}),
          }),
      );
    };

    const bulkOwner = async (ids: string[]) => {
      const o = await dialogs.owner({
        title: `Owner of ${plural(ids.length, "deal", "deals")}`,
        owners: crm.owners,
      });
      if (!o) {
        return;
      }
      await bulk(
        ids,
        (n) => `${plural(n, "deal", "deals")} given to ${o}`,
        (d) => crmApi.updateDeal(d.id, { owner: o }),
      );
    };

    const bulkLose = async (ids: string[]) => {
      const open = ids.filter((id) => {
        const s = find(id)?.status;
        return s === "open" || s === "lead";
      });
      if (open.length === 0) {
        toast.toast({
          text: "Only open deals and leads are marked lost, and none is selected.",
          tone: "error",
        });
        return;
      }
      const a = await dialogs.lost({
        title: plural(open.length, "deal", "deals"),
        reasons,
      });
      if (!a) {
        return;
      }
      await bulk(
        open,
        (n) => `${plural(n, "deal", "deals")} marked lost: ${a.reason}`,
        (d) =>
          crmApi.loseDeal(d.id, {
            reason: a.reason,
            note: a.note || undefined,
          }),
      );
    };

    return {
      lose,
      win,
      move,
      reopen,
      convert,
      bulkMove,
      bulkOwner,
      bulkLose,
      back,
    };
  }, [crm, dialogs, toast]);
}
