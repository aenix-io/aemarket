// The article editor (docs/design/content.md, "The editor"), ported from
// the projects dashboard's docs.js. The text is raw Markdown with every
// service character on screen; markup is only coloured and pictures are
// shown under their line. The text saves itself with the hash check, and a
// save that meets a newer text shows both side by side. Language versions
// can be read side by side, fragments take comments, the task buttons hand
// the article to Claude, pictures are pasted or dropped with their alt
// text, versions come back from the history, and the readiness findings
// stand under the text.

import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { SalesError } from "../api";
import { useSales } from "../context";
import { errorText, useCompanies, usePeople } from "../crm/hooks";
import { contentHref, crmHref } from "../routes";
import { Icon } from "../ui/icons";
import { Segmented } from "../ui/Frames";
import { Modal } from "../ui/Overlay";
import { Chip, EmptyState, ErrorState, Skeleton } from "../ui/primitives";
import { MultiSelect, Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import { articleApi, imageUrl, type ContentTaskView } from "./articleApi";
import {
  actorLabel,
  ARTICLE_DESTINATIONS,
  blockAtLine,
  blockType,
  commentsOf,
  destinationLabel,
  editorLangs,
  joinBlocks,
  langLabel,
  langShort,
  paint,
  pictureMarkdown,
  pictures,
  SETTABLE_STAGES,
  splitBlocks,
  stageLabel,
  taskWhat,
  whoHas,
  versionTitle,
} from "./model";
import type { ArticleSummary, ArticleView, Comment, Finding, TaskInput, TextVersion } from "./articleTypes";
import { changeCount, foldDiff, textDiff } from "./diff";
import { PublishPanel } from "./PublishPanel";

const SAVE_DELAY = 1200;
const POLL_MS = 4000;

function when(iso?: string): string {
  if (!iso) {
    return "";
  }
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

// ---------------------------------------------------------------- blocks

function Picture({ articleId, src, alt, title }: { articleId: string; src: string; alt: string; title?: string }) {
  const [missing, setMissing] = useState(false);
  const url = /^https?:\/\//i.test(src) ? src : imageUrl(articleId, src);
  if (missing) {
    return <span className="ce-img-miss">The picture {src} is not in the article: paste or drop it again.</span>;
  }
  return (
    <span className="ce-pic">
      <img src={url} alt={alt} loading="lazy" onError={() => setMissing(true)} />
      {title && <span className="ce-cap">{title}</span>}
      {!alt && <span className="ce-noalt">No alt text</span>}
    </span>
  );
}

/** Blocks draws a text as the editor shows it; it is redrawn only when its
 *  text or comments change, so the caret never jumps while typing. */
export const Blocks = memo(function Blocks({ articleId, text, comments }: { articleId: string; text: string; comments: Comment[] }) {
  const blocks = splitBlocks(text);
  return (
    <>
      {blocks.map((b, i) => {
        const type = blockType(b.text, i);
        const segs = paint(b.text, type, comments);
        return (
          <div key={`${i}:${b.line}`} className={`ce-blk t-${type}`} data-line={b.line}>
            <span className="ce-src">
              {segs.map((s, j) => {
                const inner = s.cls.length ? <span className={s.cls.map((c) => `ce-${c}`).join(" ")}>{s.text}</span> : s.text;
                return s.comment ? (
                  <mark key={j} className={`ce-cm ce-cm-${s.comment.status}`} data-c={s.comment.id}>
                    {inner}
                  </mark>
                ) : (
                  <span key={j}>{inner}</span>
                );
              })}
            </span>
            {type === "img" && (
              <span className="ce-pics" contentEditable={false}>
                {pictures(b.text).map((p, k) => (
                  <Picture key={k} articleId={articleId} src={p.src} alt={p.alt} title={p.title} />
                ))}
              </span>
            )}
          </div>
        );
      })}
    </>
  );
});

/** nodeText reads the page back as Markdown: the pictures are left out. */
function nodeText(n: Node): string {
  if (n.nodeType === Node.TEXT_NODE) {
    return (n as Text).data;
  }
  if (n.nodeType !== Node.ELEMENT_NODE) {
    return "";
  }
  const el = n as HTMLElement;
  if (el.classList.contains("ce-pics")) {
    return "";
  }
  if (el.tagName === "BR") {
    return "\n";
  }
  let out = "";
  for (const c of Array.from(el.childNodes)) {
    const t = nodeText(c);
    if (c.nodeType === Node.ELEMENT_NODE && ((c as HTMLElement).tagName === "DIV" || (c as HTMLElement).tagName === "P") && out && !out.endsWith("\n")) {
      out += "\n";
    }
    out += t;
  }
  return out;
}

function pageText(root: HTMLElement): string {
  return joinBlocks(Array.from(root.childNodes).map(nodeText));
}

// ---------------------------------------------------------------- dialogs

function AltDialog({ file, onDone, onClose }: { file: File; onDone: (alt: string) => void; onClose: () => void }) {
  const [alt, setAlt] = useState("");
  const preview = useMemo(() => URL.createObjectURL(file), [file]);
  useEffect(() => () => URL.revokeObjectURL(preview), [preview]);
  return (
    <Modal
      open
      onClose={onClose}
      title="Describe the picture"
      width={480}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={!alt.trim()} onClick={() => onDone(alt.trim())}>
            Add the picture
          </button>
        </>
      }
    >
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (alt.trim()) {
            onDone(alt.trim());
          }
        }}
      >
        <img className="ce-alt-preview" src={preview} alt="" />
        <label className="ui-form-row">
          <span>Alt text</span>
          <input className="ui-input" data-autofocus value={alt} onChange={(e) => setAlt(e.target.value)} placeholder="What the picture shows, for readers who cannot see it" />
        </label>
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

/** DiffView: what a version changed against the one before it: the
 *  changed lines with the words marked, two lines of context, and the
 *  unchanged stretches folded. */
function DiffView({ before, after }: { before: string; after: string }) {
  const d = useMemo(() => textDiff(before, after), [before, after]);
  const n = changeCount(d);
  if (!n) {
    return <p className="sales-muted">This version changed nothing in the text.</p>;
  }
  return (
    <div className="ce-diff" aria-label="Changes">
      <p className="sales-muted ce-diff-sum">
        {n} {n === 1 ? "line" : "lines"} changed. Removed words are struck through, added ones are highlighted.
      </p>
      {foldDiff(d).map((b, i) =>
        b.kind === "skip" ? (
          <div key={i} className="ce-diff-skip">
            {b.count} unchanged {b.count === 1 ? "line" : "lines"}
          </div>
        ) : (
          <div key={i} className="ce-diff-block">
            {b.lines.map((l, j) =>
              l.kind === "same" ? (
                <div key={j} className="ce-diff-line">{l.text || "\u00a0"}</div>
              ) : l.kind === "del" ? (
                <del key={j} className="ce-diff-line ce-diff-del">{l.text || "\u00a0"}</del>
              ) : l.kind === "add" ? (
                <ins key={j} className="ce-diff-line ce-diff-add">{l.text || "\u00a0"}</ins>
              ) : (
                <div key={j} className="ce-diff-line ce-diff-change">
                  {l.words.map((w, k) => {
                    // A changed space alone would not show: it is drawn as a dot.
                    const t = w.op !== "same" && !w.text.trim() ? "·".repeat(w.text.length) : w.text;
                    return w.op === "same" ? <span key={k}>{t}</span> : w.op === "del" ? <del key={k}>{t}</del> : <ins key={k}>{t}</ins>;
                  })}
                </div>
              ),
            )}
          </div>
        ),
      )}
    </div>
  );
}

function HistoryDialog({ article, lang, current, canWrite, onRestore, onClose, pick }: { article: ArticleView; lang: string; current: string; canWrite: boolean; onRestore: (text: string) => Promise<void>; onClose: () => void; pick?: "claude" }) {
  const [list, setList] = useState<TextVersion[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState<TextVersion | null>(null);
  const [text, setText] = useState<string | null>(null);
  const [prev, setPrev] = useState<string | null>(null);
  const [show, setShow] = useState<"changes" | "text">("changes");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    articleApi
      .history(article.id, lang)
      .then((l) => {
        setList(l);
        // "Show the changes" of a Claude task opens Claude's latest save.
        const first = pick === "claude" ? l.find((v) => v.actor.startsWith("claude:") && !v.deleted) : l[0];
        if (first) {
          setOpen(first);
        }
      })
      .catch((e) => setError(errorText(e)));
  }, [article.id, lang, pick]);
  const before = open && list ? list[list.findIndex((v) => v.commit === open.commit) + 1] : undefined;
  useEffect(() => {
    if (!open) {
      return;
    }
    setText(null);
    setPrev(null);
    articleApi
      .version(article.id, lang, open.commit)
      .then((v) => setText(v.text))
      .catch((e) => setError(errorText(e)));
    if (before && !before.deleted) {
      articleApi
        .version(article.id, lang, before.commit)
        .then((v) => setPrev(v.text))
        .catch((e) => setError(errorText(e)));
    } else {
      setPrev("");
    }
  }, [article.id, lang, open, before]);
  return (
    <Modal
      open
      onClose={onClose}
      title={`History of the ${langLabel(lang)} version`}
      width={900}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Close
          </button>
          {canWrite && open && text !== null && open.hash !== current && !open.deleted && (
            <button
              type="button"
              className="ui-btn ui-btn-primary"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                void onRestore(text).finally(() => setBusy(false));
              }}
            >
              Restore this version
            </button>
          )}
        </>
      }
    >
      {error && <ErrorState text={`The history could not be loaded: ${error}`} />}
      {!error && !list && <Skeleton shape="text" delay={0} />}
      {list && list.length === 0 && <p className="sales-muted">This version has no saved history yet.</p>}
      {list && list.length > 0 && (
        <div className="ce-history">
          <ol className="ce-history-list" aria-label="Versions">
            {list.map((v) => (
              <li key={v.commit}>
                <button type="button" className={`ce-history-item${open?.commit === v.commit ? " ce-on" : ""}`} aria-pressed={open?.commit === v.commit} onClick={() => setOpen(v)}>
                  <span className="ce-history-when">{when(v.at)}</span>
                  <span className="ce-history-who">{actorLabel(v.actor)}</span>
                  <span className="ce-history-what">{v.deleted ? "Version removed" : v.hash === current ? "The text now" : v.summary}</span>
                </button>
              </li>
            ))}
          </ol>
          <div className="ce-history-text">
            {!open && <p className="sales-muted">Choose a version to read it.</p>}
            {open && text === null && !open.deleted && <Skeleton shape="text" delay={0} />}
            {open && open.deleted && <p className="sales-muted">The version was removed in this change.</p>}
            {open && text !== null && !open.deleted && (
              <>
                <Segmented
                  label="Show"
                  value={show}
                  onChange={setShow}
                  items={[
                    { id: "changes", label: before ? "Changes" : "Changes (first version)" },
                    { id: "text", label: "Whole text" },
                  ]}
                />
                {show === "text" ? <pre>{text}</pre> : prev === null ? <Skeleton shape="text" delay={0} /> : <DiffView before={prev} after={text} />}
              </>
            )}
          </div>
        </div>
      )}
    </Modal>
  );
}

