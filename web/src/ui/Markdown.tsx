// A safe subset of Markdown for notes (crm-ux.md: notes are Markdown; the
// Pipedrive import and form submissions write them that way): paragraphs,
// line breaks, "- " and "1. " lists, headings as bold lines, **bold**,
// *italic*, `code` and [links](https://…). Everything is built as React
// elements, so no HTML from a note ever reaches the page.

import { Fragment, type ReactNode } from "react";

const INLINE = /(\*\*[^*\n]+\*\*|__[^_\n]+__|\*[^*\n]+\*|_[^_\s][^_\n]*_|`[^`\n]+`|\[[^\]\n]+\]\((?:https?:\/\/|mailto:)[^)\s]+\))/g;

/** inline: one line's emphasis, code and links as React nodes. */
export function inline(text: string, key = ""): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  let n = 0;
  for (const m of text.matchAll(INLINE)) {
    const at = m.index ?? 0;
    if (at > last) {
      out.push(text.slice(last, at));
    }
    const t = m[0];
    const k = `${key}i${n++}`;
    if (t.startsWith("**") || t.startsWith("__")) {
      out.push(<strong key={k}>{inline(t.slice(2, -2), k)}</strong>);
    } else if (t.startsWith("`")) {
      out.push(<code key={k}>{t.slice(1, -1)}</code>);
    } else if (t.startsWith("[")) {
      const close = t.indexOf("](");
      out.push(
        <a key={k} href={t.slice(close + 2, -1)} target="_blank" rel="noopener noreferrer" className="ui-link" onClick={(e) => e.stopPropagation()}>
          {t.slice(1, close)}
        </a>,
      );
    } else {
      out.push(<em key={k}>{inline(t.slice(1, -1), k)}</em>);
    }
    last = at + t.length;
  }
  if (last < text.length) {
    out.push(text.slice(last));
  }
  return out;
}

/** Markdown renders a note. */
export function Markdown({ text }: { text: string }) {
  const blocks = text.replace(/\r\n?/g, "\n").split(/\n{2,}/);
  return (
    <>
      {blocks.map((b, bi) => {
        const lines = b.split("\n").filter((l) => l.trim() !== "");
        if (lines.length > 0 && lines.every((l) => /^\s*([-*•]|\d+[.)])\s+/.test(l))) {
          const ordered = /^\s*\d/.test(lines[0]);
          const items = lines.map((l, li) => <li key={li}>{inline(l.replace(/^\s*([-*•]|\d+[.)])\s+/, ""), `${bi}-${li}`)}</li>);
          return ordered ? <ol key={bi}>{items}</ol> : <ul key={bi}>{items}</ul>;
        }
        return (
          <span key={bi} className="ui-md-p">
            {lines.map((l, li) => {
              const h = /^#{1,6}\s+(.*)$/.exec(l);
              return (
                <Fragment key={li}>
                  {li > 0 && <br />}
                  {h ? <strong>{inline(h[1], `${bi}-${li}`)}</strong> : inline(l, `${bi}-${li}`)}
                </Fragment>
              );
            })}
          </span>
        );
      })}
    </>
  );
}
