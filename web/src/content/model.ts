// The Content screens' pure rules: stage and language names, the article
// table's columns, rows and shipped views, and the editor's Markdown
// blocks (ported from the projects dashboard's docs.js): every character of
// the source stays on screen, spans only colour the markup, and pictures
// are shown under their Markdown line.

import type { Column, Row, SavedView } from "../ui/table";
import type { Option } from "../ui/types";
import type { ArticleSummary, Comment, Stage, TaskBrief, TaskKind } from "./articleTypes";

export const STAGES: readonly { value: Stage; label: string; color: string }[] = [
  { value: "idea", label: "Idea", color: "gray" },
  { value: "draft", label: "Draft", color: "blue" },
  { value: "review", label: "Review", color: "yellow" },
  { value: "agent", label: "With Claude", color: "purple" },
  { value: "ready", label: "Ready", color: "green" },
  { value: "published", label: "Published", color: "teal" },
];

/** SETTABLE_STAGES: the stages set by hand; With Claude and Published
 *  follow the tasks and the publications. */
export const SETTABLE_STAGES: readonly Stage[] = ["idea", "draft", "review", "ready"];

export function stageLabel(s: string): string {
  return STAGES.find((x) => x.value === s)?.label ?? s;
}

export function langLabel(l: string): string {
  return ({ ru: "Russian", en: "English", opennet: "OpenNet" } as Record<string, string>)[l] ?? l.toUpperCase();
}

/** langShort: the language's tab label. */
export function langShort(l: string): string {
  return l === "opennet" ? "OpenNet" : l.toUpperCase();
}

/** The editor's language tabs: Russian, English, then any other version,
 *  OpenNet last (pkg/content SortLangs). */
export function editorLangs(have: string[]): string[] {
  const rest = have.filter((l) => l !== "ru" && l !== "en" && l !== "opennet").sort();
  return ["ru", "en", ...rest, "opennet"];
}

const DESTINATIONS: Record<string, string> = {
  habr: "Habr",
  opennet: "OpenNet",
  aenix_blog: "aenix.io blog",
  cozystack_blog: "cozystack.io blog",
  k8s_blog: "Kubernetes blog",
  devto: "dev.to",
  medium: "Medium",
  linkedin_article: "LinkedIn article",
  linkedin: "LinkedIn",
  reddit: "Reddit",
  hashnode: "Hashnode",
  hn: "Hacker News",
  telegram: "Telegram",
  other: "Other site",
};

/** ARTICLE_DESTINATIONS: where an article is published, as the editor's
 *  publications list offers them (pkg/content ArticleDestinations). */
export const ARTICLE_DESTINATIONS: readonly string[] = ["habr", "opennet", "aenix_blog", "cozystack_blog", "k8s_blog", "devto", "medium", "linkedin_article", "reddit"];

export function destinationLabel(d: string): string {
  return DESTINATIONS[d] ?? d;
}

const TASK_NAMES: Record<TaskKind, string> = {
  comments: "working through the comments",
  translate: "translating",
  draft: "writing the draft",
  opennet: "writing the OpenNet news item",
  announce: "drafting the posts",
  variants: "writing the posts",
  video_meta: "describing the video",
  sync_local: "copying the text from the folder",
};

/** taskWhat: what a task asks, for the line that says who has the article. */
export function taskWhat(kind: TaskKind, to?: string): string {
  if (kind === "translate" && to) {
    return `translating into ${langLabel(to)}`;
  }
  return TASK_NAMES[kind] ?? kind;
}

/** whoHas: who has the article while a task is active. */
export function whoHas(t: TaskBrief | undefined): string {
  if (!t) {
    return "";
  }
  if (t.status === "queued") {
    return "Waiting for Claude";
  }
  const who = t.session ? `Claude (${t.session})` : "Claude";
  return t.taken_by && t.taken_by !== t.session ? `${who} for ${t.taken_by}` : who;
}

// ---- the table ----

