import { describe, expect, it } from "vitest";

import { columnsOf, columnTotals, kbdMove, kbdPick, moveCard, rotting, announce, type BoardCard, type Stage } from "./board";
import { addDays, daysBetween, formatDate, monthGrid, parseDate, relativeDate } from "./dates";
import { COLUMNS, DEAL_LAYOUT, demoRows, ENV } from "./demoData";
import { displayText, parseInput, type FieldEnv } from "./fields";
import { addField, hiddenFields, hideField, hopField, locate, moveField, moveSection, nudgeField, optionsFromText, showField, uniqueKey } from "./layout";
import { formatMoney, parseAmount } from "./money";
import { fuzzyScore, paletteReducer, PALETTE_START, rank, rankStep, remember, type Command } from "./palette";
import { aggregate, clickSort, filterRows, gridReducer, GRID_START, isDirty, parseFilters, planPaste, serializeFilters, sortRows, stateOf, csvRows, visibleRange, type Column, type Row } from "./table";
import { groupTimeline, parseTaskLine } from "./timeline";
import { fieldKey } from "./types";
import { csvFile } from "../crm/csv";

const TODAY = "2026-12-17"; // a Thursday

describe("dates", () => {
  it("reads natural input relative to today", () => {
    expect(parseDate("today", TODAY)).toBe(TODAY);
    expect(parseDate("tomorrow", TODAY)).toBe("2026-12-18");
    expect(parseDate("+2w", TODAY)).toBe("2026-12-31");
    expect(parseDate("in 3 days", TODAY)).toBe("2026-12-20");
    expect(parseDate("fri", TODAY)).toBe("2026-12-18");
    expect(parseDate("thu", TODAY)).toBe("2026-12-24");
    expect(parseDate("next month", TODAY)).toBe("2027-01-01");
    expect(parseDate("15.01", TODAY)).toBe("2027-01-15");
    expect(parseDate("2027-03-01", TODAY)).toBe("2027-03-01");
    expect(parseDate("15 Jan", TODAY)).toBe("2027-01-15");
    expect(parseDate("month", TODAY)).toBeNull();
    expect(parseDate("31.02", TODAY)).toBeNull();
  });

  it("does date arithmetic and formatting", () => {
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
    expect(daysBetween("2026-12-01", TODAY)).toBe(16);
    expect(relativeDate(addDays(TODAY, 1), TODAY)).toMatch(/tomorrow/i);
    expect(formatDate("2027-01-15", TODAY)).toContain("Jan");
    const grid = monthGrid(2026, 11);
    expect(grid.every((w) => w.length === 7)).toBe(true);
    expect(grid.flat()).toContain(TODAY);
  });
});

describe("money", () => {
  it("reads amounts with suffixes, grouping and decimal commas", () => {
    expect(parseAmount("24k")).toBe(24000);
    expect(parseAmount("1.5m")).toBe(1500000);
    expect(parseAmount("12 500,50")).toBe(12500.5);
    expect(parseAmount("1,234,567")).toBe(1234567);
    expect(parseAmount("")).toBeNull();
    expect(parseAmount("abc")).toBeNull();
  });

  it("formats the whole amount with the currency symbol in the workspace's locale", () => {
    expect(formatMoney(24000, "EUR")).toBe("€24,000");
    expect(formatMoney(24000.5, "EUR")).toBe("€24,001");
  });
});

describe("field values", () => {
  it("validates input per type with a plain reason", () => {
    expect(parseInput("number", "12", TODAY)).toEqual({ ok: true, value: 12 });
    const bad = parseInput("email", "anna@", TODAY);
    expect(bad.ok).toBe(false);
    expect(parseInput("date", "tomorrow", TODAY)).toEqual({ ok: true, value: "2026-12-18" });
    expect(parseInput("percent", "140", TODAY).ok).toBe(false);
  });

  it("shows options by their labels and records by their names", () => {
    expect(displayText(COLUMNS[2], "demo", ENV)).toBe("Demo");
    expect(displayText({ type: "company" }, "c0", ENV)).toBe("Acme GmbH");
  });

  it("derives a key like the server", () => {
    expect(fieldKey("Expected close")).toBe("expected_close");
  });
});

