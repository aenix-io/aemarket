// The Document tab: the strategy's text, rendered from Markdown. Those who
// may write the strategy replace the text here.

import { useState, type ReactNode } from "react";

import { inline } from "../ui/Markdown";
import { EmptyState, ErrorState, Skeleton, useToast } from "../ui";
import { errorText, useLoad } from "../crm/useLoad";
import { strategyApi } from "./api";
import type { TabProps } from "./Strategy";

export default function DocumentTab({ year, canWrite }: TabProps) {
  const doc = useLoad(() => strategyApi.document(year), [year]);
  const [editing, setEditing] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const toast = useToast();
  if (doc.error && !doc.data) {
    return <ErrorState text={`The text could not be loaded. ${doc.error.detail}`} code={doc.error.code} onRetry={() => void doc.reload()} />;
  }
  if (!doc.data) {
    return <Skeleton shape="text" count={12} />;
  }
  if (editing !== null) {
    const save = async () => {
      setSaving(true);
      try {
        const next = await strategyApi.setDocument(year, editing);
        doc.set(() => next);
        setEditing(null);
        toast.toast({ text: "The text is saved." });
      } catch (e) {
        toast.toast({ tone: "error", text: `The text was not saved. ${errorText(e)}` });
      } finally {
        setSaving(false);
      }
    };
    return (
      <div className="st-doc-edit">
        <label className="st-label" htmlFor="st-doc-text">
          The strategy's text, Markdown
        </label>
        <textarea id="st-doc-text" className="ui-input st-code" value={editing} onChange={(e) => setEditing(e.target.value)} rows={30} spellCheck />
        <div className="st-actions">
          <button type="button" className="ui-btn ui-btn-primary" disabled={saving} onClick={() => void save()}>
            Save the text
          </button>
          <button type="button" className="ui-btn" disabled={saving} onClick={() => setEditing(null)}>
            Cancel
          </button>
        </div>
      </div>
    );
  }
  return (
    <div className="st-doc-wrap">
      {canWrite && (
        <div className="st-actions st-actions-top">
          <button type="button" className="ui-btn" onClick={() => setEditing(doc.data?.text ?? "")}>
            Edit the text
          </button>
        </div>
      )}
      {doc.data.text.trim() === "" ? <EmptyState icon="text" text="The strategy has no text yet." /> : <MarkdownDoc text={doc.data.text} />}
    </div>
  );
}

/** splitRow: the cells of a Markdown table row. */
export function splitRow(line: string): string[] {
  let t = line.trim();
  if (t.startsWith("|")) t = t.slice(1);
  if (t.endsWith("|")) t = t.slice(0, -1);
  return t.split("|").map((c) => c.trim());
}

const isRule = (l: string) => /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$/.test(l);

/** MarkdownDoc renders a document: headings, paragraphs, lists, tables and
 *  the inline marks of notes, all as React elements, so no HTML of the
 *  text reaches the page. */
export function MarkdownDoc({ text }: { text: string }) {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  const out: ReactNode[] = [];
  let i = 0;
  let k = 0;
  const key = () => `b${k++}`;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === "") {
      i++;
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    if (h) {
      const level = Math.min(6, h[1].length + 1) as 2 | 3 | 4 | 5 | 6;
      const Tag = `h${level}` as const;
      out.push(
        <Tag key={key()} className={`st-md-h st-md-h${h[1].length}`}>
          {inline(h[2], `h${k}`)}
        </Tag>,
      );
      i++;
      continue;
    }
    if (line.includes("|") && i + 1 < lines.length && isRule(lines[i + 1])) {
      const head = splitRow(line);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && lines[i].includes("|") && lines[i].trim() !== "") {
        rows.push(splitRow(lines[i]));
        i++;
      }
      const tk = key();
      out.push(
        <div key={tk} className="st-matrix-wrap">
          <table className="sales-table sales-table-compact st-md-table">
            <thead>
              <tr>
                {head.map((c, ci) => (
                  <th key={ci} scope="col">
                    {inline(c, `${tk}h${ci}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r, ri) => (
                <tr key={ri}>
                  {head.map((_, ci) => (
                    <td key={ci}>{inline(r[ci] ?? "", `${tk}r${ri}c${ci}`)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>,
      );
      continue;
    }
    const item = /^\s*([-*•]|\d+[.)])\s+/;
    if (item.test(line)) {
      const ordered = /^\s*\d/.test(line);
      const items: string[] = [];
      while (i < lines.length && item.test(lines[i])) {
        items.push(lines[i].replace(item, ""));
        i++;
      }
      const lk = key();
      const lis = items.map((t, li) => <li key={li}>{inline(t, `${lk}-${li}`)}</li>);
      out.push(ordered ? <ol key={lk}>{lis}</ol> : <ul key={lk}>{lis}</ul>);
      continue;
    }
    const para: string[] = [];
    while (i < lines.length && lines[i].trim() !== "" && !/^#{1,6}\s/.test(lines[i]) && !item.test(lines[i]) && !(lines[i].includes("|") && i + 1 < lines.length && isRule(lines[i + 1]))) {
      para.push(lines[i].trim());
      i++;
    }
    const pk = key();
    out.push(<p key={pk}>{inline(para.join(" "), pk)}</p>);
  }
  return <article className="st-doc">{out}</article>;
}
