// How the social networks show a post's text: as typed, with no Markdown,
// and with the addresses, hashtags and mentions turned into links. The
// previews draw a post from these tokens, so what the owner sees is what
// the network will show, not a rendered article.

import type { Destination, Part } from "./types";

export type NativeToken = { kind: "text" | "url" | "tag" | "mention"; text: string };

const TOKEN = /(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]}'»])|(^|[^\p{L}\p{N}_&/])(#[\p{L}\p{N}_]*\p{L}[\p{L}\p{N}_]*)|(^|[^\p{L}\p{N}_/])(@[A-Za-z0-9_.]+(?:@[A-Za-z0-9.-]+\.[A-Za-z]{2,})?)/gu;

/** nativeTokens: one line of a post as the network shows it. Pure. */
export function nativeTokens(line: string, d: Destination): NativeToken[] {
  const out: NativeToken[] = [];
  const push = (kind: NativeToken["kind"], text: string) => {
    if (!text) {
      return;
    }
    const last = out[out.length - 1];
    if (kind === "text" && last?.kind === "text") {
      last.text += text;
    } else {
      out.push({ kind, text });
    }
  };
  let at = 0;
  TOKEN.lastIndex = 0;
  for (let m = TOKEN.exec(line); m; m = TOKEN.exec(line)) {
    push("text", line.slice(at, m.index));
    if (m[1]) {
      push("url", m[1]);
    } else if (m[3]) {
      push("text", m[2]);
      push("tag", m[3]);
    } else {
      push("text", m[4]);
      // Telegram and Facebook do not link a bare @name inside a post.
      push(d === "facebook_page" ? "text" : "mention", m[5]);
    }
    at = m.index + m[0].length;
  }
  push("text", line.slice(at));
  return out;
}

/** shownUrl: an address as the networks shorten it in the text: without
 *  the scheme and cut after 23 characters of the rest, as X and Mastodon
 *  do. Pure. */
export function shownUrl(u: string, d: Destination): string {
  if (d === "telegram" || d === "facebook_page") {
    return u;
  }
  const s = u.replace(/^https?:\/\/(www\.)?/, "");
  return s.length > 23 ? `${s.slice(0, 23)}…` : s;
}

/** linkCard: the address a network draws as a link card under the post,
 *  or "" when it draws none: X, Mastodon and LinkedIn take the first link
 *  of a post without media, Telegram the first link unless its preview is
 *  off, Bluesky only the card set in its fields, Facebook its link field.
 *  Pure. */
export function linkCard(d: Destination, part: Pick<Part, "text" | "media">, fields?: Record<string, string>): string {
  const first = /https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]}'»]/.exec(part.text)?.[0] ?? "";
  switch (d) {
    case "x":
    case "mastodon":
      return part.media?.length ? "" : first;
    case "linkedin_page":
    case "linkedin_profile":
      return part.media?.length || fields?.content === "article" ? "" : first;
    case "telegram":
      return fields?.link_preview === "none" || fields?.mode === "photo" || fields?.mode === "album" ? "" : first;
    case "bluesky":
      return fields?.card_url ?? "";
    case "facebook_page":
      return part.media?.length ? "" : (fields?.link || first);
  }
  return "";
}

/** hostOf: the host of an address, or the address itself. Pure. */
export function hostOf(u: string | undefined): string {
  if (!u) {
    return "";
  }
  try {
    return new URL(u).host.replace(/^www\./, "");
  } catch {
    return u;
  }
}