export function stageOptions(): Option[] {
  return STAGES.map((s) => ({ value: s.value, label: s.label, color: s.color }));
}

export function articleColumns(rows: ArticleSummary[]): Column[] {
  const projects = [...new Set(rows.map((r) => r.project ?? "").filter(Boolean))].sort();
  const langs = [...new Set(rows.flatMap((r) => r.langs))];
  const dests = [...new Set(rows.flatMap((r) => r.publications.map((p) => p.destination)))].sort();
  return [
    { key: "title", label: "Title", type: "text", width: 360 },
    { key: "stage", label: "Stage", type: "select", options: stageOptions(), width: 120, readOnly: true, readOnlyHint: "Set the stage in the editor" },
    {
      key: "langs",
      label: "Languages",
      type: "multiselect",
      options: editorLangs(langs).filter((l) => langs.includes(l)).map((l) => ({ value: l, label: langShort(l), color: l === "opennet" ? "orange" : "blue" })),
      width: 130,
      readOnly: true,
      readOnlyHint: "Add a version in the editor",
    },
    { key: "project", label: "Project", type: "select", options: projects.map((p) => ({ value: p, label: p, color: "gray" })), width: 170, readOnly: true, readOnlyHint: "Set the project in the editor" },
    {
      key: "publications",
      label: "Published on",
      type: "multiselect",
      options: dests.map((d) => ({ value: d, label: destinationLabel(d), color: "teal" })),
      width: 180,
      readOnly: true,
      readOnlyHint: "Add a publication in the editor",
    },
    { key: "for_people", label: "For people", type: "person", width: 180, readOnly: true, readOnlyHint: "Choose the people in the editor" },
    { key: "for_companies", label: "For companies", type: "company", width: 180, readOnly: true, readOnlyHint: "Choose the companies in the editor" },
    { key: "open_comments", label: "Open comments", type: "number", width: 120, readOnly: true },
    { key: "with", label: "With", type: "text", width: 170, readOnly: true, readOnlyHint: "Who has the article while a Claude task is active" },
    { key: "updated", label: "Changed", type: "date", width: 120, readOnly: true },
  ];
}

export function articleRow(a: ArticleSummary): Row {
  return {
    id: a.id,
    values: {
      title: a.title,
      stage: a.stage,
      langs: a.langs,
      project: a.project ?? null,
      publications: a.publications.map((p) => p.destination),
      for_people: a.for.filter((f) => f.kind === "person").map((f) => f.id),
      for_companies: a.for.filter((f) => f.kind === "company").map((f) => f.id),
      open_comments: a.open_comments,
      with: whoHas(a.task),
      updated: (a.updated_at ?? a.created_at ?? "").slice(0, 10) || null,
    },
  };
}

function col(key: string, width: number) {
  return { key, width };
}

/** shippedArticleViews: the views until someone saves their own. */
export function shippedArticleViews(): SavedView[] {
  // Five columns by default, so the list scans easily; the rest (where it
  // is published, for whom, who has it) are in the column picker.
  const columns = [col("title", 420), col("stage", 120), col("langs", 130), col("project", 170), col("updated", 120)];
  return [
    { id: "article-all", name: "All", shared: true, columns, filters: [], sorts: [{ field: "updated", dir: "desc" }], isDefault: true },
    {
      id: "article-work",
      name: "In work",
      shared: true,
      columns,
      filters: [{ field: "stage", op: "any_of", values: ["draft", "review", "agent", "ready"] }],
      sorts: [{ field: "stage", dir: "desc" }, { field: "updated", dir: "desc" }],
    },
    { id: "article-ideas", name: "Ideas", shared: true, columns, filters: [{ field: "stage", op: "any_of", values: ["idea"] }], sorts: [{ field: "updated", dir: "desc" }] },
    { id: "article-published", name: "Published", shared: true, columns, filters: [{ field: "stage", op: "any_of", values: ["published"] }], sorts: [{ field: "updated", dir: "desc" }] },
  ];
}

