import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { parseRoute } from "../routes";
import { limitGroups, groupTimeline, type TimelineItem } from "../ui/timeline";
import type { FieldDef } from "../ui/types";
import { listQuery, loadAll } from "./accountsApi";
import { Committee, DealList } from "./RecordParts";
import { accountRow, CUSTOM, committee, companyColumns, contactRow, patchFor, personColumns, shippedViews, timelineItems } from "./records";
import { move, productsOf, SettingsSection, stageInputs } from "./Settings";
import type { AccountRow, CRMConfigView, ContactRow, DealView, TimelineEntry } from "./types";

// Made-up records: the lists, records and settings of the CRM's Companies,
// People and Settings tabs.
const CLIENT: FieldDef = { key: "client_status", entity: "company", label: "Client status", type: "select", options: [{ value: "active", label: "Active", color: "green" }] };
const BUDGET: FieldDef = { key: "budget", entity: "company", label: "Budget", type: "money" };

const acme: AccountRow = {
  id: "c1",
  name: "Acme",
  segment: "dream100",
  tier: 1,
  owner: "anna",
  tags: ["region:eu"],
  country: "Germany",
  fields: { client_status: "active", budget: 5000 },
  people: 3,
  alumni: 1,
  open_deals: 1,
  open_amount: 12000,
  leads: 0,
  won_deals: 0,
  won_amount: 0,
  last_activity: "2026-12-01T10:00:00Z",
};

const bob: ContactRow = { id: "p1", name: "Bob Stone", title: "CTO", company_id: "c1", company_name: "Acme", role: "decision_maker", segment: "dream100", tags: [], stage: "warming", open_deals: 1, consent: "marketing" };

describe("the record lists", () => {
  it("offer the built-in columns, then every custom field, read-only where calculated", () => {
    const cols = companyColumns([CLIENT, BUDGET], [acme], ["tim"], "USD");
    const keys = cols.map((c) => c.key);
    expect(keys.slice(0, 3)).toEqual(["name", "segment", "tier"]);
    expect(keys).toContain(CUSTOM + "client_status");
    expect(keys).toContain(CUSTOM + "budget");
    expect(cols.find((c) => c.key === "open_amount")?.readOnly).toBe(true);
    expect(cols.find((c) => c.key === "owner")?.options?.map((o) => o.value)).toEqual(expect.arrayContaining(["tim", "anna"]));
  });

  it("turn a record into a row with custom values and money in the report currency", () => {
    const row = accountRow(acme, [CLIENT, BUDGET], "EUR");
    expect(row.values.name).toBe("Acme");
    expect(row.values[CUSTOM + "client_status"]).toBe("active");
    expect(row.values[CUSTOM + "budget"]).toEqual({ amount: 5000, currency: "EUR" });
    const p = contactRow(bob, [], "EUR");
    expect(p.values.name).toBe("Bob Stone");
    expect(personColumns([], [bob], []).some((c) => c.key === "consent")).toBe(true);
  });

  it("start with the shipped views, one of them the default", () => {
    for (const e of ["company", "person"] as const) {
      const vs = shippedViews(e);
      expect(vs.filter((v) => v.isDefault)).toHaveLength(1);
      expect(new Set(vs.map((v) => v.id)).size).toBe(vs.length);
    }
    expect(shippedViews("company").map((v) => v.name)).toContain("Dream 100");
  });

  it("send an edit to the record, to its custom values, or refuse it with a reason", () => {
    expect(patchFor("company", "domain", "acme.example")).toEqual({ kind: "record", body: { domain: "acme.example" } });
    expect(patchFor("company", CUSTOM + "budget", { amount: 10, currency: "EUR" })).toEqual({ kind: "values", fields: { budget: 10 } });
    expect(patchFor("company", "tier", "2")).toEqual({ kind: "record", body: { tier: 2 } });
    expect(patchFor("company", "tier", null)).toEqual({ kind: "record", body: { tier: 0 } });
    expect(patchFor("person", "company", "c2")).toEqual({ kind: "record", body: { company_id: "c2" } });
    expect(patchFor("company", "name", "").kind).toBe("none");
    expect(patchFor("company", "segment", null).kind).toBe("none");
    expect(patchFor("person", "segment", null)).toEqual({ kind: "record", body: { segment: "" } });
    expect(patchFor("company", "open_amount", 5).kind).toBe("none");
  });

  it("ask for many values as a comma list and read every page", async () => {
    expect(listQuery({ segment: ["dream100", "integrator"], open_deal: true, q: "", limit: 10 })).toBe("?segment=dream100%2Cintegrator&open_deal=1&limit=10");
    expect(listQuery({})).toBe("");
    const pages: number[] = [];
    const all = await loadAll(async (offset, limit) => {
      pages.push(offset);
      return { total: 5, offset, limit, items: Array.from({ length: Math.min(limit, 5 - offset) }, (_, i) => offset + i) };
    }, 2);
    expect(all).toEqual([0, 1, 2, 3, 4]);
    expect(pages).toEqual([0, 2, 4]);
  });

  it("are reached under their own names too", () => {
    expect(parseRoute("/crm/companies", "")).toMatchObject({ view: "crm", crm: "accounts" });
    expect(parseRoute("/crm/people/p1", "")).toMatchObject({ view: "crm", crm: "contacts", id: "p1" });
    expect(parseRoute("/crm/settings", "?section=fields")).toMatchObject({ view: "crm", crm: "settings", query: { section: "fields" } });
  });
});

