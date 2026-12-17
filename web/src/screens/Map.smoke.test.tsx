import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import { MapScreen } from "./Map";

function draw(query: Route["query"] = {}, state = salesState()) {
  return renderToStaticMarkup(
    <SalesProvider value={salesCtx(state, { view: "map", query })}>
      <MapScreen />
    </SalesProvider>,
  );
}

// The map is a plane: our relationship across, their public interest up.
// One category at a time; colour for stage, a ring for what is wanted — and
// the words for both in every node's label, so colour never carries alone.
describe("the Map screen", () => {
  it("draws the plane with its axes, ticks and the four quadrant guides", () => {
    const html = draw();
    expect(html).toContain("Our relationship →");
    expect(html).toContain("Their public interest →");
    for (const q of ["Hot, we are not there yet", "Hot and engaged", "Engaged, quiet market"]) {
      expect(html).toContain(q);
    }
    // A guide gives way to a node that sits on it (Gamma Hosting is cold and quiet).
    expect(html).not.toContain(">Not yet<");
    expect(draw({ attn: "push" })).toContain(">Not yet<");
    expect(html).toContain(">75</text>");
  });

  it("opens on Dream 100: its companies as bubbles, attention first in the Tab order, never a parked one", () => {
    const html = draw();
    const delta = html.indexOf("Delta Compute:");
    const acme = html.indexOf("Acme Cloud:");
    const gamma = html.indexOf("Gamma Hosting:");
    expect(delta).toBeGreaterThan(-1);
    expect(delta).toBeLessThan(acme);
    expect(acme).toBeLessThan(gamma);
    expect(html).not.toContain("Beta Systems:");
    expect(html).not.toContain("Parked Co");
  });

  it("says stage, both scores, what is wanted and coverage in each node's label", () => {
    expect(draw()).toContain(
      'aria-label="Acme Cloud: Warming; our relationship 45, their interest 62; news to act on; 1 of 4 people engaged"',
    );
  });

  it("draws the coverage arc and the attention ring", () => {
    const html = draw();
    expect(html).toContain("sales-map-arc");
    expect(html).toContain("sales-attn-company-push");
  });

  it("keeps people out until zoomed in", () => {
    expect(draw()).not.toContain("sales-mapdot ");
    expect(draw()).toContain("zoom in for people");
  });

  it("draws the people of a person-centred category as nodes of their own", () => {
    const html = draw({ cat: "science" });
    expect(html).toContain("Ada Lindqvist, Uppsala Institute: Connected");
    expect(html).toContain("sales-mapn-person");
    expect(html).not.toContain("Acme Cloud:");
  });

  it("filters by attention", () => {
    const html = draw({ attn: "push" });
    expect(html).toContain("Delta Compute:");
    expect(html).not.toContain("Acme Cloud:");
    expect(html).toContain("1 needs attention");
  });

  it("has the zoom buttons, the overview inset and a legend", () => {
    const html = draw();
    expect(html).toContain('aria-label="Zoom in (+)"');
    expect(html).toContain('aria-label="Fit everything (0)"');
    expect(html).toContain("sales-map-inset-view");
    expect(html).toContain("arc: people engaged of the target");
    expect(html).toContain("warm up more people here");
  });
});