describe("the record table", () => {
  const rows = demoRows(60);

  it("filters with operators and searches", () => {
    const demo = filterRows(rows, COLUMNS, [{ field: "stage", op: "any_of", values: ["demo"] }], "", ENV);
    expect(demo.length).toBeGreaterThan(0);
    expect(demo.every((r) => r.values.stage === "demo")).toBe(true);
    const acme = filterRows(rows, COLUMNS, [], "acme", ENV);
    expect(acme.every((r) => String(r.values.title).toLowerCase().includes("acme"))).toBe(true);
  });

  it("sorts with empties last and cycles a header click", () => {
    const sorted = sortRows(rows, COLUMNS, [{ field: "seats", dir: "desc" }], ENV);
    const seats = sorted.map((r) => r.values.seats as number);
    expect(seats).toEqual([...seats].sort((a, b) => b - a));
    let s = clickSort([], "amount", false);
    expect(s).toEqual([{ field: "amount", dir: "asc" }]);
    s = clickSort(s, "amount", false);
    expect(s).toEqual([{ field: "amount", dir: "desc" }]);
    expect(clickSort(s, "amount", false)).toEqual([]);
  });

  it("sums a money column and counts empties", () => {
    const small: Row[] = [
      { id: "1", values: { amount: { amount: 10, currency: "EUR" } } },
      { id: "2", values: { amount: { amount: 5, currency: "EUR" } } },
      { id: "3", values: { amount: null } },
    ];
    expect(aggregate(small, COLUMNS[3], "sum")).toBe(15);
    expect(aggregate(small, COLUMNS[3], "empty")).toBe(1);
  });

  it("marks a view dirty until it is saved and round-trips filters through the URL", () => {
    const view = { id: "v", name: "V", shared: false, columns: [{ key: "title", width: 200 }], filters: [], sorts: [] };
    const work = { ...stateOf(view), sorts: [{ field: "title", dir: "asc" as const }] };
    expect(isDirty(view, stateOf(view))).toBe(false);
    expect(isDirty(view, work)).toBe(true);
    const f = [{ field: "close", op: "between" as const, values: ["2026-12-01", "2026-12-31"] }];
    expect(parseFilters(serializeFilters(f))).toEqual(f);
  });

  it("virtualises to the visible rows plus the overscan", () => {
    expect(visibleRange(0, 400, 36, 1000)).toEqual({ start: 0, end: expect.any(Number) });
    const r = visibleRange(3600, 400, 36, 1000);
    expect(r.start).toBeLessThanOrEqual(100);
    expect(r.end - r.start).toBeLessThan(40);
  });

  it("moves the cell cursor and extends the selection like Shift-click", () => {
    let g = gridReducer(GRID_START, { type: "move", dr: 1, dc: 5, rows: 3, cols: 4 });
    expect([g.row, g.col]).toEqual([1, 3]);
    g = gridReducer(g, { type: "toggle", id: "a", index: 0 });
    g = gridReducer(g, { type: "extend", ids: ["a", "b", "c"], to: 2 });
    expect(g.selected).toEqual(["a", "b", "c"]);
    expect(gridReducer(g, { type: "clear" }).selected).toEqual([]);
  });

  it("plans a paste by column types and reports bad cells", () => {
    const two = rows.slice(0, 2);
    const col = COLUMNS.findIndex((c) => c.key === "seats");
    const plan = planPaste("12\nmany", two, COLUMNS, 0, col, ENV);
    expect(plan.changes).toEqual([{ rowId: two[0].id, key: "seats", value: 12 }]);
    expect(plan.errors[0]).toMatchObject({ rowId: two[1].id, key: "seats" });
  });
});