describe("the record pages", () => {
  const entries: TimelineEntry[] = [
    { kind: "note", at: "2026-12-02T10:00:00Z", note: { id: "n1", body: "Call went well\nThey want a pilot", at: "2026-12-02T10:00:00Z", by: "tim", person_ids: ["p1"], pinned: true } },
    { kind: "activity", at: "2026-12-01T09:00:00Z", activity: { id: "a1", kind: "task", subject: "Send the proposal", due: "2026-12-20", owner: "tim", deal_id: "d1", done: false } },
    { kind: "file", at: "2026-12-01T08:00:00Z", file: { id: "f1", name: "proposal.pdf", size: 2048, at: "2026-12-01T08:00:00Z", by: "tim", company_id: "c1" } },
  ] as TimelineEntry[];
  const names = { people: new Map([["p1", "Bob Stone"]]), deals: new Map([["d1", "Acme pilot"]]) };

  it("merge the timeline and tag a company's items with their people and deal", () => {
    const items = timelineItems(entries, names, true);
    expect(items.map((i) => i.id)).toEqual(["n:n1", "a:a1", "f:f1"]);
    expect(items[0]).toMatchObject({ kind: "note", title: "Call went well", body: "They want a pilot", pinned: true, tags: ["Bob Stone"] });
    expect(items[1]).toMatchObject({ kind: "task", done: false, at: "2026-12-20T09:00:00", tags: ["Acme pilot"] });
    expect(items[2]).toMatchObject({ kind: "file", href: "/api/files/f1", meta: "2 KB" });
    expect(timelineItems(entries, names, false)[0].tags).toBeUndefined();
  });

  it("show a long timeline a page at a time", () => {
    const many: TimelineItem[] = Array.from({ length: 120 }, (_, i) => ({ id: `n${i}`, kind: "note", at: `2026-11-${String((i % 28) + 1).padStart(2, "0")}T10:00:00Z`, title: `Note ${i}` }));
    const { groups, hidden } = limitGroups(groupTimeline(many, "2026-12-17"), 50);
    expect(groups.flatMap((g) => g.entries)).toHaveLength(50);
    expect(hidden).toBe(70);
  });

  it("group the buying committee by role, the deciders first", () => {
    const people = [{ name: "Zed", role: "champion" }, { name: "Amy" }, { name: "Bob", role: "decision_maker" }, { name: "Ann", role: "decision_maker" }];
    expect(committee(people).map((g) => [g.label, g.people.map((p) => p.name)])).toEqual([
      ["Decision maker", ["Ann", "Bob"]],
      ["Champion", ["Zed"]],
      ["No role yet", ["Amy"]],
    ]);
  });

  it("list the committee and the deals, closed ones folded", () => {
    const deals: DealView[] = [
      { id: "d1", title: "Acme pilot", status: "open", amount: 12000, currency: "EUR", stage_name: "Proposal", pipeline_name: "Worldwide" },
      { id: "d2", title: "Acme 2025", status: "won", amount: 5000, currency: "EUR" },
    ];
    const html = renderToStaticMarkup(
      <SalesProvider value={salesCtx()}>
        <Committee people={[bob]} empty="Nobody yet." />
        <DealList deals={deals} empty="No deals." />
      </SalesProvider>,
    );
    expect(html).toContain("Bob Stone");
    expect(html).toContain("Decision maker");
    expect(html).toContain("Acme pilot");
    expect(html).toContain("Proposal");
    expect(html).toContain("Closed (1)");
    expect(html).not.toContain("Acme 2025");
  });
});