// ---------------------------------------------------------------- the picker

function ArticlePicker() {
  const { navigate } = useSales();
  const [list, setList] = useState<ArticleSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  useEffect(() => {
    articleApi
      .articles()
      .then(setList)
      .catch((e) => setError(errorText(e)));
  }, []);
  if (error) {
    return <ErrorState text={`The articles could not be loaded: ${error}`} />;
  }
  if (!list) {
    return <Skeleton shape="text" delay={0} />;
  }
  const shown = list
    .filter((a) => !q.trim() || `${a.title} ${a.project ?? ""}`.toLowerCase().includes(q.trim().toLowerCase()))
    .sort((a, b) => (b.updated_at ?? "").localeCompare(a.updated_at ?? ""))
    .slice(0, 40);
  return (
    <div className="ce-picker">
      <h1 className="ce-picker-title">Open an article</h1>
      <input className="ui-input" type="search" aria-label="Find an article" placeholder="Find by title or project" value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
      {list.length === 0 ? (
        <EmptyState icon="note" text="There are no articles yet. Create one on the Articles tab or import them from the project folders." primary={{ label: "Go to Articles", run: () => navigate(contentHref("articles")) }} />
      ) : (
        <ul className="ce-picker-list">
          {shown.map((a) => (
            <li key={a.id}>
              <a
                href={contentHref("editor", a.id)}
                onClick={(e) => {
                  if (e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey) {
                    e.preventDefault();
                    navigate(contentHref("editor", a.id));
                  }
                }}
              >
                <span className="ce-picker-name">{a.title}</span>
                <span className="sales-muted">
                  {stageLabel(a.stage)}
                  {a.project ? ` · ${a.project}` : ""}
                  {a.langs.length ? ` · ${a.langs.map(langShort).join(", ")}` : ""}
                </span>
              </a>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- the editor

interface Pending {
  quote: string;
  before: string;
  x: number;
  y: number;
}

interface Conflict {
  mine: string;
  theirs: string;
  theirsHash: string;
}

export default function Editor({ id }: { id?: string }) {
  if (!id) {
    return (
      <div className="sales-page content-editor" data-fb="content.editor">
        <ArticlePicker />
      </div>
    );
  }
  return <ArticleEditor key={id} id={id} />;
}

function ArticleEditor({ id }: { id: string }) {
  const { state, route, setQuery, navigate } = useSales();
  const canWrite = state.can_write;
  const toast = useToast();
  const [doc, setDoc] = useState<ArticleView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [lang, setLangState] = useState<string>(route.query.lang ?? "");
  // shown: the text each version's page was drawn from; base: the hash the
  // next save starts from
  const [shown, setShown] = useState<Record<string, string>>({});
  const base = useRef<Record<string, string>>({});
  const [drawn, setDrawn] = useState(0);
  const [save, setSave] = useState<"" | "unsaved" | "saving" | "saved" | "failed" | "reloaded">("");
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [findings, setFindings] = useState<Record<string, Finding[]>>({});
  const [pending, setPending] = useState<Pending | null>(null);
  const [commenting, setCommenting] = useState<Pending | null>(null);
  const [commentText, setCommentText] = useState("");
  const [picture, setPicture] = useState<{ file: File; range: Range | null } | null>(null);
  const [history, setHistory] = useState<false | "open" | "claude">(false);
  const [parallel, setParallel] = useState(route.query.side ?? "");
  const [panel, setPanel] = useState<"" | "announce" | "publish" | "about">("");
  const [wishes, setWishes] = useState("");
  const [retake, setRetake] = useState(false);
  const [pasted, setPasted] = useState("");
  const [sending, setSending] = useState(false);
  const editor = useRef<HTMLDivElement>(null);
  const dirty = useRef(false);
  const saving = useRef(false);
  const timer = useRef<number | undefined>(undefined);
  const docRef = useRef<ArticleView | null>(null);
  docRef.current = doc;
  const langRef = useRef(lang);
  langRef.current = lang;
  const conflictRef = useRef(conflict);
  conflictRef.current = conflict;
  const commentingRef = useRef(commenting);
  commentingRef.current = commenting;

  const adopt = useCallback((a: ArticleView) => {
    setDoc(a);
    const s: Record<string, string> = {};
    const f: Record<string, Finding[]> = {};
    for (const [l, t] of Object.entries(a.texts ?? {})) {
      s[l] = t.text ?? "";
      f[l] = t.findings ?? [];
      base.current[l] = t.hash;
    }
    setShown(s);
    setFindings(f);
    setDrawn((n) => n + 1);
  }, []);

  const load = useCallback(async () => {
    try {
      const a = await articleApi.article(id);
      dirty.current = false;
      setConflict(null);
      adopt(a);
      setLangState((l) => l || (a.langs.includes("ru") || !a.langs.length ? "ru" : a.langs[0]));
      setError(null);
    } catch (e) {
      setError(errorText(e));
    }
  }, [id, adopt]);
  useEffect(() => {
    void load();
  }, [load]);

  const has = (l: string) => !!doc?.langs.includes(l);

  /** flush saves the page's text when it changed; force saves over a newer text. */
  const flush = useCallback(
    async (force = false): Promise<boolean> => {
      window.clearTimeout(timer.current);
      const a = docRef.current;
      const l = langRef.current;
      if (!a || !dirty.current || saving.current || !editor.current) {
        return !dirty.current;
      }
      if (conflictRef.current && !force) {
        return false;
      }
      const text = pageText(editor.current);
      saving.current = true;
      setSave("saving");
      try {
        let from = base.current[l] ?? "";
        if (force) {
          const now = await articleApi.article(a.id, false);
          from = now.hash[l] ?? "";
        }
        const r = await articleApi.putText(a.id, l, text, from);
        base.current[l] = r.hash;
        dirty.current = false;
        setConflict(null);
        setFindings((f) => ({ ...f, [l]: r.findings }));
        setDoc((d) => (d ? { ...d, stage: r.stage, langs: d.langs.includes(l) ? d.langs : [...d.langs, l], hash: { ...d.hash, [l]: r.hash }, texts: { ...d.texts, [l]: { text, hash: r.hash, findings: r.findings } } } : d));
        if (force) {
          setShown((s) => ({ ...s, [l]: text }));
          setDrawn((n) => n + 1);
        }
        setSave("saved");
        return true;
      } catch (e) {
        if (e instanceof SalesError && e.code === "textChanged") {
          try {
            const now = await articleApi.article(a.id);
            setConflict({ mine: text, theirs: now.texts[l]?.text ?? "", theirsHash: now.hash[l] ?? "" });
          } catch {
            setConflict({ mine: text, theirs: "", theirsHash: "" });
          }
          setSave("unsaved");
        } else {
          setSave("failed");
          toast.toast({ text: `The text was not saved: ${errorText(e)}`, tone: "error", actions: [{ label: "Retry", run: () => void flush() }] });
        }
        return false;
      } finally {
        saving.current = false;
      }
    },
    [toast],
  );

  // save before leaving the page or the tab
  useEffect(() => {
    const before = (e: BeforeUnloadEvent) => {
      if (dirty.current) {
        void flush();
        e.preventDefault();
      }
    };
    window.addEventListener("beforeunload", before);
    return () => {
      window.removeEventListener("beforeunload", before);
      if (dirty.current) {
        void flush();
      }
    };
  }, [flush]);

  /** redraw: the page drawn again from what it holds, colours and pictures fresh. */
  const redraw = useCallback(() => {
    if (!editor.current) {
      return;
    }
    const text = pageText(editor.current);
    const l = langRef.current;
    const y = window.scrollY;
    setShown((s) => ({ ...s, [l]: text }));
    setDrawn((n) => n + 1);
    requestAnimationFrame(() => window.scrollTo(0, y));
  }, []);

  // follow the changes Claude, the sync and other editors make
  useEffect(() => {
    const t = window.setInterval(async () => {
      const a = docRef.current;
      if (!a || document.hidden) {
        return;
      }
      let now: ArticleView;
      try {
        now = await articleApi.article(a.id, false);
      } catch {
        return;
      }
      const l = langRef.current;
      const changed = (now.hash[l] ?? "") !== (base.current[l] ?? "");
      const editing = !!editor.current?.contains(document.activeElement) || !!commentingRef.current;
      if (changed && !dirty.current && !editing) {
        const y = window.scrollY;
        await load();
        setSave("reloaded");
        requestAnimationFrame(() => window.scrollTo(0, y));
        return;
      }
      if (changed && dirty.current && !conflictRef.current) {
        void flush();
        return;
      }
      setDoc((d) =>
        d
          ? {
              ...d,
              stage: now.stage,
              set_stage: now.set_stage,
              task: now.task,
              tasks: now.tasks,
              comments: now.comments,
              publications: now.publications,
              langs: [...new Set([...d.langs.filter((x) => now.langs.includes(x) || x === l), ...now.langs])],
              hash: { ...d.hash, ...now.hash },
              for: now.for,
            }
          : d,
      );
    }, POLL_MS);
    return () => window.clearInterval(t);
  }, [flush, load]);
  // the Comment button follows the selection inside the text
  useEffect(() => {
    const onSel = () => {
      if (commentingRef.current) {
        return;
      }
      const sel = document.getSelection();
      const root = editor.current;
      if (!sel || !sel.rangeCount || sel.isCollapsed || !root) {
        setPending(null);
        return;
      }
      const r = sel.getRangeAt(0);
      if (!root.contains(r.commonAncestorContainer) || !sel.toString().trim()) {
        setPending(null);
        return;
      }
      const start = r.startContainer.nodeType === Node.ELEMENT_NODE ? (r.startContainer as HTMLElement) : r.startContainer.parentElement;
      const src = start?.closest(".ce-src");
      let before = "";
      if (src) {
        const pre = document.createRange();
        pre.selectNodeContents(src);
        pre.setEnd(r.startContainer, r.startOffset);
        before = pre.toString().slice(-80);
      }
      const rect = r.getBoundingClientRect();
      setPending({ quote: sel.toString(), before, x: rect.left, y: rect.bottom + 6 });
    };
    document.addEventListener("selectionchange", onSel);
    return () => document.removeEventListener("selectionchange", onSel);
  }, []);

  const switchLang = (l: string) => {
    void flush();
    dirty.current = false;
    setConflict(null);
    setLangState(l);
    setQuery({ lang: l === "ru" ? undefined : l });
  };

  const patch = async (p: Parameters<typeof articleApi.update>[1], label: string) => {
    if (!doc) {
      return;
    }
    try {
      const a = await articleApi.update(doc.id, p);
      setDoc((d) => (d ? { ...d, ...a, texts: d.texts } : d));
      toast.toast({ text: label, ms: 2500 });
    } catch (e) {
      toast.toast({ text: `Nothing was changed: ${errorText(e)}`, tone: "error" });
    }
  };

  const sendTask = async (t: TaskInput, label: string) => {
    if (!doc || sending) {
      return;
    }
    setSending(true);
    try {
      await flush();
      const task: ContentTaskView = await articleApi.task(doc.id, t);
      toast.toast({ text: `${label}. Claude takes it from the queue and the article is With Claude until it is done.`, ms: 5000 });
      setPanel("");
      setWishes("");
      const now = await articleApi.article(doc.id, false);
      setDoc((d) => (d ? { ...d, stage: now.stage, task: now.task, tasks: now.tasks, comments: now.comments } : d));
      void task;
    } catch (e) {
      toast.toast({ text: `The task was not sent: ${errorText(e)}`, tone: "error" });
    } finally {
      setSending(false);
    }
  };

  const moveTask = async (move: "release" | "cancel") => {
    if (!doc?.task) {
      return;
    }
    try {
      await articleApi.moveTask(doc.task.id, move, { note: move === "cancel" ? "Cancelled in the editor" : "" });
      const now = await articleApi.article(doc.id, false);
      setDoc((d) => (d ? { ...d, stage: now.stage, task: now.task, tasks: now.tasks, comments: now.comments } : d));
      toast.toast({ text: move === "cancel" ? "The task was cancelled." : "The task is back in the queue.", ms: 3000 });
    } catch (e) {
      toast.toast({ text: `The task did not change: ${errorText(e)}`, tone: "error" });
    }
  };

  const saveComment = async () => {
    const c = commenting;
    if (!doc || !c || !commentText.trim()) {
      return;
    }
    await flush();
    try {
      await articleApi.comment(doc.id, { lang, quote: c.quote, before: c.before, text: commentText.trim() });
      setCommenting(null);
      setPending(null);
      setCommentText("");
      document.getSelection()?.removeAllRanges();
      const now = await articleApi.article(doc.id, false);
      setDoc((d) => (d ? { ...d, comments: now.comments, stage: now.stage } : d));
      redraw();
    } catch (e) {
      toast.toast({ text: `The comment was not saved: ${errorText(e)}`, tone: "error" });
    }
  };

  const deleteComment = async (cid: string) => {
    if (!doc) {
      return;
    }
    const before = doc.comments.find((c) => c.id === cid);
    try {
      await articleApi.deleteComment(doc.id, cid);
      setDoc((d) => (d ? { ...d, comments: d.comments.filter((c) => c.id !== cid) } : d));
      redraw();
      if (before) {
        toast.change("Comment deleted", async () => {
          await articleApi.comment(doc.id, { lang: before.lang, quote: before.quote, before: before.before, text: before.text });
          const now = await articleApi.article(doc.id, false);
          setDoc((d) => (d ? { ...d, comments: now.comments } : d));
          redraw();
        });
      }
    } catch (e) {
      toast.toast({ text: `The comment was not deleted: ${errorText(e)}`, tone: "error" });
    }
  };

  const jump = (cid: string) => {
    const m = editor.current?.querySelector<HTMLElement>(`mark[data-c="${CSS.escape(cid)}"]`);
    if (!m) {
      toast.toast({ text: "The fragment is no longer in the text: it was rewritten.", ms: 3000 });
      return;
    }
    m.scrollIntoView({ block: "center", behavior: "smooth" });
    m.classList.add("ce-flash");
    window.setTimeout(() => m.classList.remove("ce-flash"), 1500);
  };

  const jumpLine = (line: number) => {
    const blocks = splitBlocks(shown[lang] ?? "");
    const i = blockAtLine(blocks, line);
    const el = editor.current?.querySelectorAll<HTMLElement>(".ce-blk")[i];
    if (el) {
      el.scrollIntoView({ block: "center", behavior: "smooth" });
      el.classList.add("ce-flash");
      window.setTimeout(() => el.classList.remove("ce-flash"), 1500);
    }
  };

  // pictures: paste or drop, then the alt text, then the Markdown line
  const takeFiles = (files: FileList | null | undefined, range: Range | null): boolean => {
    const f = Array.from(files ?? []).find((x) => x.type.startsWith("image/"));
    if (!f) {
      return false;
    }
    setPicture({ file: f, range });
    return true;
  };
  const addPicture = async (alt: string) => {
    const p = picture;
    setPicture(null);
    if (!doc || !p) {
      return;
    }
    try {
      const r = await articleApi.upload(doc.id, p.file, alt);
      setDoc((d) => (d ? { ...d, images: { ...d.images, [r.name]: r.image } } : d));
      const root = editor.current;
      if (root) {
        root.focus();
        const sel = document.getSelection();
        if (p.range && sel) {
          sel.removeAllRanges();
          sel.addRange(p.range);
        }
        const line = `\n\n${pictureMarkdown(alt, r.name)}\n\n`;
        if (!document.execCommand("insertText", false, line)) {
          root.append(document.createTextNode(line));
        }
        dirty.current = true;
        setSave("unsaved");
        await flush();
        redraw();
      }
    } catch (e) {
      toast.toast({ text: `The picture was not added: ${errorText(e)}`, tone: "error" });
    }
  };

  /** savePasted stores a version pasted by hand when its text is only in
   *  the owner's files. */
  const savePasted = async () => {
    if (!doc || !pasted.trim()) {
      return;
    }
    try {
      await articleApi.putText(doc.id, lang, pasted, "");
      setPasted("");
      await load();
      toast.toast({ text: `The ${langLabel(lang)} text is saved.`, ms: 2500 });
    } catch (e) {
      toast.toast({ text: `The text was not saved: ${errorText(e)}`, tone: "error" });
    }
  };

  const restore = async (text: string) => {
    if (!doc) {
      return;
    }
    await flush();
    try {
      const now = await articleApi.article(doc.id, false);
      const before = shown[lang] ?? "";
      const beforeHash = now.hash[lang] ?? "";
      const r = await articleApi.putText(doc.id, lang, text, beforeHash);
      setHistory(false);
      await load();
      toast.change("The version was restored", async () => {
        await articleApi.putText(doc.id, lang, before, r.hash);
        await load();
      });
    } catch (e) {
      toast.toast({ text: `The version was not restored: ${errorText(e)}`, tone: "error" });
    }
  };

  const people = usePeople();
  const companies = useCompanies();

  if (error) {
    return (
      <div className="sales-page content-editor">
        <ErrorState text={`The article could not be loaded: ${error}`} onRetry={() => void load()} />
      </div>
    );
  }
  if (!doc) {
    return (
      <div className="sales-page content-editor" aria-busy="true">
        <Skeleton shape="text" delay={0} />
      </div>
    );
  }

  const langs = editorLangs(doc.langs);
  const exists = has(lang);
  const text = shown[lang] ?? "";
  const comments = commentsOf(doc.comments, lang);
  const allComments = doc.comments.filter((c) => c.lang === lang);
  const openCount = doc.comments.filter((c) => c.status === "open").length;
  const busy = !!doc.task;
  const otherLangs = doc.langs.filter((l) => l !== lang);
  const side = parallel && parallel !== lang && doc.langs.includes(parallel) ? parallel : "";
  const lastDone = [...doc.tasks].filter((t) => t.status === "done" || t.status === "cancelled").sort((a, b) => (b.done_at ?? "").localeCompare(a.done_at ?? ""))[0];
  const mainText = doc.langs.includes("ru") ? "ru" : doc.langs[0];
  // The article's title belongs to its main version; another language's
  // tab shows that version's own title line.
  const ownTitle = !mainText || lang === mainText || lang === "opennet";
  const editable = canWrite && exists && !conflict;
  const peopleOptions = (people.rows ?? []).map((p) => ({ value: p.id, label: p.name }));
  const companyOptions = (companies.rows ?? []).map((c) => ({ value: c.id, label: c.name }));
  for (const f of doc.for) {
    const opts = f.kind === "person" ? peopleOptions : companyOptions;
    if (!opts.some((o) => o.value === f.id)) {
      opts.push({ value: f.id, label: f.name });
    }
  }
  const forPeople = doc.for.filter((f) => f.kind === "person").map((f) => f.id);
  const forCompanies = doc.for.filter((f) => f.kind === "company").map((f) => f.id);

  let body: ReactNode;
  if (exists) {
    body = (
      <div
        key={`${lang}:${drawn}`}
        ref={editor}
        className="ce-doc"
        lang={lang === "opennet" ? "ru" : lang}
        role="textbox"
        aria-multiline="true"
        aria-label={`${langLabel(lang)} text`}
        contentEditable={editable ? "plaintext-only" : false}
        suppressContentEditableWarning
        spellCheck
        tabIndex={0}
        onInput={() => {
          dirty.current = true;
          setSave("unsaved");
          window.clearTimeout(timer.current);
          timer.current = window.setTimeout(() => void flush(), SAVE_DELAY);
        }}
        onBlur={(e) => {
          const to = e.relatedTarget as HTMLElement | null;
          if (to && (editor.current?.contains(to) || to.closest(".ce-cmt-float"))) {
            return;
          }
          if (dirty.current) {
            void flush().then(() => redraw());
          } else {
            redraw();
          }
        }}
        onPaste={(e) => {
          if (!editable) {
            return;
          }
          const sel = document.getSelection();
          if (takeFiles(e.clipboardData?.files, sel && sel.rangeCount ? sel.getRangeAt(0).cloneRange() : null)) {
            e.preventDefault();
          }
        }}
        onDragOver={(e) => {
          if (editable && Array.from(e.dataTransfer?.items ?? []).some((i) => i.kind === "file")) {
            e.preventDefault();
          }
        }}
        onDrop={(e) => {
          if (!editable) {
            return;
          }
          const pos = document.caretRangeFromPoint?.(e.clientX, e.clientY) ?? null;
          if (takeFiles(e.dataTransfer?.files, pos)) {
            e.preventDefault();
          }
        }}
      >
        <Blocks articleId={doc.id} text={text} comments={comments} />
      </div>
    );
  } else if (lang !== "opennet" && doc.local?.[lang]) {
    const files = Object.entries(doc.local).filter(([l, f]) => f && l !== "opennet" && !has(l));
    body = (
      <div className="ce-doc ce-empty ce-local">
        <p>The {langLabel(lang)} text is not in aemarket yet: it is kept in the project folder.</p>
        <ul className="ce-local-files" aria-label="Where the text is">
          {files.map(([l, f]) => (
            <li key={l}>
              {langLabel(l)}: <code>{f}</code>
            </li>
          ))}
        </ul>
        <p className="sales-muted">The folder sync copies the text here once it finds the file. Sync from the folder asks Claude on the computer with the project folders to copy it now, finding the file if its folder moved.</p>
        {canWrite && (
          <>
            <div className="ce-row">
              <button type="button" className="ui-btn ui-btn-primary" disabled={busy || sending} onClick={() => void sendTask({ kind: "sync_local" }, "Copying the text from the folder was ordered")}>
                Sync from the folder
              </button>
            </div>
            <label className="ce-label" htmlFor="ce-paste">
              Or paste the {langLabel(lang)} text
            </label>
            <textarea id="ce-paste" className="ui-input ce-textarea" rows={6} value={pasted} onChange={(e) => setPasted(e.target.value)} placeholder="The article in Markdown, starting with its title" />
            <div className="ce-row">
              <button type="button" className="ui-btn" disabled={!pasted.trim()} onClick={() => void savePasted()}>
                Save the pasted text
              </button>
            </div>
          </>
        )}
        {doc.note && <p className="sales-muted">Roadmap note: {doc.note}</p>}
      </div>
    );
  } else if (lang === "opennet") {
    body = (
      <div className="ce-doc ce-empty">
        <p>There is no OpenNet news item yet.</p>
        <p className="sales-muted">
          OpenNet takes a short news item in Russian, in the third person, with a link to the source and in its own markup: <code>[[address text]]</code> is a link, <code>** </code> a list item and <code>++ </code> a subheading.
        </p>
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || sending || !mainText} onClick={() => void sendTask({ kind: "opennet" }, "The OpenNet news item was ordered")}>
            Make the OpenNet news item
          </button>
        )}
        {!mainText && <p className="sales-muted">The news item is made from the article: write the article first.</p>}
      </div>
    );
  } else if (doc.langs.some((l) => l !== "opennet")) {
    body = (
      <div className="ce-doc ce-empty">
        <p>There is no {langLabel(lang)} version yet.</p>
        {canWrite && (
          <>
            <label className="ce-check">
              <input type="checkbox" checked={retake} onChange={(e) => setRetake(e.target.checked)} /> Retake the screenshots for the {langLabel(lang)} version
            </label>
            <button type="button" className="ui-btn ui-btn-primary" disabled={busy || sending} onClick={() => void sendTask({ kind: "translate", to: lang, retake }, `The ${langLabel(lang)} translation was ordered`)}>
              Translate into {langLabel(lang)}
            </button>
          </>
        )}
      </div>
    );
  } else {
    body = (
      <div className="ce-doc ce-empty">
        <p>There is no draft yet.</p>
        {doc.note && <p className="sales-muted">{doc.note}</p>}
        {canWrite && (
          <>
            <label className="ce-label" htmlFor="ce-draft">
              Wishes for the draft
            </label>
            <textarea id="ce-draft" className="ui-input ce-textarea" rows={3} value={wishes} onChange={(e) => setWishes(e.target.value)} placeholder="What the article is about, for whom, what it must show" />
            <button type="button" className="ui-btn ui-btn-primary" disabled={busy || sending} onClick={() => void sendTask({ kind: "draft", to: lang, wishes }, "The draft was ordered")}>
              Write a draft
            </button>
          </>
        )}
      </div>
    );
  }

  const fs = findings[lang] ?? [];
  const stageValue = doc.set_stage ?? "";

  return (
    <div className="sales-page content-editor" data-fb="content.editor">
      <div className="ce-head">
        <a
          className="ui-btn ui-btn-ghost"
          href={contentHref("articles")}
          onClick={(e) => {
            e.preventDefault();
            void flush();
            navigate(contentHref("articles"));
          }}
        >
          <Icon name="chevron-left" size={14} /> All articles
        </a>
        <div className="ce-title">
          {ownTitle ? (
          <input
            className="ce-title-input"
            aria-label="Title"
            defaultValue={doc.title}
            key={doc.title}
            readOnly={!canWrite}
            onBlur={(e) => {
              const t = e.target.value.trim();
              if (t && t !== doc.title) {
                void patch({ title: t }, "Title changed");
              } else {
                e.target.value = doc.title;
              }
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                (e.target as HTMLInputElement).blur();
              }
            }}
          />
          ) : (
            <input
              className="ce-title-input"
              aria-label={`Title of the ${langLabel(lang)} version`}
              value={versionTitle(text)}
              placeholder={exists ? `The ${langLabel(lang)} text has no title line yet` : `No ${langLabel(lang)} version yet`}
              readOnly
              title={`The ${langLabel(lang)} title is the first line of the ${langLabel(lang)} text; change it there.`}
            />
          )}
          <span className="sales-muted ce-sub">
            {doc.project || "No project"}
            {doc.local?.[lang] ? ` · ${doc.local[lang]}` : ""}
          </span>
        </div>
        <div className="ce-langs" role="tablist" aria-label="Language versions">
          {langs.map((l) => (
            <button key={l} type="button" role="tab" aria-selected={l === lang} className={`ce-lang${l === lang ? " ce-on" : ""}`} onClick={() => switchLang(l)} title={has(l) ? `${langLabel(l)} version` : `No ${langLabel(l)} version yet`}>
              {langShort(l)}
              {!has(l) && " +"}
            </button>
          ))}
        </div>
        <label className="ce-stage">
          <span className="ce-sr-only">Stage</span>
          <select
            className="ui-input"
            value={stageValue}
            disabled={!canWrite}
            onChange={(e) => void patch({ stage: e.target.value }, e.target.value ? `Stage set to ${stageLabel(e.target.value)}` : "The stage follows the article again")}
            title="The article's stage"
          >
            <option value="">Automatic: {stageLabel(doc.stage)}</option>
            {SETTABLE_STAGES.map((s) => (
              <option key={s} value={s}>
                {stageLabel(s)}
              </option>
            ))}
          </select>
        </label>
        <span className="ce-save sales-muted" role="status" aria-live="polite">
          {{ "": "", unsaved: "Not saved yet", saving: "Saving…", saved: "Saved", failed: "Not saved", reloaded: "Updated with the newer text" }[save]}
        </span>
        <div className="ce-actions">
          {otherLangs.length > 0 && exists && (
            <label className="ce-side-pick">
              <span className="ce-sr-only">Show another version side by side</span>
              <select
                className="ui-input"
                value={side}
                onChange={(e) => {
                  setParallel(e.target.value);
                  setQuery({ side: e.target.value || undefined });
                }}
              >
                <option value="">One version</option>
                {otherLangs.map((l) => (
                  <option key={l} value={l}>
                    Side by side with {langShort(l)}
                  </option>
                ))}
              </select>
            </label>
          )}
          {exists && (
            <button type="button" className="ui-btn" onClick={() => void flush().then(() => setHistory("open"))}>
              <Icon name="clock" size={14} /> History
            </button>
          )}
          {canWrite && (
            <button
              type="button"
              className={`ui-btn${panel === "announce" ? " ce-on" : ""}`}
              aria-expanded={panel === "announce"}
              title="Describe the posts you want, and Claude drafts them; nothing is published"
              onClick={() => setPanel(panel === "announce" ? "" : "announce")}
            >
              Ask Claude for posts
            </button>
          )}
          {canWrite && exists && (
            <button
              type="button"
              className={`ui-btn ui-btn-primary${panel === "publish" ? " ce-on" : ""}`}
              aria-expanded={panel === "publish"}
              title="Choose the networks and see each post in its own format before it goes out"
              onClick={() => (panel === "publish" ? setPanel("") : void flush().then(() => setPanel("publish")))}
            >
              Publish…
            </button>
          )}
          <button type="button" className={`ui-btn${panel === "about" ? " ce-on" : ""}`} aria-expanded={panel === "about"} onClick={() => setPanel(panel === "about" ? "" : "about")}>
            About the article
          </button>
        </div>
      </div>

      {panel === "publish" && canWrite && exists && (
        <div className="ce-panel">
          <PublishPanel
            articleId={doc.id}
            lang={lang}
            original={text}
            sourceHash={base.current[lang] ?? ""}
            onClose={() => setPanel("")}
            onCreated={(vs) => toast.toast({ text: vs.length === 1 ? "One post was drafted from this version." : `${vs.length} posts were drafted from this version.`, ms: 3000 })}
          />
        </div>
      )}

      {panel === "announce" && canWrite && (
        <div className="ce-panel">
          <p className="sales-muted ce-ann-what">
            Claude drafts a Telegram post, an English LinkedIn post and a short X post about this article from what you write here, and leaves them in its note when the task is done. Nothing is published. To choose the networks and see each post in its own format, use Publish…
          </p>
          <label className="ce-label" htmlFor="ce-ann">
            What the posts should say
          </label>
          <textarea id="ce-ann" className="ui-input ce-textarea" rows={3} value={wishes} onChange={(e) => setWishes(e.target.value)} placeholder="Tone, accents, for whom, what must be mentioned" />
          <div className="ce-row">
            <button type="button" className="ui-btn ui-btn-primary" disabled={busy || sending || !mainText} onClick={() => void sendTask({ kind: "announce", wishes }, "The posts were asked of Claude")}>
              Ask Claude for posts
            </button>
            <button type="button" className="ui-btn ui-btn-ghost" onClick={() => setPanel("")}>
              Close
            </button>
          </div>
        </div>
      )}

      {panel === "about" && (
        <div className="ce-panel ce-about">
          <div className="ui-form-row">
            <span>Project</span>
            <input
              className="ui-input"
              defaultValue={doc.project ?? ""}
              readOnly={!canWrite}
              onBlur={(e) => e.target.value.trim() !== (doc.project ?? "") && void patch({ project: e.target.value.trim() }, "Project changed")}
            />
          </div>
          <div className="ui-form-row">
            <span>Roadmap note</span>
            <textarea className="ui-input ce-textarea" rows={2} defaultValue={doc.note ?? ""} readOnly={!canWrite} onBlur={(e) => e.target.value.trim() !== (doc.note ?? "") && void patch({ note: e.target.value }, "Note changed")} />
          </div>
          <div className="ui-form-row">
            <span>For people</span>
            <MultiSelect label="For people" options={peopleOptions} value={forPeople} disabled={!canWrite} onChange={(v) => void patch({ for: { people: v, companies: forCompanies } }, "The people changed")} />
          </div>
          <div className="ui-form-row">
            <span>For companies</span>
            <MultiSelect label="For companies" options={companyOptions} value={forCompanies} disabled={!canWrite} onChange={(v) => void patch({ for: { people: forPeople, companies: v } }, "The companies changed")} />
          </div>
          {doc.for.length > 0 && (
            <div className="ui-form-row">
              <span>Open in the CRM</span>
              <span className="ui-chips">
                {doc.for.map((f) => (
                  <a key={`${f.kind}:${f.id}`} className="ui-chip-link" href={crmHref(f.kind === "company" ? "accounts" : "contacts", f.id)}>
                    <Chip icon={f.kind}>{f.name}</Chip>
                  </a>
                ))}
              </span>
            </div>
          )}
          <div className="ui-form-row">
            <span>Canonical</span>
            <Select
              label="Canonical destination"
              options={ARTICLE_DESTINATIONS.map((d) => ({ value: d, label: destinationLabel(d) }))}
              value={doc.canonical || null}
              clearable
              disabled={!canWrite}
              placeholder="No canonical address"
              onChange={(v) => void patch({ canonical: v ?? "" }, v ? `Canonical: ${destinationLabel(v)}` : "No canonical address")}
            />
          </div>
          <fieldset className="ce-pubs">
            <legend>Publications</legend>
            {[...new Set([...ARTICLE_DESTINATIONS, ...doc.publications.map((p) => p.destination)])].map((d) => {
              const url = doc.publications.find((p) => p.destination === d)?.url ?? "";
              return (
                <label key={d} className="ce-pub">
                  <span>{destinationLabel(d)}</span>
                  <input
                    className="ui-input"
                    type="url"
                    placeholder="Address of the publication"
                    defaultValue={url}
                    readOnly={!canWrite}
                    onBlur={async (e) => {
                      const v = e.target.value.trim();
                      if (v === url) {
                        return;
                      }
                      try {
                        const a = await articleApi.publication(doc.id, d, v);
                        setDoc((x) => (x ? { ...x, publications: a.publications, stage: a.stage } : x));
                        toast.toast({ text: v ? `Published on ${destinationLabel(d)}` : `The ${destinationLabel(d)} publication was removed`, ms: 2500 });
                      } catch (err) {
                        e.target.value = url;
                        toast.toast({ text: `The publication was not saved: ${errorText(err)}`, tone: "error" });
                      }
                    }}
                  />
                </label>
              );
            })}
          </fieldset>
        </div>
      )}

      {doc.task ? (
        <div className={`ce-job ce-job-${doc.task.status}`} role="status">
          <Icon name="clock" size={14} />
          <span>
            {doc.task.status === "taken" ? (
              <>
                <b>{whoHas(doc.task)}</b> has the article: {taskWhat(doc.task.kind, doc.tasks.find((t) => t.id === doc.task?.id)?.to)}, since {when(doc.task.taken_at)}.
              </>
            ) : (
              <>
                <b>Waiting for Claude</b> to take the task: {taskWhat(doc.task.kind, doc.tasks.find((t) => t.id === doc.task?.id)?.to)}, sent {when(doc.task.at)}.
              </>
            )}
          </span>
          {canWrite && doc.task.status === "taken" && (
            <button type="button" className="ui-btn ui-btn-ghost" onClick={() => void moveTask("release")}>
              Put back in the queue
            </button>
          )}
          {canWrite && (
            <button type="button" className="ui-btn ui-btn-ghost" onClick={() => void moveTask("cancel")}>
              Cancel the task
            </button>
          )}
        </div>
      ) : (
        lastDone && (
          <div className="ce-job sales-muted">
            Last task: {taskWhat(lastDone.kind, lastDone.to)}, {lastDone.status === "done" ? "done" : "cancelled"} {when(lastDone.done_at)}
            {lastDone.session ? ` by Claude (${lastDone.session})` : ""}.{lastDone.note ? ` ${lastDone.note}` : ""}
            {lastDone.status === "done" && lastDone.session && (
              <button type="button" className="ui-btn ui-btn-small" onClick={() => void flush().then(() => setHistory("claude"))}>
                Show the changes
              </button>
            )}
          </div>
        )
      )}

      {conflict && (
        <div className="ce-conflict" role="alert">
          <p>
            The text was saved by someone else while you were editing: by Claude, the sync with the project folder or another editor. Yours is not saved yet.
          </p>
          <div className="ce-row">
            <button
              type="button"
              className="ui-btn"
              onClick={() => {
                dirty.current = false;
                setConflict(null);
                void load();
              }}
            >
              Take the saved text
            </button>
            <button type="button" className="ui-btn ui-btn-primary" onClick={() => void flush(true)}>
              Save mine over it
            </button>
          </div>
          <div className="ce-conflict-sides">
            <section aria-label="Your text">
              <h3>Yours, not saved</h3>
              <pre>{conflict.mine}</pre>
            </section>
            <section aria-label="The saved text">
              <h3>Saved</h3>
              <pre>{conflict.theirs}</pre>
            </section>
          </div>
        </div>
      )}

      <div className={`ce-body${side ? " ce-body-side" : ""}`}>
        <div className="ce-main">
          {body}
          {exists && (
            <section className="ce-findings" aria-label="Readiness">
              <h2>Readiness</h2>
              {fs.length === 0 ? (
                <p className="sales-muted">The checks found nothing to look at in this version.</p>
              ) : (
                <ul>
                  {fs.map((f, i) => (
                    <li key={i} className={`ce-finding ce-finding-${f.level}`}>
                      <button type="button" className="ce-finding-line" disabled={!f.line} onClick={() => f.line && jumpLine(f.line)} aria-label={f.line ? `Go to line ${f.line}` : undefined}>
                        {f.line ? `Line ${f.line}` : "Whole text"}
                      </button>
                      <span>
                        {f.message}
                        {f.text ? <q className="ce-finding-text">{f.text}</q> : null}
                        {f.destinations?.length ? <span className="sales-muted"> · {f.destinations.map(destinationLabel).join(", ")}</span> : null}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          )}
        </div>
        {side && (
          <div className="ce-parallel" aria-label={`${langLabel(side)} version, for reading`}>
            <div className="ce-doc ce-readonly" lang={side === "opennet" ? "ru" : side}>
              <Blocks articleId={doc.id} text={doc.texts[side]?.text ?? ""} comments={commentsOf(doc.comments, side)} />
            </div>
          </div>
        )}
        <aside className="ce-side" aria-label="Comments">
          {canWrite && (
            <button type="button" className="ui-btn ui-btn-primary ce-wide" disabled={!openCount || busy || sending} onClick={() => void sendTask({ kind: "comments" }, "The comments were sent to Claude")}>
              Send the comments to Claude{openCount ? ` (${openCount})` : ""}
            </button>
          )}
          <p className="sales-muted ce-small">Select a fragment of the text to comment on it. The text can be edited in place and saves itself.</p>
          <div className="ce-comments">
            {allComments.length === 0 ? (
              <p className="sales-muted ce-small">No comments on this version.</p>
            ) : (
              [...allComments].reverse().map((c) => (
                <div key={c.id} className={`ce-c ce-c-${c.status}`}>
                  <button type="button" className="ce-c-quote" onClick={() => jump(c.id)} title="Show the fragment">
                    «{c.quote.length > 140 ? `${c.quote.slice(0, 140)}…` : c.quote}»
                  </button>
                  <div className="ce-c-text">{c.text}</div>
                  {c.reply && <div className="ce-c-reply">Claude: {c.reply}</div>}
                  <div className="ce-c-meta">
                    <span>{{ open: "New", sent: "Sent, waiting for Claude", done: "Resolved" }[c.status]}</span>
                    {canWrite && (
                      <button type="button" className="ui-btn ui-btn-ghost" aria-label="Delete the comment" title="Delete" onClick={() => void deleteComment(c.id)}>
                        <Icon name="trash" size={14} />
                      </button>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        </aside>
      </div>

      {canWrite && exists && pending && !commenting && (
        <div className="ce-cmt-float" style={{ left: Math.min(pending.x, window.innerWidth - 180), top: Math.min(pending.y, window.innerHeight - 48) }}>
          <button
            type="button"
            className="ui-btn ui-btn-primary"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setCommenting(pending);
              setCommentText("");
            }}
          >
            Comment
          </button>
        </div>
      )}
      {commenting && (
        <div className="ce-cmt-float ce-cmt-box" style={{ left: Math.min(commenting.x, window.innerWidth - 380), top: Math.min(commenting.y, window.innerHeight - 220) }} role="dialog" aria-label="New comment">
          <div className="ce-c-quote">«{commenting.quote.length > 200 ? `${commenting.quote.slice(0, 200)}…` : commenting.quote}»</div>
          <textarea
            className="ui-input ce-textarea"
            rows={3}
            autoFocus
            aria-label="What to change"
            placeholder="What to change"
            value={commentText}
            onChange={(e) => setCommentText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                void saveComment();
              }
              if (e.key === "Escape") {
                e.stopPropagation();
                setCommenting(null);
                setPending(null);
              }
            }}
          />
          <div className="ce-row">
            <button type="button" className="ui-btn ui-btn-primary" disabled={!commentText.trim()} onClick={() => void saveComment()}>
              Save
            </button>
            <button type="button" className="ui-btn ui-btn-ghost" onClick={() => {
                setCommenting(null);
                setPending(null);
              }}>
              Cancel
            </button>
          </div>
        </div>
      )}
      {picture && <AltDialog file={picture.file} onClose={() => setPicture(null)} onDone={(alt) => void addPicture(alt)} />}
      {history && <HistoryDialog article={doc} lang={lang} current={base.current[lang] ?? ""} canWrite={canWrite} onRestore={restore} onClose={() => setHistory(false)} pick={history === "claude" ? "claude" : undefined} />}
    </div>
  );
}
