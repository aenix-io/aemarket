// The composer's counters and length checks: a mirror of pkg/content
// (checks_text.go, checks_run.go LengthChecks, XCost, Count). Both run the
// vectors of pkg/content/testdata/check_vectors.json, so the composer counts
// what the backend checks before publishing.

export interface CheckMedia {
  type: string;
}

export interface CheckPart {
  text: string;
  media?: CheckMedia[];
}

/** The variant fields the length checks read. */
export interface CheckVariant {
  destination: string;
  parts: CheckPart[];
  fields?: Record<string, string>;
  first_comment?: string;
}

/** The account fields the limits depend on. */
export interface CheckAccount {
  premium?: boolean;
  max_characters?: number;
}

export interface Check {
  level: "error" | "warning";
  code: string;
  message: string;
  /** 1-based part; 0 or absent: the whole variant. */
  part?: number;
}

export interface Facet {
  byteStart: number;
  byteEnd: number;
  kind: "link" | "mention" | "tag";
  value: string;
}

/** What X and Mastodon count a link as. */
export const SHORT_URL_LENGTH = 23;
/** Where LinkedIn's feed cuts a post behind "…see more". */
export const SEE_MORE_CUT = 210;

const urlSource = String.raw`https?:\/\/[^\t\n\f\r <>"]+[^\t\n\f\r <>".,;:!?)\]}'»]`;
const urlRe = () => new RegExp(urlSource, "gu");
const mentionRe = () =>
  new RegExp(String.raw`(^|[\t\n\f\r (])(@([a-zA-Z0-9_]+(?:[.\-][a-zA-Z0-9_]+)*(?:@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,})?))`, "gud");
const hashtagRe = () => new RegExp(String.raw`(^|[\t\n\f\r ])(#([\p{L}\p{N}_]*\p{L}[\p{L}\p{N}_]*))`, "gud");
const mastodonMention = /@([a-zA-Z0-9_]+)@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}/g;

const encoder = new TextEncoder();
const segmenter = new Intl.Segmenter("en", { granularity: "grapheme" });

/** utf8Length: the UTF-8 byte length of a text. */
export function utf8Length(s: string): number {
  return encoder.encode(s).length;
}

/** characters: the count in code points. */
export function characters(s: string): number {
  return [...s].length;
}

/** graphemes: user-perceived characters (Bluesky's unit). */
export function graphemes(s: string): number {
  let n = 0;
  for (const _ of segmenter.segment(s)) n++;
  return n;
}

/** urls: the links of a text. */
export function urls(s: string): string[] {
  return [...s.matchAll(urlRe())].map((m) => m[0]);
}

function xWeight(cp: number): number {
  if (cp <= 4351 || (cp >= 8192 && cp <= 8205) || (cp >= 8208 && cp <= 8223) || (cp >= 8242 && cp <= 8247)) return 1;
  return 2;
}

function isEmojiCluster(c: string): boolean {
  for (const ch of c) {
    const r = ch.codePointAt(0)!;
    if (r === 0x200d || r === 0xfe0f || (r >= 0x1f000 && r <= 0x1faff) || (r >= 0x2600 && r <= 0x27bf) || (r >= 0x1f1e6 && r <= 0x1f1ff)) return true;
  }
  return false;
}

function xPlain(s: string): number {
  let n = 0;
  for (const { segment } of segmenter.segment(s)) {
    if (isEmojiCluster(segment)) {
      n += 2;
      continue;
    }
    for (const ch of segment) n += xWeight(ch.codePointAt(0)!);
  }
  return n;
}

/** splitByURLs sums count over the text between links, each link as 23. */
function withShortURLs(s: string, count: (t: string) => number): number {
  let n = 0;
  let prev = 0;
  for (const m of s.matchAll(urlRe())) {
    n += count(s.slice(prev, m.index)) + SHORT_URL_LENGTH;
    prev = m.index! + m[0].length;
  }
  return n + count(s.slice(prev));
}

/** xLength: X's weighted length: each link 23, each emoji 2, CJK 2, the rest 1. */
export function xLength(s: string): number {
  return withShortURLs(s, xPlain);
}

/** mastodonLength: characters, each link 23, a mention by its username only. */
export function mastodonLength(s: string): number {
  return withShortURLs(s, (t) => characters(t.replace(mastodonMention, "@$1")));
}