describe("the CRM settings", () => {
  it("move a stage, check the drafts, and refuse bad numbers", () => {
    expect(move(["a", "b", "c"], 0, 2)).toEqual(["b", "c", "a"]);
    expect(move(["a", "b"], 0, 5)).toEqual(["a", "b"]);
    const ok = stageInputs([{ key: "1", id: "s1", name: " Qualified ", probability: "10", rotting_days: "", kind: "open" }]);
    expect(ok.stages).toEqual([{ id: "s1", name: "Qualified", probability: 10, rotting_days: 0, kind: "open" }]);
    expect(stageInputs([]).error).toMatch(/at least one stage/);
    expect(stageInputs([{ key: "1", name: "X", probability: "140", rotting_days: "", kind: "open" }]).error).toMatch(/0 to 100/);
    expect(stageInputs([{ key: "1", name: "", probability: "1", rotting_days: "", kind: "open" }]).error).toMatch(/needs a name/);
  });

  it("check products: a name, a price of 0 or more, a three-letter currency", () => {
    expect(productsOf([{ name: "Support", price: "1200,50", currency: "eur", billing: "monthly" }]).products).toEqual([{ name: "Support", price: 1200.5, currency: "EUR", billing: "monthly" }]);
    expect(productsOf([{ name: "X", price: "-1", currency: "", billing: "" }]).error).toMatch(/0 or more/);
    expect(productsOf([{ name: "X", price: "", currency: "EURO", billing: "" }]).error).toMatch(/three-letter/);
  });

  const cfg: CRMConfigView = {
    config: {
      pipelines: [
        {
          id: "pl1",
          name: "Platform",
          stages: [
            { id: "s1", name: "Qualified", probability: 10, kind: "open" },
            { id: "s2", name: "Won", probability: 100, kind: "won" },
          ],
        },
      ],
      fields: [CLIENT],
      layouts: [],
      lists: { lost_reasons: ["Price"], deal_types: [], sources: ["Webinar"], products: [{ name: "Support", price: 100, currency: "EUR", billing: "monthly" }] },
    },
    layouts: { company: { entity: "company", sections: [] }, person: { entity: "person", sections: [] }, deal: { entity: "deal", sections: [] } } as unknown as CRMConfigView["layouts"],
    report_currency: "EUR",
    targets: { dream100: { pipeline_id: "pl1" } },
    settings: { remind_by_mail: false, service_mailbox: "" },
    segments: ["dream100", "integrator"],
    owners: ["tim"],
    deal_counts: { pl1: { "": 3, s1: 3 } },
    field_use: { company: { client_status: 2 } },
    option_use: {},
  };

  const draw = (section: Parameters<typeof SettingsSection>[0]["section"]) =>
    renderToStaticMarkup(
      <SalesProvider value={salesCtx(salesState({ can_admin: true }), { view: "crm", crm: "settings", query: {} })}>
        <SettingsSection cfg={cfg} section={section} />
      </SalesProvider>,
    );

  it("list the pipelines with their deal counts, and refuse to delete one with deals", () => {
    const html = draw("pipelines");
    expect(html).toContain('value="Platform"');
    expect(html).toContain("2 stages · 3 deals");
    expect(html).toMatch(/<button[^>]*disabled=""[^>]*title="Move its deals or archive it instead"[^>]*>Delete<\/button>/);
  });

  it("list the custom fields with their use, and refuse to delete one that holds values", () => {
    const html = draw("fields");
    expect(html).toContain("Client status");
    expect(html).toContain('aria-label="Delete Client status" disabled=""');
  });

  it("edit the lists, the products and where each category's deals start", () => {
    const lists = draw("lists");
    expect(lists).toContain('value="Price"');
    expect(lists).toContain('value="Support"');
    const targets = draw("targets");
    expect(targets).toContain("Dream 100");
    expect(targets).toMatch(/<option value="pl1" selected="">Platform<\/option>/);
  });
});
