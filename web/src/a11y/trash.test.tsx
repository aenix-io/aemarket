// @vitest-environment jsdom
//
// The soft delete and the server Trash together: before its DELETE goes out
// a delete is undone on the client; after it, Undo restores the record
// from the Trash (POST /api/crm/undo/{id}/revert). And the admin screens
// that list the Trash, the activity log and the status pass axe-core.

import axe from "axe-core";
import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ActivitySection, OpsBanner, StatusSection, TrashSection } from "../crm/Ops";
import { restoreDeleted, trashEntryFor, type UndoEntry } from "../crm/opsApi";
import { ToastProvider, useToast, type ToastApi } from "../ui/Toast";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const entry = (over: Partial<UndoEntry>): UndoEntry => ({
  id: "u1",
  kind: "delete",
  entity: "deal",
  record_id: "d1",
  title: "Acme PoC",
  summary: "delete deal Acme PoC",
  at: "2026-12-17T10:00:00Z",
  by: "alice",
  count: 1,
  expires: "2027-01-16T10:00:00Z",
  reversible: true,
  ...over,
});

const TRASH: UndoEntry[] = [
  entry({ id: "u1", at: "2026-12-17T09:00:00Z" }),
  entry({ id: "u2", at: "2026-12-17T10:00:00Z" }),
  entry({ id: "u3", at: "2026-12-17T11:00:00Z", reverted_at: "2026-12-17T11:05:00Z", reverted_by: "alice" }),
  entry({ id: "u4", entity: "note", record_id: "n1", title: "Call notes" }),
];

/** serve answers the ops routes from fixtures and records what was called. */
function serve(calls: string[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? "GET"} ${url}`);
      const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
      if (url.endsWith("/api/crm/trash")) return json(TRASH);
      if (url.endsWith("/api/crm/activity-log")) return json([entry({ id: "b1", kind: "bulk", entity: "", record_id: "", summary: "edit 12 companies: segment", count: 12 })]);
      if (url.endsWith("/api/status")) return json({ red: true, items: [{ key: "backup", title: "Backup failed", state: "red", detail: "The last backup did not finish." }, { key: "push", title: "Data pushed", state: "ok", detail: "" }] });
      if (url.includes("/revert")) return json({ restored: 1, skipped: [] });
      return new Response("", { status: 204 });
    }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  document.body.innerHTML = "";
});

async function mount(node: ReactElement) {
  const el = document.createElement("div");
  document.body.appendChild(el);
  const root = createRoot(el);
  await act(async () => root.render(node));
  // let the loads resolve (the fetch stub answers at once)
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
  return { el, root };
}

describe("trashEntryFor", () => {
  it("picks the newest delete of the record that is not reverted", () => {
    expect(trashEntryFor(TRASH, "deal", "d1")?.id).toBe("u2");
    expect(trashEntryFor(TRASH, "note", "n1")?.id).toBe("u4");
    expect(trashEntryFor(TRASH, "deal", "d9")).toBeUndefined();
  });

  it("restores through the revert route", async () => {
    const calls: string[] = [];
    serve(calls);
    await restoreDeleted("deal", "d1");
    expect(calls).toEqual(["GET /api/crm/trash", "POST /api/crm/undo/u2/revert"]);
  });
});

describe("a soft delete", () => {
  function Grab({ to }: { to: { api?: ToastApi } }) {
    to.api = useToast();
    return null;
  }

  it("is undone on the client before its DELETE, and from the Trash after it", async () => {
    vi.useFakeTimers();
    const holder: { api?: ToastApi } = {};
    await mount(
      <ToastProvider>
        <Grab to={holder} />
      </ToastProvider>,
    );
    const commit = vi.fn(async () => undefined);
    const serverUndo = vi.fn(async () => undefined);
    const restore = vi.fn();

    // Undo inside the window: nothing is deleted, nothing is reverted
    await act(async () => holder.api!.remove({ name: "Deal Acme", hide: () => {}, restore, commit, serverUndo, ms: 1000 }));
    await act(async () => holder.api!.undo());
    await act(async () => vi.advanceTimersByTimeAsync(3000));
    expect(commit).not.toHaveBeenCalled();
    expect(serverUndo).not.toHaveBeenCalled();
    expect(restore).toHaveBeenCalledTimes(1);

    // the toast runs out: the DELETE goes; a later Undo restores from the Trash
    await act(async () => holder.api!.remove({ name: "Deal Acme", hide: () => {}, restore, commit, serverUndo, ms: 1000 }));
    await act(async () => vi.advanceTimersByTimeAsync(2000));
    expect(commit).toHaveBeenCalledTimes(1);
    await act(async () => holder.api!.undo());
    await act(async () => vi.advanceTimersByTimeAsync(10));
    expect(serverUndo).toHaveBeenCalledTimes(1);
    expect(restore).toHaveBeenCalledTimes(2);
  });

  it("cannot be undone after its DELETE when the server keeps no Trash for it", async () => {
    vi.useFakeTimers();
    const holder: { api?: ToastApi } = {};
    const { el } = await mount(
      <ToastProvider>
        <Grab to={holder} />
      </ToastProvider>,
    );
    const restore = vi.fn();
    await act(async () => holder.api!.remove({ name: "Campaign Q1", hide: () => {}, restore, commit: async () => undefined, ms: 1000 }));
    await act(async () => vi.advanceTimersByTimeAsync(2000));
    await act(async () => holder.api!.undo());
    expect(restore).not.toHaveBeenCalled();
    expect(el.ownerDocument.body.textContent).toContain("There is nothing to undo.");
  });
});

async function seriousViolations(): Promise<string[]> {
  const res = await axe.run(document.body, {
    runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] },
    rules: { "color-contrast": { enabled: false } },
    resultTypes: ["violations"],
  });
  return res.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`);
}

describe("axe-core finds no serious violation on", () => {
  const screens: Record<string, ReactElement> = {
    "the Trash": <TrashSection />,
    "the activity log": <ActivitySection />,
    "the Status section": <StatusSection />,
    "the admins' status banner": <OpsBanner onOpen={() => {}} />,
  };
  for (const [name, node] of Object.entries(screens)) {
    it(name, async () => {
      serve([]);
      document.documentElement.lang = "en";
      document.title = "aemarket";
      const { el } = await mount(<ToastProvider>{node}</ToastProvider>);
      expect(el.textContent?.length ?? 0, el.innerHTML.slice(0, 300)).toBeGreaterThan(10);
      expect(await seriousViolations()).toEqual([]);
    });
  }
});
