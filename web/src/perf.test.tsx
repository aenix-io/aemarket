import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import { requestTagged } from "./api";
import { DataTable, VIRTUAL_MIN } from "./components";
import { lightState, needsFullState } from "./shellData";
import type { Route } from "./routes";
import { COLUMNS, demoRows, ENV } from "./ui/demoData";
import { filterRows, fold, searchKey, sortRows, warmSearchKeys } from "./ui/table";

const route = (view: string, query: Record<string, string> = {}): Route => ({ view, query }) as Route;

describe("what the shell loads", () => {
  it("waits for the whole state only on the Dream 100 routes and under their panel", () => {
    expect(needsFullState(route("companies"))).toBe(true);
    expect(needsFullState(route("actions"))).toBe(true);
    expect(needsFullState(route("sequences"))).toBe(true);
    expect(needsFullState(route("crm"))).toBe(false);
    expect(needsFullState(route("campaigns"))).toBe(false);
    expect(needsFullState(route("forms"))).toBe(false);
    expect(needsFullState(route("content"))).toBe(false);
    expect(needsFullState(route("crm", { panel: "company:x" }))).toBe(true);
    expect(needsFullState(route("crm", { fb: "1" }))).toBe(true);
  });

  it("builds the light state from /api/me and the directory", () => {
    const me = { me: "tim", can_admin: true, can_write: true, pipedrive: { configured: false }, connectors: { crm: { configured: false, webhooks: false }, enrichers: [], mail: { configured: false, can_connect: false }, warmup: { configured: false }, linkedin: "manual" }, today: "2026-12-17" };
    const s = lightState(me, {
      companies: [{ id: "c1", name: "Acme", segment: "dream100" }],
      people: [
        { id: "p1", name: "Ada", company_id: "c1" },
        { id: "p2", name: "Bob", excluded: true },
      ],
    });
    expect(s.me).toBe("tim");
    expect(s.can_admin).toBe(true);
    expect(s.today.date).toBe("2026-12-17");
    expect(s.companies.map((c) => c.name)).toEqual(["Acme"]);
    expect(s.people.map((p) => p.name)).toEqual(["Ada"]);
    expect(s.excluded_people.map((p) => p.name)).toEqual(["Bob"]);
    expect(s.touches).toEqual([]);
    expect(lightState(me, null).companies).toEqual([]);
  });
});

describe("tagged reads", () => {
  it("sends the tag it holds and reads 304 as unchanged", async () => {
    const seen: (string | null)[] = [];
    const fetchImpl = vi.fn(async (_path: RequestInfo | URL, init?: RequestInit) => {
      const tag = (init?.headers as Record<string, string>)["If-None-Match"] ?? null;
      seen.push(tag);
      return tag === 'W/"a"' ? new Response(null, { status: 304 }) : new Response('{"x":1}', { status: 200, headers: { ETag: 'W/"a"' } });
    });
    const first = await requestTagged<{ x: number }>("/api/state", null, fetchImpl as unknown as typeof fetch);
    expect(first).toEqual({ data: { x: 1 }, tag: 'W/"a"' });
    expect(await requestTagged("/api/state", 'W/"a"', fetchImpl as unknown as typeof fetch)).toBeNull();
    expect(seen).toEqual([null, 'W/"a"']);
  });
});

describe("long tables", () => {
  const cols = [{ key: "name", label: "Name", render: (r: { id: string }) => r.id }];
  it("draw only the rows in view above the threshold", () => {
    const rows = Array.from({ length: 5000 }, (_, i) => ({ id: `r${i}` }));
    const html = renderToStaticMarkup(<DataTable rows={rows} columns={cols} rowKey={(r) => r.id} />);
    const drawn = html.match(/data-row=""/g)?.length ?? 0;
    expect(drawn).toBeGreaterThan(10);
    expect(drawn).toBeLessThan(100);
    expect(html).toContain('aria-rowcount="5001"');
    expect(html).toContain("sales-table-spacer");
  });
  it("draw every row of a short table", () => {
    const rows = Array.from({ length: VIRTUAL_MIN }, (_, i) => ({ id: `r${i}` }));
    const html = renderToStaticMarkup(<DataTable rows={rows} columns={cols} rowKey={(r) => r.id} />);
    expect(html.match(/data-row=""/g)?.length).toBe(VIRTUAL_MIN);
    expect(html).not.toContain("sales-table-spacer");
  });
});

describe("the CRM table search", () => {
  it("folds case and accents", () => {
    expect(fold("Ångström Café")).toBe("angstrom cafe");
  });
  it("filters the sorted rows to the same result as sorting the filtered ones", () => {
    const rows = demoRows(400);
    const sorts = [{ field: COLUMNS[0].key, dir: "desc" as const }];
    for (const q of ["", "a", "an", "zzz"]) {
      const a = filterRows(sortRows(rows, COLUMNS, sorts, ENV), COLUMNS, [], q, ENV);
      const b = sortRows(filterRows(rows, COLUMNS, [], q, ENV), COLUMNS, sorts, ENV);
      expect(a.map((r) => r.id)).toEqual(b.map((r) => r.id));
    }
  });
});

describe("warming the search keys", () => {
  it("computes every row's key in slices and can be stopped", async () => {
    vi.useFakeTimers();
    try {
      const rows = demoRows(25);
      const stop = warmSearchKeys(rows, COLUMNS, ENV, 10);
      await vi.runAllTimersAsync();
      for (const r of rows) {
        expect(searchKey(r, COLUMNS, ENV)).toBeTruthy();
      }
      stop();
      const halted = warmSearchKeys(demoRows(30), COLUMNS, ENV, 10);
      halted();
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });
});
