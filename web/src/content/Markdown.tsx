// A small Markdown renderer for the blog previews: headings, paragraphs,
// lists, quotes, fenced code, images and inline bold, italic, code and
// links. It builds React elements, never HTML strings, so a variant's text
// cannot inject markup.

import type { ReactNode } from "react";

export interface MdBlock {
  kind: "h" | "p" | "ul" | "ol" | "quote" | "code" | "img" | "hr";
  level?: number;
  text?: string;
  items?: string[];
  alt?: string;
  src?: string;
  lang?: string;
}

/** parseMarkdown splits Markdown into blocks. Pure. */
export function parseMarkdown(src: string): MdBlock[] {
  const lines = src.replace(/\r\n/g, "\n").split("\n");
  const out: MdBlock[] = [];
  let i = 0;
  // Front matter is not part of the page.
  if (lines[0]?.trim() === "---") {
    const end = lines.indexOf("---", 1);
    if (end > 0) {
      i = end + 1;
    }
  }
  while (i < lines.length) {
    const line = lines[i];
    const t = line.trim();
    if (t === "") {
      i++;
      continue;
    }
    const fence = /^```(\S*)/.exec(t);
    if (fence) {
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        body.push(lines[i]);
        i++;
      }
      i++;
      out.push({ kind: "code", text: body.join("\n"), lang: fence[1] });
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(t);
    if (h) {
      out.push({ kind: "h", level: h[1].length, text: h[2] });
      i++;
      continue;
    }
    if (/^(-{3,}|\*{3,})$/.test(t)) {
      out.push({ kind: "hr" });
      i++;
      continue;
    }
    const img = /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)$/.exec(t);
    const fig = /^\{\{<\s*figure\s+src="([^"]+)"(?:\s+alt="([^"]*)")?/.exec(t);
    if (img || fig) {
      out.push({ kind: "img", alt: img ? img[1] : (fig?.[2] ?? ""), src: img ? img[2] : fig![1] });
      i++;
      continue;
    }
    if (/^[-*•]\s+/.test(t)) {
      const items: string[] = [];
      while (i < lines.length && /^[-*•]\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^[-*•]\s+/, ""));
        i++;
      }
      out.push({ kind: "ul", items });
      continue;
    }
    if (/^\d+[.)]\s+/.test(t)) {
      const items: string[] = [];
      while (i < lines.length && /^\d+[.)]\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^\d+[.)]\s+/, ""));
        i++;
      }
      out.push({ kind: "ol", items });
      continue;
    }
    if (t.startsWith(">")) {
      const body: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith(">")) {
        body.push(lines[i].trim().replace(/^>\s?/, ""));
        i++;
      }
      out.push({ kind: "quote", text: body.join(" ") });
      continue;
    }
    const body: string[] = [];
    while (i < lines.length && lines[i].trim() !== "" && !/^(#{1,6}\s|```|[-*•]\s|\d+[.)]\s|>)/.test(lines[i].trim())) {
      body.push(lines[i].trim());
      i++;
    }
    out.push({ kind: "p", text: body.join(" ") });
  }
  return out;
}

/** inline renders bold, italic, code and links. */
export function inline(text: string, key = "i"): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /(`[^`]+`)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*|_[^_\s][^_]*_)|(\[[^\]]+\]\([^)\s]+\))|(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]}'»])/g;
  let last = 0;
  let n = 0;
  for (let m = re.exec(text); m; m = re.exec(text)) {
    if (m.index > last) {
      out.push(text.slice(last, m.index));
    }
    const s = m[0];
    const k = `${key}-${n++}`;
    if (m[1]) {
      out.push(<code key={k}>{s.slice(1, -1)}</code>);
    } else if (m[2]) {
      out.push(<strong key={k}>{s.slice(2, -2)}</strong>);
    } else if (m[3]) {
      out.push(<em key={k}>{s.slice(1, -1)}</em>);
    } else if (m[4]) {
      const lm = /^\[([^\]]+)\]\(([^)\s]+)\)$/.exec(s)!;
      out.push(
        <a key={k} href={safeHref(lm[2])} target="_blank" rel="noreferrer noopener">
          {lm[1]}
        </a>,
      );
    } else {
      out.push(
        <a key={k} href={safeHref(s)} target="_blank" rel="noreferrer noopener">
          {s}
        </a>,
      );
    }
    last = m.index + s.length;
  }
  if (last < text.length) {
    out.push(text.slice(last));
  }
  return out;
}

/** safeHref keeps http(s), mailto and relative links; anything else is dropped. */
export function safeHref(h: string): string {
  return /^(https?:|mailto:|\/|#|\.)/i.test(h) || !/^[a-z]+:/i.test(h) ? h : "#";
}

export function Markdown({ text, image }: { text: string; image?: (src: string) => string | undefined }) {
  const blocks = parseMarkdown(text);
  return (
    <div className="cp-md">
      {blocks.map((b, i) => {
        const k = `b${i}`;
        switch (b.kind) {
          case "h": {
            const H = `h${Math.min(6, (b.level ?? 1) + 1)}` as "h2";
            return <H key={k}>{inline(b.text ?? "", k)}</H>;
          }
          case "p":
            return <p key={k}>{inline(b.text ?? "", k)}</p>;
          case "ul":
            return (
              <ul key={k}>
                {b.items!.map((it, j) => (
                  <li key={j}>{inline(it, `${k}-${j}`)}</li>
                ))}
              </ul>
            );
          case "ol":
            return (
              <ol key={k}>
                {b.items!.map((it, j) => (
                  <li key={j}>{inline(it, `${k}-${j}`)}</li>
                ))}
              </ol>
            );
          case "quote":
            return <blockquote key={k}>{inline(b.text ?? "", k)}</blockquote>;
          case "code":
            return (
              <pre key={k}>
                <code>{b.text}</code>
              </pre>
            );
          case "hr":
            return <hr key={k} />;
          case "img": {
            const src = image?.(b.src ?? "");
            return src ? (
              <figure key={k}>
                <img src={src} alt={b.alt} loading="lazy" />
                {b.alt && <figcaption>{b.alt}</figcaption>}
              </figure>
            ) : (
              <p key={k} className="cp-md-missing">
                Image {b.src} {b.alt ? `(${b.alt})` : ""} is not attached to this post.
              </p>
            );
          }
        }
        return null;
      })}
    </div>
  );
}
