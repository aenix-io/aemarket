import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";

import { Markdown } from "./Markdown";

const html = (t: string) => renderToStaticMarkup(<Markdown text={t} />);

describe("notes in Markdown (R9-14)", () => {
  it("renders bold, italic, code, links and lists", () => {
    expect(html("**Carahsoft — звонок 7.12.2026**")).toContain("<strong>Carahsoft — звонок 7.12.2026</strong>");
    expect(html("**Name** Anna *quick* `x`")).toBe('<span class="ui-md-p"><strong>Name</strong> Anna <em>quick</em> <code>x</code></span>');
    expect(html("- one\n- two")).toBe("<ul><li>one</li><li>two</li></ul>");
    expect(html("[site](https://example.com)")).toContain('href="https://example.com"');
  });

  it("never passes HTML or unsafe links through", () => {
    expect(html("<img src=x onerror=alert(1)>")).toContain("&lt;img");
    expect(html("[x](javascript:alert(1))")).not.toContain("href");
  });
});
