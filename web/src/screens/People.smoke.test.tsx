import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import type { SalesState } from "../types";
import { PEOPLE_PAGE, PeopleScreen } from "./People";

function draw(query: Route["query"], state: SalesState) {
  return renderToStaticMarkup(
    <SalesProvider value={salesCtx(state, { view: "people", query })}>
      <PeopleScreen />
    </SalesProvider>,
  );
}

/** many: the fixture with n people of one category, named so they sort in order. */
function many(n: number): SalesState {
  const s = salesState();
  const p = s.people.find((x) => !x.alumni && x.category === "dream100")!;
  const people = Array.from({ length: n }, (_, i) => ({ ...p, id: `m${i}`, name: `Person ${String(i).padStart(4, "0")}` }));
  return { ...s, people };
}

function rows(html: string): number {
  const body = html.slice(html.indexOf("<tbody>"), html.indexOf("</tbody>"));
  return (body.match(/<tr/g) ?? []).length;
}

// People shows a page of rows at a time: thousands of rows made the page slow.
describe("the People screen", () => {
  it("draws one page of rows and a pager", () => {
    const html = draw({}, many(PEOPLE_PAGE * 2 + 50));
    expect(rows(html)).toBe(PEOPLE_PAGE);
    expect(html).toContain("Person 0000");
    expect(html).not.toContain(`Person ${String(PEOPLE_PAGE).padStart(4, "0")}`);
    expect(html).toContain('aria-label="Pages"');
    expect(html).toContain("1–100 of 250 · page 1 of 3");
  });

  it("draws the page in the query, and the last one for a page past the end", () => {
    expect(rows(draw({ page: "3" }, many(250)))).toBe(50);
    expect(draw({ page: "3" }, many(250))).toContain("Person 0249");
    expect(draw({ page: "9" }, many(250))).toContain("201–250 of 250 · page 3 of 3");
  });

  it("sorts the whole result before selecting the page", () => {
    const html = draw({ sort: "name", dir: "desc", page: "2" }, many(250));
    expect(html).toContain("Person 0149");
    expect(html).toContain("Person 0050");
    expect(html).not.toContain("Person 0249");
    expect(html).not.toContain("Person 0049");
  });

  it("draws no pager for a list that fits one page", () => {
    expect(draw({}, many(20))).not.toContain('aria-label="Pages"');
  });

  it("wraps the table to fit the page", () => {
    expect(draw({}, many(3))).toContain('class="sales-table-wrap sales-table-fit"');
  });

  it("hides the excluded people until the Excluded toggle is on", () => {
    expect(draw({ cat: "dream100" }, salesState())).not.toContain("Xena Gone");
    const html = draw({ cat: "dream100", excluded: "1" }, salesState());
    expect(html).toContain("Xena Gone");
    expect(html).toContain(">Excluded</span>");
  });
});

describe("snoozed people in People", () => {
  const snoozed = (): SalesState => {
    const s = salesState();
    return { ...s, people: s.people.map((p) => (p.id === "p2" ? { ...p, snoozed_now: true, snoozed: { until: "2026-12-15", reason: "quiet_linkedin" as const, by: "leonella" } } : p)) };
  };

  it("lists snoozed people with a badge, and the Snoozed toggle keeps only them", () => {
    const all = draw({ cat: "dream100" }, snoozed());
    expect(all).toContain("Arno Diaz");
    expect(all).toContain("Anna Berg");
    expect(all).toContain(">Snoozed</span>");
    const only = draw({ cat: "dream100", snoozed: "1" }, snoozed());
    expect(only).toContain("Arno Diaz");
    expect(only).not.toContain("Anna Berg");
  });
});
