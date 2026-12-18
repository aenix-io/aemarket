import { describe, expect, it } from "vitest";

import { linkCard, nativeTokens, shownUrl } from "./native";
import { telegramMarkup } from "./Preview";

describe("nativeTokens", () => {
  it("keeps Markdown as typed and marks links, hashtags and mentions", () => {
    expect(nativeTokens("**bold** see https://example.com/a. #CloudNative @alice", "x")).toEqual([
      { kind: "text", text: "**bold** see " },
      { kind: "url", text: "https://example.com/a" },
      { kind: "text", text: ". " },
      { kind: "tag", text: "#CloudNative" },
      { kind: "text", text: " " },
      { kind: "mention", text: "@alice" },
    ]);
  });
  it("takes a Mastodon mention with its instance and leaves a number sign alone", () => {
    expect(nativeTokens("ping @bob@hachyderm.io about #1", "mastodon")).toEqual([
      { kind: "text", text: "ping " },
      { kind: "mention", text: "@bob@hachyderm.io" },
      { kind: "text", text: " about #1" },
    ]);
  });
  it("reads Cyrillic hashtags and does not link an e-mail address", () => {
    const t = nativeTokens("#Кубернетес mail me at a@b.io", "telegram");
    expect(t[0]).toEqual({ kind: "tag", text: "#Кубернетес" });
    expect(t.some((x) => x.kind === "mention")).toBe(false);
  });
});

describe("shownUrl", () => {
  it("shortens like X and keeps Telegram whole", () => {
    expect(shownUrl("https://www.example.com/a/very/long/path/to/the/article", "x")).toBe("example.com/a/very/long…");
    expect(shownUrl("https://example.com/a", "telegram")).toBe("https://example.com/a");
  });
});

describe("linkCard", () => {
  const part = { text: "Read it https://e.com/a and https://e.com/b" };
  it("takes the first link of a post without media", () => {
    expect(linkCard("x", part)).toBe("https://e.com/a");
    expect(linkCard("x", { ...part, media: [{ sha: "s", type: "image/png" }] })).toBe("");
  });
  it("follows each network's own switch", () => {
    expect(linkCard("telegram", part, { link_preview: "none" })).toBe("");
    expect(linkCard("bluesky", part)).toBe("");
    expect(linkCard("bluesky", part, { card_url: "https://e.com/c" })).toBe("https://e.com/c");
    expect(linkCard("facebook_page", { text: "no link" }, { link: "https://e.com/f" })).toBe("https://e.com/f");
    expect(linkCard("linkedin_page", part, { content: "article" })).toBe("");
  });
});

describe("telegramMarkup", () => {
  it("turns HTML and MarkdownV2 into the preview's Markdown", () => {
    expect(telegramMarkup('<b>Hi</b> <a href="https://e.com">there</a>', "HTML")).toBe("**Hi** [there](https://e.com)");
    expect(telegramMarkup("*Hi* _there_ 1\\.8", "MarkdownV2")).toBe("**Hi** *there* 1.8");
  });
});
