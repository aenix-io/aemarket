import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { HELP_PAGE, type HelpSection } from "../help";
import { HelpScreen, writtenSections } from "./Help";

function draw(sections?: readonly HelpSection[]) {
  return renderToStaticMarkup(
    <SalesProvider value={salesCtx(salesState(), { view: "help", query: {} })}>
      <HelpScreen sections={sections} />
    </SalesProvider>,
  );
}

const WRITTEN: HelpSection[] = [
  { id: "workflow", title: "A day of work", body: "Open Actions first.\n\nThen the map." },
  { id: "map", title: "", body: "" },
  { id: "scores", title: "Scores", body: "Two numbers." },
];

describe("writtenSections", () => {
  it("leaves out the sections with neither a title nor a body", () => {
    expect(writtenSections(WRITTEN).map((s) => s.id)).toEqual(["workflow", "scores"]);
    expect(writtenSections([{ id: "x", title: "  ", body: "\n" }])).toEqual([]);
  });
});

describe("the Help page", () => {
  it("has a section skeleton with unique ids, among them the four ideas", () => {
    const ids = HELP_PAGE.map((s) => s.id);
    expect(new Set(ids).size).toBe(ids.length);
    for (const id of ["workflow", "scores", "urgency", "sources", "actions", "map", "signals", "company", "person"]) {
      expect(ids).toContain(id);
    }
  });

  it("says the guide is not written while every section is empty", () => {
    const html = draw(HELP_PAGE.map((s) => ({ ...s, title: "", body: "" })));
    expect(html).toContain("The guide is not written yet.");
    expect(html).not.toContain("<h2");
  });

  it("draws the contents, the titles as headings and the bodies as paragraphs", () => {
    const html = draw(WRITTEN);
    expect(html).toContain('<a href="#help-workflow">A day of work</a>');
    expect(html).toContain('<a href="#help-scores">Scores</a>');
    expect(html).toContain('id="help-workflow"');
    expect(html).toContain('<h2 class="sales-h2">A day of work</h2>');
    expect(html).toContain("<p>Open Actions first.</p><p>Then the map.</p>");
    expect(html).not.toContain("help-map");
  });

  it("draws the English guide by default, the CRM sections among the rest", () => {
    const html = draw();
    expect(html).toContain('<a href="#help-workflow">A working day in Dream 100</a>');
    expect(html).toContain('<h2 class="sales-h2">CRM: Deals</h2>');
    expect(html).toContain('id="help-k8s-blog"');
    expect(html).not.toMatch(/[\u0400-\u04FF]/);
  });
});
