// @vitest-environment jsdom
//
// The merge screen and the list of possible duplicates against a stubbed
// server: the choices start at the server's defaults, a swap keeps them
// with the values, the merge sends both versions and every choice, a 409
// stops it with what changed, and Not a duplicate sends the chosen pairs.

import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { SalesProvider, type SalesCtx } from "../context";
import { salesCtx, salesState } from "../fixture";
import { parseRoute } from "../routes";
import { AppProviders } from "../ui/AppShell";
import { DuplicatesList, MergeView } from "./Merge";
import { autoFields, carryChoices, defaultChoices, mergeBody, movesText, swapChoices, type MergePreview } from "./mergeApi";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const PREVIEW: MergePreview = {
  kind: "company",
  keep: { id: "a", name: "Bechtle", version: "va", segment: "integrator", source: "apollo", tags: ["eu"] },
  other: { id: "b", name: "Bechtle BMS", version: "vb", segment: "dream100", source: "pipedrive", country: "DE", tags: ["gov"], notes: "x" },
  fields: [
    { key: "name", label: "Name", keep: "Bechtle", other: "Bechtle BMS", keep_text: "Bechtle", other_text: "Bechtle BMS", default: "keep" },
    { key: "segment", label: "Category", keep: "integrator", other: "dream100", keep_text: "integrator", other_text: "dream100", default: "other" },
    { key: "notes", label: "Notes", keep: "a", other: "b", keep_text: "a", other_text: "b", default: "both", both: true },
  ],
  result: { id: "a", name: "Bechtle", segment: "dream100", country: "DE", tags: ["eu", "gov"] },
  moves: { deals: 3, notes: 9, mail: 7, people: 1 },
  pairs: 1,
  url: "/crm/accounts/merge?keep=a&other=b",
};

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });

type Call = { method: string; url: string; body?: unknown };

function serve(calls: Call[], answer: (c: Call) => Response | undefined) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const c: Call = { method: init?.method ?? "GET", url, body: init?.body ? JSON.parse(String(init.body)) : undefined };
      calls.push(c);
      return answer(c) ?? (url.includes("/api/crm/config") ? json({ config: { pipelines: [], fields: [], layouts: [], lists: {} }, targets: {}, owners: [], report_currency: "EUR" }) : new Response("", { status: 204 }));
    }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

async function mount(node: ReactElement, ctx: SalesCtx) {
  const el = document.createElement("div");
  document.body.appendChild(el);
  const root = createRoot(el);
  await act(async () =>
    root.render(
      <AppProviders>
        <SalesProvider value={ctx}>{node}</SalesProvider>
      </AppProviders>,
    ),
  );
  await settle();
  return { el, root };
}