describe("the pipeline board", () => {
  const stages: Stage[] = [
    { id: "a", label: "A", probability: 50, rottingDays: 10 },
    { id: "b", label: "B", probability: 100 },
  ];
  const cards: BoardCard[] = [
    { id: "1", stage: "a", title: "One", amount: { amount: 100, currency: "EUR" }, daysInStage: 3 },
    { id: "2", stage: "a", title: "Two", amount: { amount: 50, currency: "USD" }, daysInStage: 15 },
    { id: "3", stage: "b", title: "Three", daysInStage: 40 },
  ];

  it("totals count, sum and weighted sum in the report currency", () => {
    expect(columnTotals(cards, stages[0], (c) => (c === "USD" ? 2 : 1))).toEqual({ count: 2, sum: 200, weighted: 100 });
  });

  it("marks deals that sit too long in a stage", () => {
    expect(rotting(cards[0], stages[0])).toBe("none");
    expect(rotting(cards[1], stages[0])).toBe("late");
    expect(rotting({ ...cards[1], daysInStage: 25 }, stages[0])).toBe("forgotten");
    expect(rotting(cards[2], stages[1])).toBe("none");
  });

  it("moves a card to another column at a slot", () => {
    const moved = moveCard(cards, "1", "b", 0);
    expect(columnsOf(moved, stages)).toEqual({ a: ["2"], b: ["1", "3"] });
  });

  it("moves a picked card with the arrow keys and announces it", () => {
    let d = kbdPick("1", 0, 0);
    d = kbdMove(d, "ArrowRight", [1, 1]);
    expect([d.col, d.index]).toEqual([1, 0]);
    d = kbdMove(d, "ArrowDown", [1, 1]);
    expect(d.index).toBe(1);
    expect(announce("One", "B", 1, 2, "moved")).toContain("One");
  });
});

describe("record layout", () => {
  it("moves, nudges and hops fields between sections", () => {
    let l = moveField(DEAL_LAYOUT, "nda", 0, 0);
    expect(locate(l, "nda")).toEqual({ section: 0, index: 0 });
    l = nudgeField(l, "nda", 1);
    expect(locate(l, "nda")).toEqual({ section: 0, index: 1 });
    l = hopField(l, "nda", 1);
    expect(locate(l, "nda")?.section).toBe(1);
    const sec = moveSection(DEAL_LAYOUT, 2, 0);
    expect(sec.sections[0].title).toBe("PoC");
  });

  it("hides and shows fields", () => {
    const l = hideField(DEAL_LAYOUT, "website");
    expect(hiddenFields(l)).toContain("website");
    expect(locate(l, "website")).toBeNull();
    expect(locate(showField(l, "website"), "website")).not.toBeNull();
  });

  it("adds a field by its name with a unique key and pasted options", () => {
    expect(uniqueKey("Deal type", ["deal_type"])).toBe("deal_type_2");
    const opts = optionsFromText("Small\nLarge\nsmall\n");
    expect(opts.map((o) => o.label)).toEqual(["Small", "Large"]);
    const { layout, def } = addField(DEAL_LAYOUT, [], "deal", { label: "Deal size", type: "select", options: opts, section: 1, index: 0 });
    expect(def).toMatchObject({ key: "deal_size", type: "select" });
    expect(layout.sections[1].fields[0]).toBe("deal_size");
  });
});

describe("timeline", () => {
  it("collapses bursts of changes and keeps open tasks at the top", () => {
    const groups = groupTimeline(
      [
        { id: "c1", kind: "change", at: "2026-12-16T14:00:00Z", title: "Amount" },
        { id: "c2", kind: "change", at: "2026-12-16T14:01:00Z", title: "Close" },
        { id: "c3", kind: "change", at: "2026-12-16T14:02:00Z", title: "Labels" },
        { id: "n", kind: "note", at: "2026-12-15T09:00:00Z", title: "Note" },
        { id: "t", kind: "task", at: "2026-12-18T09:00:00Z", title: "Call" },
      ],
      TODAY,
    );
    const entries = groups.flatMap((g) => g.entries);
    expect(entries.some((e) => e.type === "burst" && e.items.length === 3)).toBe(true);
    expect(groups[0].entries[0]).toMatchObject({ type: "item", item: { id: "t" } });
  });

  it("reads the date, time and type from a task line", () => {
    const t = parseTaskLine("call Anna tomorrow 3pm", TODAY);
    expect(t).toMatchObject({ due: "2026-12-18", time: "15:00", kind: "call" });
    expect(t.subject).toContain("Anna");
  });
});

