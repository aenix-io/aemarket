// The Content screens' rules and the editor's drawing of a text, on made-up
// articles.

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { contentHref, parseRoute, routeHref, sectionOf } from "../routes";
import { AppProviders } from "../ui";
import { displayText } from "../ui/fields";
import { FieldView } from "../ui/FieldEditor";
import { matchFilter } from "../ui/table";
import { imageUrl } from "./api";
import { ContentScreen } from "./ContentScreen";
import { Blocks } from "./Editor";
import {
  actorLabel,
  articleColumns,
  articleRow,
  blockAtLine,
  blockType,
  commentsOf,
  editorLangs,
  joinBlocks,
  paint,
  pictureMarkdown,
  pictures,
  quoteRange,
  shippedArticleViews,
  splitBlocks,
  taskWhat,
  whoHas,
} from "./model";
import type { ArticleSummary, Comment } from "./types";

const ARTICLE: ArticleSummary = {
  id: "a1",
  title: "How the cluster moved",
  project: "cozystack-articles",
  stage: "agent",
  langs: ["ru", "en"],
  hash: { ru: "1", en: "2" },
  publications: [{ destination: "habr", url: "https://habr.com/x" }],
  for: [
    { id: "p1", kind: "person", name: "Anna" },
    { id: "c1", kind: "company", name: "Acme" },
  ],
  comments: 2,
  open_comments: 1,
  task: { id: "t1", kind: "translate", status: "taken", session: "s-42", taken_by: "tim", via: "mcp" },
  updated_at: "2026-12-10T10:00:00Z",
};

describe("the Content routes", () => {
  it("reads and writes /content/<tab>/<id>", () => {
    expect(parseRoute("/content", "")).toEqual({ view: "content", content: "articles", query: {} });
    expect(parseRoute("/content/editor/a%201", "?lang=en")).toEqual({ view: "content", content: "editor", id: "a 1", query: { lang: "en" } });
    expect(parseRoute("/content/videos", "").content).toBe("videos");
    expect(parseRoute("/content/nope/x", "").content).toBe("articles");
    expect(contentHref("editor", "a 1", { lang: "en" })).toBe("/content/editor/a%201?lang=en");
    expect(routeHref({ view: "content", query: {} })).toBe("/content/articles");
    expect(sectionOf({ view: "content", content: "posts", query: {} })).toBe("content");
  });

  it("shows the tabs that are not built yet as placeholders", () => {
    const ctx = salesCtx(salesState(), { view: "content", content: "posts", query: {} });
    const html = renderToStaticMarkup(
      <AppProviders>
        <SalesProvider value={ctx}>
          <ContentScreen route={ctx.route} />
        </SalesProvider>
      </AppProviders>,
    );
    expect(html).toContain("Posts for LinkedIn");
    expect(html).toContain("not built yet");
  });
});

describe("the article list", () => {
  it("makes a row with the languages, publications, people and who has it", () => {
    const r = articleRow(ARTICLE);
    expect(r.values.langs).toEqual(["ru", "en"]);
    expect(r.values.publications).toEqual(["habr"]);
    expect(r.values.for_people).toEqual(["p1"]);
    expect(r.values.for_companies).toEqual(["c1"]);
    expect(r.values.with).toBe("Claude (s-42) for tim");
    expect(r.values.updated).toBe("2026-12-10");
    const cols = articleColumns([ARTICLE]);
    expect(cols.find((c) => c.key === "project")?.options?.map((o) => o.value)).toEqual(["cozystack-articles"]);
    expect(cols.find((c) => c.key === "publications")?.options?.[0].label).toBe("Habr");
    expect(cols.filter((c) => !c.readOnly).map((c) => c.key)).toEqual(["title"]);
  });

  it("filters by the people an article is for and links them to the CRM", () => {
    const col = articleColumns([ARTICLE]).find((c) => c.key === "for_people")!;
    const env = { today: "2026-12-17", currency: "USD", records: [{ id: "p1", name: "Anna", kind: "person" as const }], recordHref: () => "/crm/contacts/p1" };
    expect(matchFilter(col, { field: "for_people", op: "any_of", values: ["p1"] }, ["p1"], env)).toBe(true);
    expect(matchFilter(col, { field: "for_people", op: "any_of", values: ["p2"] }, ["p1"], env)).toBe(false);
    expect(displayText(col, ["p1", "p9"], env)).toBe("Anna, p9");
    const html = renderToStaticMarkup(<FieldView def={col} value={["p1"]} env={env} />);
    expect(html).toContain('href="/crm/contacts/p1"');
    expect(html).toContain("Anna");
  });

  it("ships views for the work, the ideas and the published", () => {
    const vs = shippedArticleViews();
    expect(vs.map((v) => v.name)).toEqual(["All", "In work", "Ideas", "Published"]);
    expect(vs.filter((v) => v.isDefault)).toHaveLength(1);
  });

  it("says who has an article", () => {
    expect(whoHas(undefined)).toBe("");
    expect(whoHas({ id: "t", kind: "comments", status: "queued" })).toBe("Waiting for Claude");
    expect(whoHas({ id: "t", kind: "comments", status: "taken", session: "s1", taken_by: "s1" })).toBe("Claude (s1)");
    expect(taskWhat("translate", "en")).toBe("translating into English");
    expect(taskWhat("opennet")).toBe("writing the OpenNet news item");
    expect(actorLabel("claude:s1")).toBe("Claude (s1)");
    expect(actorLabel("tim")).toBe("tim");
  });
});

