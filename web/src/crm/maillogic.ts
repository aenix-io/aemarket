// The Mail screen's rules (crm-ux.md 7.3, 7.4): a message body as a
// document for a sandboxed frame, quoted history folded, which messages
// open, addresses and the reply's recipients. Pure.

import type { MailboxSync, MailboxView, ThreadDetail, ThreadMessage } from "./mailApi";

/** firstReadText: how far a mailbox's first read is. */
export function firstReadText(b: NonNullable<MailboxSync["backfill"]>): string {
  return `Reading earlier mail: ${b.done.toLocaleString("en-US")} of ${b.total.toLocaleString("en-US")} messages`;
}

/** syncedText: what a sync without errors did. */
export function syncedText(boxes: MailboxView[]): string {
  return boxes.some((m) => m.mine && m.sync.backfill) ? "Earlier mail is still being read. It goes on in the background." : "Mail is up to date.";
}

/** escapeHTML: text safe inside HTML. */
export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] ?? c);
}

/** textToHTML: a plain-text body as HTML: paragraphs, line breaks and
 *  links; lines starting with ">" grouped as a quote. */
export function textToHTML(text: string): string {
  const out: string[] = [];
  let quote: string[] = [];
  const flush = () => {
    if (quote.length) {
      out.push(`<blockquote type="cite">${quote.join("<br>")}</blockquote>`);
      quote = [];
    }
  };
  for (const line of text.replace(/\r\n/g, "\n").split("\n")) {
    const m = /^\s*>\s?(.*)$/.exec(line);
    if (m) {
      quote.push(linkify(escapeHTML(m[1])));
      continue;
    }
    flush();
    out.push(line.trim() ? linkify(escapeHTML(line)) : "");
  }
  flush();
  return `<div style="white-space:pre-wrap">${out.join("\n")}</div>`;
}

function linkify(s: string): string {
  return s.replace(/\bhttps?:\/\/[^\s<>"]+/g, (u) => `<a href="${u}">${u}</a>`);
}

/** QUOTE_SELECTORS: where mail clients put the quoted history. */
const QUOTE_RE = /class\s*=\s*"[^"]*\b(gmail_quote|yahoo_quoted|moz-cite-prefix)\b|<blockquote\b[^>]*type\s*=\s*"?cite|divRplyFwdMsg|id\s*=\s*"?(appendonsend|reply-intro)/i;

/** hasQuote: whether a body carries quoted history to fold. */
export function hasQuote(html: string): boolean {
  return QUOTE_RE.test(html);
}

const FOLD_CSS =
  ".gmail_quote,.yahoo_quoted,blockquote[type=cite],.moz-cite-prefix,#divRplyFwdMsg,#divRplyFwdMsg~*,#appendonsend,#appendonsend~*{display:none!important}";

/** bodyDoc: a message body as the document of a sandboxed frame without
 *  scripts: a white sheet in both themes, links in a new tab, remote
 *  images blocked by CSP until showImages, quoted history folded until
 *  showQuote. The HTML is the server's sanitized copy. */
export function bodyDoc(m: Pick<ThreadMessage, "body_html" | "body_text">, opts: { showImages: boolean; showQuote: boolean }): string {
  const raw = m.body_html?.trim() ? m.body_html : textToHTML(m.body_text ?? "");
  // The policy blocks remote images anyway; renaming their src keeps the
  // frame from asking for them at all, so the console stays clean.
  const body = opts.showImages ? raw : raw.replace(/(<img\b[^>]*?\s)(src|srcset)(\s*=\s*["']?\s*https?:)/gi, "$1data-blocked-$2$3");
  const img = opts.showImages ? "img-src 'self' https: data:" : "img-src 'self' data:";
  const csp = `default-src 'none'; ${img}; style-src 'unsafe-inline'; font-src 'none'`;
  return [
    "<!DOCTYPE html><html><head><meta charset=\"utf-8\">",
    `<meta http-equiv="Content-Security-Policy" content="${csp}">`,
    '<base target="_blank">',
    "<style>html{color-scheme:light;background:#fff}body{margin:0;padding:4px 2px;color:#1a1d23;font:14px/21px Lato,-apple-system,'Segoe UI',sans-serif;word-wrap:break-word;overflow-wrap:anywhere}img{max-width:100%;height:auto}table{max-width:100%}pre{white-space:pre-wrap}blockquote{margin:0 0 0 8px;padding-left:12px;border-left:2px solid #dde1e7;color:#5b6270}",
    opts.showQuote ? "" : FOLD_CSS,
    "</style></head><body>",
    body,
    "</body></html>",
  ].join("");
}

/** hasRemoteImages: whether a body loads images from outside, so the
 *  pane offers "Show images". */
export function hasRemoteImages(html: string | undefined): boolean {
  return !!html && /<img\b[^>]*\bsrc\s*=\s*"?https?:/i.test(html);
}

/** openByDefault: which messages of a thread open by default: the last
 *  two, the Gmail convention. */
export function openByDefault(n: number): Set<number> {
  return new Set([n - 1, n - 2].filter((i) => i >= 0));
}

/** addressOf: the bare address of "Anna <anna@acme.com>". */
export function addressOf(s: string): string {
  const m = /<([^>]+)>/.exec(s);
  return (m ? m[1] : s).trim().toLowerCase();
}

/** nameOf: the display name of "Anna Schmidt <anna@acme.com>", else the address. */
export function nameOf(s: string): string {
  const m = /^\s*"?([^"<]+?)"?\s*<[^>]+>\s*$/.exec(s);
  return m ? m[1].trim() : s.trim();
}

/** replyRecipients: who a reply goes to: the last message's sender when
 *  it came from them, else the people we wrote to; "all" adds everyone
 *  else on the last message except our own addresses. */
export function replyRecipients(t: Pick<ThreadDetail, "messages">, own: readonly string[], all: boolean): { to: string[]; cc: string[] } {
  const mine = new Set(own.map((a) => a.toLowerCase()));
  const last = t.messages[t.messages.length - 1];
  if (!last) {
    return { to: [], cc: [] };
  }
  const from = addressOf(last.from);
  const fromUs = mine.has(from) || !!last.sent;
  const uniq = (xs: string[]) => [...new Set(xs.map(addressOf))].filter((a) => a && !mine.has(a));
  const to = fromUs ? uniq(last.to ?? []) : uniq([last.from]);
  if (!all) {
    return { to, cc: [] };
  }
  const cc = uniq([...(fromUs ? [] : last.to ?? []), ...(last.cc ?? [])]).filter((a) => !to.includes(a));
  return { to, cc };
}

/** replySubject: "Re: " once. */
export function replySubject(subject: string): string {
  return /^\s*re:/i.test(subject) ? subject : `Re: ${subject}`;
}

/** splitAddresses: a typed list of addresses ("a@x.io, b@y.io; c@z.io"). */
export function splitAddresses(s: string): string[] {
  return s
    .split(/[,;\s]+/)
    .map((x) => x.trim())
    .filter(Boolean);
}

/** validAddress: a plausible email address. */
export function validAddress(s: string): boolean {
  return /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(s);
}

/** fileSize: bytes as a short size. */
export function fileSize(n: number): string {
  if (n < 1024) {
    return `${n} B`;
  }
  if (n < 1024 * 1024) {
    return `${Math.round(n / 1024)} KB`;
  }
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** UNDO_SEND_MS: the server holds a sent message this long (crm.md, mail send). */
export const UNDO_SEND_MS = 10_000;