describe("command palette ranking", () => {
  const cmds: Command[] = [
    { id: "nav:deals", label: "CRM › Deals", kind: "nav" },
    { id: "company:1", label: "Acme GmbH", kind: "company" },
    { id: "person:1", label: "Anna Schmidt", kind: "person" },
    { id: "new", label: "New deal" },
    { id: "ctx", label: "Move to stage…", context: true },
  ];

  it("scores prefix and word starts above scattered letters", () => {
    expect(fuzzyScore("acm", "Acme GmbH")).not.toBeNull();
    expect(fuzzyScore("zz", "Acme GmbH")).toBeNull();
    expect(fuzzyScore("ac", "Acme")! > fuzzyScore("ac", "Black")!).toBe(true);
  });

  it("lists context first, then recent, then actions for an empty query", () => {
    const r = rank(cmds, "", ["company:1"]);
    expect(r.map((g) => g.group)).toEqual(["Context", "Recent", "Actions"]);
  });

  it("narrows to a kind by prefix", () => {
    const r = rank(cmds, "@an", []);
    expect(r.flatMap((g) => g.items).map((c) => c.id)).toEqual(["person:1"]);
  });

  it("enters a nested step and goes back with the old query", () => {
    let s = paletteReducer(PALETTE_START, { type: "type", query: "move" });
    s = paletteReducer(s, { type: "enter", cmd: cmds[4], items: [{ id: "a", label: "Demo" }] });
    expect(s.query).toBe("");
    expect(rankStep("Stage", s.stack[0].items, "dem")[0].items[0].id).toBe("a");
    s = paletteReducer(s, { type: "back" });
    expect(s).toMatchObject({ query: "move", stack: [] });
    expect(remember(["a", "b"], "b")).toEqual(["b", "a"]);
  });
});

describe("CSV export (R9-7)", () => {
  const cols: Column[] = [
    { key: "name", label: "Name", type: "text" },
    { key: "amount", label: "Revenue", type: "money" },
    { key: "n", label: "Employees", type: "number" },
    { key: "d", label: "Created", type: "date" },
  ];
  const rows: Row[] = [
    { id: "1", values: { name: "АльфаБанк; Jülich \"Research\"", amount: { amount: 157800.5, currency: "EUR" }, n: 1600, d: "2026-12-11" } },
    { id: "2", values: { name: "Plain", amount: null, n: null, d: null } },
  ];
  const env = { today: TODAY, currency: "USD", records: [] } as unknown as FieldEnv;

  it("starts with a byte order mark and writes numbers as numbers", () => {
    const csv = csvFile(csvRows(rows, cols, env), { separator: "," });
    expect(csv.startsWith("\ufeff")).toBe(true);
    expect(csv).toBe('\ufeffName,Revenue,"Revenue, currency",Employees,Created\r\n"АльфаБанк; Jülich ""Research""",157800.5,EUR,1600,2026-12-11\r\nPlain,,,,\r\n');
  });

  it("uses a decimal comma with semicolons", () => {
    const csv = csvFile(csvRows(rows, cols, env), { separator: ";" });
    expect(csv.split("\r\n")[1]).toBe('"АльфаБанк; Jülich ""Research""";157800,5;EUR;1600;2026-12-11');
    expect(csv.split("\r\n")[0]).toBe("\ufeffName;Revenue;Revenue, currency;Employees;Created");
  });
});