const linkedInReserved = "\\|{}@[]()<>#*_~";
const isWordRune = (ch: string | undefined) => ch !== undefined && /[\p{L}\p{Nd}_]/u.test(ch);

/** escapeLinkedIn: backslash-escapes LinkedIn's reserved characters, keeping #hashtags. */
export function escapeLinkedIn(s: string): string {
  const rs = [...s];
  let out = "";
  rs.forEach((r, i) => {
    if (linkedInReserved.includes(r)) {
      if (r === "#" && isWordRune(rs[i + 1]) && (i === 0 || !isWordRune(rs[i - 1]))) {
        out += r;
        return;
      }
      out += "\\";
    }
    out += r;
  });
  return out;
}

/** seeMore: the part of a LinkedIn post shown before "…see more". */
export function seeMore(s: string): { shown: string; cut: boolean } {
  const lines = s.split("\n");
  let shown = s;
  let cut = false;
  if (lines.length > 3) {
    shown = lines.slice(0, 3).join("\n");
    cut = true;
  }
  const rs = [...shown];
  if (rs.length > SEE_MORE_CUT) {
    shown = rs.slice(0, SEE_MORE_CUT).join("");
    cut = true;
  }
  return { shown, cut };
}

/** blueskyFacets: links, mentions and tags with UTF-8 byte offsets. */
export function blueskyFacets(s: string): Facet[] {
  const bytes = (i: number) => utf8Length(s.slice(0, i));
  const out: Facet[] = [];
  const links: [number, number][] = [];
  for (const m of s.matchAll(urlRe())) {
    const a = m.index!;
    const b = a + m[0].length;
    links.push([a, b]);
    out.push({ byteStart: bytes(a), byteEnd: bytes(b), kind: "link", value: m[0] });
  }
  const inLink = (i: number) => links.some(([a, b]) => i >= a && i < b);
  for (const m of s.matchAll(mentionRe())) {
    const [start, end] = m.indices![2];
    const handle = m[3];
    if (inLink(start) || !handle.includes(".")) continue;
    out.push({ byteStart: bytes(start), byteEnd: bytes(end), kind: "mention", value: handle.replace(/\.$/, "") });
  }
  for (const m of s.matchAll(hashtagRe())) {
    const [start, end] = m.indices![2];
    if (inLink(start)) continue;
    out.push({ byteStart: bytes(start), byteEnd: bytes(end), kind: "tag", value: m[3] });
  }
  return out.sort((a, b) => a.byteStart - b.byteStart);
}

const field = (v: CheckVariant, k: string) => (v.fields?.[k] ?? "").trim();
const textOf = (v: CheckVariant) => v.parts.map((p) => p.text).join("\n\n");

/** xLimit: 280, or 25,000 for a Premium account. */
export function xLimit(v: CheckVariant, acct?: CheckAccount | null): number {
  return acct?.premium || field(v, "premium") === "yes" ? 25000 : 280;
}

/** mastodonLimit: the instance's max_characters, 500 by default. */
export function mastodonLimit(acct?: CheckAccount | null): number {
  return acct?.max_characters && acct.max_characters > 0 ? acct.max_characters : 500;
}

/** telegramMode: the field, else from the media. */
export function telegramMode(v: CheckVariant): string {
  const m = field(v, "mode");
  if (m) return m;
  const n = v.parts.reduce((k, p) => k + (p.media?.length ?? 0), 0);
  return n === 1 ? "photo" : n > 1 ? "album" : "message";
}

/** telegramLimit: the text limit of the message type, and what it is called. */
export function telegramLimit(v: CheckVariant): [number, string] {
  switch (telegramMode(v)) {
    case "photo":
    case "album":
      return [1024, "caption"];
    case "rich":
      return [32768, "rich message"];
  }
  return [4096, "message"];
}