describe("the editor's text", () => {
  const TEXT = "# Title\n\nFirst **bold** paragraph with `code` and a [link](https://x.example).\n\n```\nfenced\n\nstill code\n```\n\n![Diagram](img/01.png \"The plan\")\n\n- one\n- two\n";

  it("splits blocks on blank lines outside code, with their lines", () => {
    const bs = splitBlocks(TEXT);
    expect(bs.map((b) => b.line)).toEqual([1, 3, 5, 11, 13]);
    expect(bs[2].text).toBe("```\nfenced\n\nstill code\n```");
    expect(bs.map((b, i) => blockType(b.text, i))).toEqual(["h1", "p", "code", "img", "list"]);
    expect(blockAtLine(bs, 8)).toBe(2);
    expect(blockAtLine(bs, 14)).toBe(4);
    expect(joinBlocks(bs.map((b) => b.text))).toBe(TEXT);
    expect(joinBlocks(["a\n\n", "", "  ", "b"])).toBe("a\n\nb\n");
  });

  it("keeps every character and only colours the markup", () => {
    const t = splitBlocks(TEXT)[1].text;
    const segs = paint(t, "p");
    expect(segs.map((s) => s.text).join("")).toBe(t);
    expect(segs.find((s) => s.text === "**bold**")?.cls).toEqual(["em"]);
    expect(segs.find((s) => s.text === "`code`")?.cls).toEqual(["ic"]);
    expect(segs.find((s) => s.text === "https://x.example")?.cls).toEqual(["url"]);
    expect(paint("```\nx\n```", "code")).toEqual([{ text: "```\nx\n```", cls: [] }]);
  });

  it("marks the fragments comments are on", () => {
    const cs: Comment[] = [
      { id: "c1", lang: "en", quote: "bold** paragraph", text: "x", status: "open" },
      { id: "c2", lang: "en", quote: "not in the text", text: "x", status: "open" },
      { id: "c3", lang: "en", quote: "First", text: "x", status: "done" },
    ];
    const t = "First **bold** paragraph";
    const segs = paint(t, "p", commentsOf(cs, "en"));
    expect(segs.map((s) => s.text).join("")).toBe(t);
    expect(segs.filter((s) => s.comment?.id === "c1").map((s) => s.text).join("")).toBe("bold** paragraph");
    expect(segs.some((s) => s.comment?.id === "c3")).toBe(false);
    expect(quoteRange("abc", "  ")).toBeNull();
    expect(quoteRange("a b c", " b ")).toEqual([1, 4]);
  });

  it("reads pictures and writes the line of a pasted one", () => {
    expect(pictures('![A](img/01.png "Cap") ![](../img/x.gif)')).toEqual([
      { alt: "A", src: "img/01.png", title: "Cap" },
      { alt: "", src: "../img/x.gif", title: undefined },
    ]);
    expect(pictureMarkdown("The [new]\nplan", "img/02.png")).toBe("![The  new  plan](img/02.png)");
    expect(imageUrl("a1", "../img/x.png")).toBe("/api/content/articles/a1/image?name=..%2Fimg%2Fx.png");
  });

  it("orders the language tabs Russian, English, others, OpenNet", () => {
    expect(editorLangs(["en"])).toEqual(["ru", "en", "opennet"]);
    expect(editorLangs(["de", "ru", "opennet"])).toEqual(["ru", "en", "de", "opennet"]);
  });

  it("draws the text with the pictures under their line", () => {
    const html = renderToStaticMarkup(<Blocks articleId="a1" text={TEXT} comments={[]} />);
    expect(html).toContain('class="ce-blk t-h1" data-line="1"');
    expect(html).toContain('src="/api/content/articles/a1/image?name=img%2F01.png"');
    expect(html).toContain('alt="Diagram"');
    expect(html).toContain("The plan");
    expect(html.toLowerCase()).toContain('contenteditable="false"');
    // the Markdown of the picture stays on screen
    expect(html).toContain("img/01.png");
  });
});
