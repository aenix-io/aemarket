import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { HelpLegend, HelpTip, TIP_CLOSED, helpParagraphs, helpText, placeTip, tipReducer, type TipEvent, type TipState } from "./HelpTip";

const TABLE = { "a.b": "First paragraph.\n\nSecond one.", "a.empty": "", "a.blank": "  \n " };

function run(events: TipEvent[], from: TipState = TIP_CLOSED): TipState {
  return events.reduce(tipReducer, from);
}

describe("helpText", () => {
  it("returns the trimmed text of a key", () => {
    expect(helpText("a.b", TABLE)).toBe("First paragraph.\n\nSecond one.");
  });

  it("returns nothing for a missing, empty or blank key", () => {
    expect(helpText("a.missing", TABLE)).toBe("");
    expect(helpText("a.empty", TABLE)).toBe("");
    expect(helpText("a.blank", TABLE)).toBe("");
  });
});

describe("helpParagraphs", () => {
  it("splits on blank lines and drops empty paragraphs", () => {
    expect(helpParagraphs("One\nstill one\n\nTwo\n \n\nThree")).toEqual(["One\nstill one", "Two", "Three"]);
    expect(helpParagraphs("")).toEqual([]);
  });
});

describe("tipReducer", () => {
  it("opens on hover and closes when the pointer leaves", () => {
    expect(run(["enter"])).toEqual({ open: true, pinned: false });
    expect(run(["enter", "leave"])).toEqual(TIP_CLOSED);
  });

  it("opens on focus and closes on blur", () => {
    expect(run(["focus"])).toEqual({ open: true, pinned: false });
    expect(run(["focus", "blur"])).toEqual(TIP_CLOSED);
  });

  it("pins on click and stays open when the pointer leaves or focus moves", () => {
    expect(run(["click"])).toEqual({ open: true, pinned: true });
    expect(run(["enter", "click", "leave", "blur"])).toEqual({ open: true, pinned: true });
  });

  it("toggles off on a second click", () => {
    expect(run(["click", "click"])).toEqual(TIP_CLOSED);
    expect(run(["focus", "click", "click"])).toEqual(TIP_CLOSED);
  });

  it("closes on Escape and on a click elsewhere, pinned or not", () => {
    expect(run(["click", "escape"])).toEqual(TIP_CLOSED);
    expect(run(["click", "outside"])).toEqual(TIP_CLOSED);
    expect(run(["enter", "escape"])).toEqual(TIP_CLOSED);
  });
});

describe("placeTip", () => {
  const view = { w: 1000, h: 800 };
  const size = { w: 300, h: 100 };

  it("puts the popover below the mark, centred on it", () => {
    const at = placeTip({ left: 490, top: 100, right: 504, bottom: 114 }, size, view);
    expect(at).toEqual({ left: 347, top: 122, above: false });
  });

  it("puts it above when it does not fit below", () => {
    const at = placeTip({ left: 490, top: 740, right: 504, bottom: 754 }, size, view);
    expect(at.above).toBe(true);
    expect(at.top).toBe(740 - 8 - 100);
  });

  it("keeps it inside the viewport at the edges", () => {
    expect(placeTip({ left: 2, top: 100, right: 16, bottom: 114 }, size, view).left).toBe(8);
    expect(placeTip({ left: 990, top: 100, right: 1004, bottom: 114 }, size, view).left).toBe(1000 - 300 - 8);
  });

  it("never goes above the top edge in a short viewport", () => {
    const at = placeTip({ left: 100, top: 40, right: 114, bottom: 54 }, { w: 300, h: 400 }, { w: 1000, h: 300 });
    expect(at.top).toBeGreaterThanOrEqual(8);
  });
});

describe("HelpLegend", () => {
  it("names only the parts with text, and draws nothing without any", () => {
    const html = renderToStaticMarkup(
      <HelpLegend
        table={TABLE}
        items={[
          { id: "a.b", label: "Person" },
          { id: "a.empty", label: "Tender" },
        ]}
      />,
    );
    expect(html).toContain("Person");
    expect(html).not.toContain("Tender");
    expect(renderToStaticMarkup(<HelpLegend table={TABLE} items={[{ id: "a.empty", label: "Tender" }]} />)).toBe("");
  });
});

describe("HelpTip", () => {
  it("shows the English text of a key by default", () => {
    const html = renderToStaticMarkup(<HelpTip id="nav.help" />);
    expect(html).toContain(">The full guide to aemarket.</span>");
    expect(helpText("company.push")).toContain("in the CRM");
    expect(helpText("nav.actions")).not.toMatch(/[\u0400-\u04FF]/);
  });

  it("draws nothing for a key without text", () => {
    expect(renderToStaticMarkup(<HelpTip id="a.empty" table={TABLE} />)).toBe("");
    expect(renderToStaticMarkup(<HelpTip id="a.missing" table={TABLE} />)).toBe("");
  });

  it("draws a focusable mark named Help and described by the text, closed", () => {
    const html = renderToStaticMarkup(<HelpTip id="a.b" table={TABLE} />);
    expect(html).toContain('role="button"');
    expect(html).toContain('tabindex="0"');
    expect(html).toContain('aria-label="Help"');
    expect(html).not.toContain('aria-label="First paragraph');
    const desc = /aria-describedby="([^"]+)"/.exec(html)?.[1];
    expect(desc).toBeTruthy();
    expect(html).toContain(`<span id="${desc}" hidden="">First paragraph. Second one.</span>`);
    expect(html).toContain('aria-expanded="false"');
    expect(html).toContain('data-help="a.b"');
    expect(html).not.toContain('role="tooltip"');
  });
});