/** lengthChecks: the per-part length checks in each destination's unit (LengthChecks in Go). */
export function lengthChecks(v: CheckVariant, acct?: CheckAccount | null): Check[] {
  const out: Check[] = [];
  const err = (code: string, part: number, message: string) => out.push({ level: "error", code, part, message });
  switch (v.destination) {
    case "x": {
      const limit = xLimit(v, acct);
      v.parts.forEach((p, i) => {
        const n = xLength(p.text);
        if (n > limit) err("too_long", i + 1, `Part ${i + 1} is ${n} characters as X counts them, over the limit of ${limit}: shorten it or split it.`);
      });
      const c = xLength(v.first_comment ?? "");
      if (c > limit) err("too_long", 0, `The first reply is ${c} characters as X counts them, over the limit of ${limit}.`);
      break;
    }
    case "bluesky":
      v.parts.forEach((p, i) => {
        const n = graphemes(p.text);
        if (n > 300) err("too_long", i + 1, `Part ${i + 1} is ${n} characters, over Bluesky's 300: shorten it or split it.`);
        const b = utf8Length(p.text);
        if (b > 3000) err("too_long_bytes", i + 1, `Part ${i + 1} is ${b} bytes, over Bluesky's 3,000.`);
      });
      break;
    case "mastodon": {
      const limit = mastodonLimit(acct);
      v.parts.forEach((p, i) => {
        const n = mastodonLength(p.text);
        if (n > limit) err("too_long", i + 1, `Part ${i + 1} is ${n} characters, over the instance's limit of ${limit}: shorten it or split it.`);
      });
      break;
    }
    case "linkedin_page":
    case "linkedin_profile": {
      const n = characters(textOf(v));
      if (n > 3000) err("too_long", 1, `The post is ${n} characters, over LinkedIn's 3,000: shorten it.`);
      const c = characters(v.first_comment ?? "");
      if (c > 1250) err("too_long", 0, `The first comment is ${c} characters, over LinkedIn's 1,250.`);
      break;
    }
    case "telegram": {
      const [limit, unit] = telegramLimit(v);
      const n = characters(textOf(v));
      if (n > limit) err("too_long", 1, `The ${unit} is ${n} characters, over Telegram's ${limit}: shorten it or choose a rich message.`);
      break;
    }
    case "facebook_page": {
      const n = characters(textOf(v));
      if (n > 63206) err("too_long", 1, `The post is ${n} characters, over Facebook's 63,206.`);
      break;
    }
  }
  return out;
}

/** xCost: what X charges, in USD: $0.015 a post, $0.200 a post with a link, the first reply included. */
export function xCost(v: CheckVariant): number {
  const price = (t: string) => (urls(t).length > 0 ? 20 : 1.5);
  let cents = v.parts.reduce((n, p) => n + price(p.text), 0);
  if ((v.first_comment ?? "").trim()) cents += price(v.first_comment!);
  return Math.round(cents * 10) / 1000;
}

/** count: a text in the destination's own unit, with its limit (0: none). */
export function count(destination: string, text: string, acct?: CheckAccount | null): { n: number; limit: number; unit: string } {
  switch (destination) {
    case "x":
      return { n: xLength(text), limit: acct?.premium ? 25000 : 280, unit: "weighted" };
    case "bluesky":
      return { n: graphemes(text), limit: 300, unit: "graphemes" };
    case "mastodon":
      return { n: mastodonLength(text), limit: mastodonLimit(acct), unit: "characters" };
    case "linkedin_page":
    case "linkedin_profile":
      return { n: characters(text), limit: 3000, unit: "characters" };
    case "telegram":
      return { n: characters(text), limit: 4096, unit: "characters" };
    case "facebook_page":
      return { n: characters(text), limit: 63206, unit: "characters" };
    case "youtube":
      return { n: characters(text), limit: 5000, unit: "characters" };
  }
  return { n: characters(text), limit: 0, unit: "characters" };
}

/** splitParagraphs: thread parts by blank lines or a line holding only "---" (SplitParagraphs in Go). */
export function splitParagraphs(text: string): string[] {
  const out: string[] = [];
  let cur: string[] = [];
  const flush = () => {
    const s = cur.join("\n").trim();
    if (s) out.push(s);
    cur = [];
  };
  for (const line of text.replace(/\r\n/g, "\n").split("\n")) {
    const t = line.trim();
    if (t === "" || t === "---") flush();
    else cur.push(line);
  }
  flush();
  return out;
}

// The Go names (pkg/content), for code that reads closer to the backend.
export {
  blueskyFacets as BlueskyFacets,
  characters as Characters,
  count as Count,
  escapeLinkedIn as EscapeLinkedIn,
  graphemes as Graphemes,
  lengthChecks as LengthChecks,
  mastodonLength as MastodonLength,
  seeMore as SeeMore,
  splitParagraphs as SplitParagraphs,
  urls as URLs,
  xCost as XCost,
  xLength as XLength,
};
