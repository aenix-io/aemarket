// The typed client of the article routes (/api/content/articles and
// /api/content/tasks). Errors are SalesErrors: a save refused because the
// text changed meanwhile has the code textChanged.

import { problemOf, request, SalesError } from "../api";
import type { ArticleInput, ArticlePatch, ArticleSummary, ArticleView, Comment, Image, Task, TaskInput, TextResult, TextVersion } from "./articleTypes";

const enc = encodeURIComponent;
const art = (id: string) => `/api/content/articles/${enc(id)}`;

/** ContentTaskView: a task with its article's title and its full text. */
export interface ContentTaskView extends Task {
  title: string;
  project?: string;
  local?: Record<string, string>;
  body?: string;
}

/** imageUrl: where the editor loads an article's picture from; the name
 *  goes in the query, where a "../" survives. */
export function imageUrl(id: string, name: string): string {
  return `${art(id)}/image?name=${enc(name)}`;
}

export const articleApi = {
  articles: (q: { stage?: string; project?: string; for?: string; q?: string } = {}) => {
    const p = new URLSearchParams(Object.entries(q).filter(([, v]) => !!v) as [string, string][]).toString();
    return request<ArticleSummary[]>("GET", `/api/content/articles${p ? `?${p}` : ""}`).then((v) => v ?? []);
  },
  article: (id: string, withText = true) => request<ArticleView>("GET", `${art(id)}${withText ? "" : "?text=0"}`),
  create: (in_: ArticleInput) => request<ArticleView>("POST", "/api/content/articles", in_),
  update: (id: string, p: ArticlePatch) => request<ArticleView>("PATCH", art(id), p),
  remove: (id: string) => request<void>("DELETE", art(id)),
  putText: (id: string, lang: string, text: string, base: string) => request<TextResult>("PUT", `${art(id)}/texts/${enc(lang)}`, { text, base }),
  deleteText: (id: string, lang: string, base: string) => request<void>("DELETE", `${art(id)}/texts/${enc(lang)}?base=${enc(base)}`),
  history: (id: string, lang: string, limit = 50) => request<TextVersion[]>("GET", `${art(id)}/texts/${enc(lang)}/history?limit=${limit}`).then((v) => v ?? []),
  version: (id: string, lang: string, commit: string) => request<{ text: string; hash: string }>("GET", `${art(id)}/texts/${enc(lang)}/history/${enc(commit)}`),
  comment: (id: string, c: { lang: string; quote: string; before?: string; text: string }) => request<Comment>("POST", `${art(id)}/comments`, c),
  deleteComment: (id: string, cid: string) => request<void>("DELETE", `${art(id)}/comments/${enc(cid)}`),
  resolve: (id: string, ids: string[], note = "") => request<{ resolved: number }>("POST", `${art(id)}/resolve`, { ids, note }),
  publication: (id: string, destination: string, url: string) => request<ArticleView>("POST", `${art(id)}/publications`, { destination, url }),
  task: (id: string, t: TaskInput) => request<ContentTaskView>("POST", `${art(id)}/tasks`, t),
  tasks: (status = "", article = "") => request<ContentTaskView[]>("GET", `/api/content/tasks?status=${enc(status)}&article=${enc(article)}`).then((v) => v ?? []),
  moveTask: (taskId: string, move: "take" | "release" | "done" | "cancel", body: { session?: string; via?: string; note?: string } = {}) =>
    request<ContentTaskView>("POST", `/api/content/tasks/${enc(taskId)}/${move}`, body),
  setAlt: (id: string, name: string, alt: string) => request<Image>("PATCH", `${art(id)}/image?name=${enc(name)}`, { alt }),
  /** upload stores a pasted or dropped picture; the server names it img/NN. */
  async upload(id: string, file: Blob, alt: string, name = ""): Promise<{ name: string; image: Image }> {
    const form = new FormData();
    form.append("file", file, file instanceof File ? file.name : "picture");
    form.append("alt", alt);
    if (name) {
      form.append("name", name);
    }
    let res: Response;
    try {
      res = await fetch(`${art(id)}/images`, { method: "POST", body: form, credentials: "same-origin", headers: { Accept: "application/json" } });
    } catch (e) {
      throw new SalesError(0, "Network error", e instanceof Error ? e.message : "The server did not answer.", "network");
    }
    const text = await res.text();
    if (!res.ok) {
      throw problemOf(res.status, res.statusText, text);
    }
    return JSON.parse(text) as { name: string; image: Image };
  },
};