async function settle() {
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

const radio = (el: HTMLElement, key: string, value: string) => el.querySelector<HTMLInputElement>(`input[name="mg-${key}"][value="${value}"]`)!;
const button = (el: HTMLElement, text: string) => [...el.querySelectorAll("button")].find((b) => b.textContent?.includes(text))!;

describe("merge rules", () => {
  it("starts at the defaults, swaps with the values and carries choices to a new preview", () => {
    const d = defaultChoices(PREVIEW.fields);
    expect(d).toEqual({ name: "keep", segment: "other", notes: "both" });
    expect(swapChoices(d)).toEqual({ name: "other", segment: "keep", notes: "both" });
    // a field gone from the preview drops its choice; a new one takes its default
    const fields = [...PREVIEW.fields.slice(1), { key: "tier", label: "Tier", keep: 2, other: 1, keep_text: "2", other_text: "1", default: "other" as const }];
    expect(carryChoices(fields, { name: "other", segment: "keep", notes: "both" })).toEqual({ segment: "keep", notes: "both", tier: "other" });
    expect(mergeBody(PREVIEW, { name: "other" })).toEqual({
      kind: "company",
      keep_id: "a",
      other_id: "b",
      keep_version: "va",
      other_version: "vb",
      choices: { name: "other", segment: "other", notes: "both" },
    });
  });

  it("names what moves and what is taken without a choice", () => {
    expect(movesText(PREVIEW.moves, "Bechtle")).toBe("3 deals, 1 person, 9 notes and 7 email threads move to Bechtle.");
    expect(movesText({}, "Bechtle")).toContain("nothing else moves");
    expect(autoFields(PREVIEW).map((f) => `${f.key}:${f.how}`)).toEqual(["country:other", "tags:joined"]);
  });
});

describe("the merge screen", () => {
  it("sends both versions and the choices, then opens the survivor", async () => {
    const calls: Call[] = [];
    serve(calls, (c) => {
      if (c.url.includes("/api/crm/merge/preview")) return json(PREVIEW);
      if (c.method === "POST" && c.url.endsWith("/api/crm/merge")) return json({ id: "a", version: "v2", undo_id: "u1", moves: PREVIEW.moves });
      return undefined;
    });
    const ctx = salesCtx(salesState(), parseRoute("/crm/accounts/merge", "?keep=a&other=b"));
    const { el } = await mount(<MergeView kind="company" keep="a" other="b" onSwap={() => undefined} />, ctx);
    expect(calls.some((c) => c.url.includes("/api/crm/merge/preview?kind=company&keep=a&other=b"))).toBe(true);
    expect(radio(el, "segment", "other").checked).toBe(true);
    expect(radio(el, "notes", "both").checked).toBe(true);
    expect(el.textContent).toContain("3 deals, 1 person, 9 notes and 7 email threads move to Bechtle.");
    await act(async () => radio(el, "name", "other").click());
    await act(async () => button(el, "Merge into Bechtle").click());
    await settle();
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body).toEqual({ kind: "company", keep_id: "a", other_id: "b", keep_version: "va", other_version: "vb", choices: { name: "other", segment: "other", notes: "both" } });
    expect(ctx.navigate).toHaveBeenCalledWith("/crm/accounts/a");
  });

  it("stops on a change made meanwhile and says what changed", async () => {
    const calls: Call[] = [];
    serve(calls, (c) => {
      if (c.url.includes("/api/crm/merge/preview")) return json(PREVIEW);
      if (c.method === "POST")
        return json(
          { type: "about:blank", title: "Conflict", status: 409, code: "recordChanged", detail: "kate changed this company", by: "kate", version: "vb2", current: { ...PREVIEW.other, name: "Bechtle Gov", version: "vb2" } },
          409,
        );
      return undefined;
    });
    const ctx = salesCtx(salesState(), parseRoute("/crm/accounts/merge", "?keep=a&other=b"));
    const { el } = await mount(<MergeView kind="company" keep="a" other="b" onSwap={() => undefined} />, ctx);
    await act(async () => button(el, "Merge into Bechtle").click());
    await settle();
    const alert = el.querySelector('[role="alert"]')?.textContent ?? "";
    expect(alert).toContain("changed Bechtle BMS after this comparison was loaded: Name");
    expect(alert).toContain("Nothing was merged");
    expect(button(el, "Merge into Bechtle").disabled).toBe(true);
    expect(ctx.navigate).not.toHaveBeenCalled();
    // Reload asks for a fresh comparison and the merge can go again.
    await act(async () => button(el, "Reload the comparison").click());
    await settle();
    expect(calls.filter((c) => c.url.includes("/merge/preview")).length).toBe(2);
    expect(button(el, "Merge into Bechtle").disabled).toBe(false);
  });

  it("keeps the choices with their values when the sides swap", async () => {
    const calls: Call[] = [];
    const swapped: MergePreview = {
      ...PREVIEW,
      keep: PREVIEW.other,
      other: PREVIEW.keep,
      fields: PREVIEW.fields.map((f) => ({ ...f, keep: f.other, other: f.keep, keep_text: f.other_text, other_text: f.keep_text, default: f.default === "both" ? "both" : f.default === "keep" ? "other" : "keep" })),
    };
    serve(calls, (c) => (c.url.includes("keep=b") ? json(swapped) : c.url.includes("/merge/preview") ? json(PREVIEW) : undefined));
    const el = document.createElement("div");
    document.body.appendChild(el);
    const root = createRoot(el);
    const ctx = salesCtx(salesState(), parseRoute("/crm/accounts/merge", "?keep=a&other=b"));
    const draw = (keep: string, other: string, onSwap: () => void) =>
      act(async () =>
        root.render(
          <AppProviders>
            <SalesProvider value={ctx}>
              <MergeView kind="company" keep={keep} other={other} onSwap={onSwap} />
            </SalesProvider>
          </AppProviders>,
        ),
      );
    let swappedNow = false;
    await draw("a", "b", () => (swappedNow = true));
    await settle();
    await act(async () => radio(el, "name", "other").click()); // "Bechtle BMS"
    await act(async () => button(el, "Swap").click());
    expect(swappedNow).toBe(true);
    await draw("b", "a", () => undefined);
    await settle();
    // Bechtle BMS is now the survivor's own value: "keep".
    expect(radio(el, "name", "keep").checked).toBe(true);
    expect(radio(el, "segment", "keep").checked).toBe(true);
    expect(radio(el, "notes", "both").checked).toBe(true);
  });
});

describe("the possible duplicates", () => {
  it("marks the chosen pairs as different records", async () => {
    const calls: Call[] = [];
    const items = [
      { kind: "company", id: "b", of_id: "a", name: "Bechtle BMS", of_name: "Bechtle", reason: "domain", value: "bechtle.com", source: "pipedrive" },
      { kind: "company", id: "d", of_id: "c", name: "Leaseweb", of_name: "Leaseweb B.V.", reason: "name", value: "Leaseweb", source: "live" },
      { kind: "person", id: "p2", of_id: "p1", name: "Ann Lee", of_name: "Ann Lee", reason: "email", value: "ann@acme.com", source: "live" },
    ];
    serve(calls, (c) => {
      if (c.url.includes("/api/crm/duplicates/dismiss")) return json({ dismissed: 2 });
      if (c.url.includes("/api/crm/duplicates")) return json({ items, total: items.length });
      return undefined;
    });
    const ctx = salesCtx(salesState(), parseRoute("/crm/settings", "?section=duplicates"));
    const { el } = await mount(<DuplicatesList />, ctx);
    expect(el.textContent).toContain("Same domain: bechtle.com");
    expect(el.textContent).toContain("Pipedrive import");
    const boxes = [...el.querySelectorAll<HTMLInputElement>('.mg-dup input[type="checkbox"]')];
    expect(boxes).toHaveLength(3);
    await act(async () => boxes[0].click());
    await act(async () => boxes[2].click());
    await act(async () => button(el, "Not a duplicate").click());
    await settle();
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body).toEqual({ pairs: [{ kind: "company", id: "b", of_id: "a" }, { kind: "person", id: "p2", of_id: "p1" }] });
    await act(async () => button(el, "Merge…").click());
    expect(ctx.navigate).toHaveBeenCalledWith("/crm/accounts/merge?keep=a&other=b");
  });
});