// ---- the editor's blocks ----

export interface Block {
  text: string;
  /** line: the block's first line in the text, from 1 (findings point at lines). */
  line: number;
}

/** splitBlocks: the text's paragraphs, split on blank lines outside code
 *  fences, with their first line numbers. */
export function splitBlocks(text: string): Block[] {
  const lines = text.replace(/\r/g, "").replace(/\n+$/, "").split("\n");
  const out: Block[] = [];
  let cur: string[] = [];
  let start = 0;
  let fence = false;
  lines.forEach((l, i) => {
    const isFence = /^\s*(```|~~~)/.test(l);
    if (isFence) {
      fence = !fence;
    }
    if (!fence && !isFence && l.trim() === "") {
      if (cur.length) {
        out.push({ text: cur.join("\n"), line: start + 1 });
        cur = [];
      }
      return;
    }
    if (!cur.length) {
      start = i;
    }
    cur.push(l);
  });
  if (cur.length) {
    out.push({ text: cur.join("\n"), line: start + 1 });
  }
  return out;
}

export type BlockType = "code" | "h1" | "h2" | "h3" | "img" | "list" | "quote" | "table" | "title" | "p";

export function blockType(t: string, i: number): BlockType {
  if (/^(```|~~~)/.test(t)) {
    return "code";
  }
  if (/^#\s/.test(t)) {
    return "h1";
  }
  if (/^##\s/.test(t)) {
    return "h2";
  }
  if (/^###+\s/.test(t)) {
    return "h3";
  }
  if (/^(!\[[^\]]*\]\([^)\s]+(?:\s+"[^"]*")?\)\s*)+$/.test(t.trim())) {
    return "img";
  }
  if (/^\s*([-*+]|\d+\.)\s/.test(t)) {
    return "list";
  }
  if (/^>/.test(t)) {
    return "quote";
  }
  if (/^\|/.test(t)) {
    return "table";
  }
  if (i === 0 && !t.includes("\n") && t.length < 220) {
    return "title";
  }
  return "p";
}

export interface Picture {
  alt: string;
  src: string;
  title?: string;
}

export function pictures(t: string): Picture[] {
  return [...t.matchAll(/!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g)].map((m) => ({ alt: m[1], src: m[2], title: m[3] }));
}

/** Seg is a run of a block's text with the classes it is painted with; the
 *  runs together are the block's text, character for character. */
export interface Seg {
  text: string;
  cls: string[];
  /** comment: the comment this run is part of. */
  comment?: { id: string; status: string };
}

interface Mark {
  from: number;
  to: number;
  cls: string;
}

function markupMarks(t: string, type: BlockType): Mark[] {
  if (type === "code" || type === "table") {
    return [];
  }
  const marks: Mark[] = [];
  const add = (re: RegExp, groups: (string | null)[]) => {
    for (const m of t.matchAll(re)) {
      let at = m.index ?? 0;
      groups.forEach((cls, g) => {
        const s = m[g + 1] ?? "";
        if (cls && s) {
          marks.push({ from: at, to: at + s.length, cls });
        }
        at += s.length;
      });
    }
  };
  add(/^(#+\s)/gm, ["mk"]);
  add(/^(\s*(?:[-*+]|\d+\.)\s)/gm, ["mk"]);
  add(/^(>\s?)/gm, ["mk"]);
  add(/(`[^`\n]+`)/g, ["ic"]);
  add(/(\*\*[^*\n]+\*\*)/g, ["em"]);
  add(/(!?\[)([^\]\n]*)(\]\()([^)\s]+)((?:\s+"[^"\n]*?")?\))/g, ["mk", "lnk", "mk", "url", "mk"]);
  return marks;
}

/** quoteRange: where a comment's quote stands in a block, or null. */
export function quoteRange(t: string, quote: string): [number, number] | null {
  const q = quote.trim();
  if (!q) {
    return null;
  }
  let at = t.indexOf(quote);
  let len = quote.length;
  if (at < 0) {
    at = t.indexOf(q);
    len = q.length;
  }
  return at < 0 ? null : [at, at + len];
}

/** paint: a block's text cut into runs by its markup and the comments on it. */
export function paint(t: string, type: BlockType, comments: Pick<Comment, "id" | "quote" | "status">[] = []): Seg[] {
  const marks = markupMarks(t, type);
  const notes = comments.map((c) => ({ c, r: quoteRange(t, c.quote) })).filter((x): x is { c: (typeof comments)[number]; r: [number, number] } => !!x.r);
  const cuts = new Set<number>([0, t.length]);
  for (const m of marks) {
    cuts.add(m.from);
    cuts.add(m.to);
  }
  for (const n of notes) {
    cuts.add(n.r[0]);
    cuts.add(n.r[1]);
  }
  const at = [...cuts].sort((a, b) => a - b);
  const out: Seg[] = [];
  for (let i = 0; i + 1 < at.length; i++) {
    const from = at[i];
    const to = at[i + 1];
    if (from === to) {
      continue;
    }
    const cls = marks.filter((m) => m.from <= from && m.to >= to).map((m) => m.cls);
    const note = notes.find((n) => n.r[0] <= from && n.r[1] >= to);
    const seg: Seg = { text: t.slice(from, to), cls: [...new Set(cls)] };
    if (note) {
      seg.comment = { id: note.c.id, status: note.c.status };
    }
    const last = out[out.length - 1];
    if (last && last.cls.join() === seg.cls.join() && last.comment?.id === seg.comment?.id) {
      last.text += seg.text;
    } else {
      out.push(seg);
    }
  }
  return out;
}

/** joinBlocks: the text the editor holds, from its blocks' texts as read
 *  back from the page: blank lines between blocks, one newline at the end. */
export function joinBlocks(parts: string[]): string {
  const kept = parts.map((t) => t.replace(/\n+$/, "")).filter((t) => t.trim() !== "");
  return kept.join("\n\n") + "\n";
}

/** pictureMarkdown: the line a pasted or dropped picture adds. */
export function pictureMarkdown(alt: string, name: string): string {
  return `![${alt.replace(/[[\]\n]/g, " ").trim()}](${name})`;
}

/** blockAtLine: the index of the block a text line falls in. */
export function blockAtLine(blocks: Block[], line: number): number {
  let idx = -1;
  blocks.forEach((b, i) => {
    if (b.line <= line) {
      idx = i;
    }
  });
  return idx;
}

/** commentsOf: the comments shown on a version: not yet resolved, newest last. */
export function commentsOf(cs: Comment[], lang: string): Comment[] {
  return cs.filter((c) => c.lang === lang && c.status !== "done");
}

/** actorLabel: who made a version in the history. */
export function actorLabel(actor: string): string {
  if (actor.startsWith("claude:")) {
    return `Claude (${actor.slice(7)})`;
  }
  return actor || "unknown";
}

/** versionTitle: a version's own title, read the way the server's TitleOf
 *  does: the front matter's title, else the first line that is not markup,
 *  without the heading marks. "" when there is none. */
export function versionTitle(text: string): string {
  let body = text;
  const fm = /^---\n([\s\S]*?)\n---\n?/.exec(body);
  if (fm) {
    const t = /^title:\s*["']?(.*?)["']?\s*$/m.exec(fm[1]);
    if (t) {
      return [...t[1]].slice(0, 200).join("");
    }
    body = body.slice(fm[0].length);
  }
  for (const raw of body.split("\n")) {
    const line = raw.trim();
    if (!line || line.startsWith("---") || line.startsWith("<!--") || line.startsWith("![") || line.startsWith(">") || line.startsWith("|")) {
      continue;
    }
    return [...line.replace(/^#+\s*/, "").replace(/^[*_ ]+|[*_ ]+$/g, "")].slice(0, 200).join("");
  }
  return "";
}
