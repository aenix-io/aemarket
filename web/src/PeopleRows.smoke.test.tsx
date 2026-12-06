import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "./context";
import { salesCtx, salesState } from "./fixture";
import { PeopleRows } from "./PeopleRows";

describe("shared Today and company people rows", () => {
  it("keeps full names and job titles on the truncating cells", () => {
    const state = salesState();
    const person = { ...state.people[0], name: "Alexandra Catherine Montgomery", title: "Senior Director of Infrastructure and Platform Engineering" };
    const html = renderToStaticMarkup(
      <SalesProvider value={salesCtx(state)}>
        <PeopleRows people={[person]} showRole help="company.people" />
      </SalesProvider>,
    );
    expect(html).toContain(`<td title="${person.name}" data-truncate="" class="sales-col-name">`);
    expect(html).toContain(`<td title="${person.title}" data-truncate="" class="sales-col-title sales-ellipsis">`);
    expect(html).toContain('title="Title" data-truncate=""');
  });
});
