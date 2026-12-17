// Typed clients of the publishing routes under /api/content/
// (docs/design/content.md, "REST"). The Content screens read through these,
// never through /api/state.

import { request } from "../api";
import type {
  Account,
  AccountView,
  BrowserJob,
  Calendar,
  Check,
  DestInfo,
  Destination,
  Media,
  Part,
  Slot,
  UploadState,
  Variant,
  VariantView,
  Video,
} from "./types";
import type { K8sPreview } from "./k8sblog";

/** K8sPreviewView: the Kubernetes blog panel of a k8s_blog variant, with
 *  the article's hold_until_k8s. */
export interface K8sPreviewView {
  preview: K8sPreview;
  hold: { pending: boolean; blog?: string; pr?: string; published_url?: string };
}

const BASE = "/api/content";
const enc = encodeURIComponent;

function qs(params: Record<string, string | undefined>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== "") {
      u.set(k, v);
    }
  }
  const s = u.toString();
  return s ? `?${s}` : "";
}

export interface VariantFilter {
  article_id?: string;
  video_id?: string;
  destination?: string;
  account_id?: string;
  status?: string;
  from?: string;
  to?: string;
}

export interface VariantInput {
  article_id?: string;
  video_id?: string;
  destination?: Destination;
  account_id?: string;
  lang?: string;
  title?: string;
  parts?: Part[];
  fields?: Record<string, string>;
  first_comment?: string;
  scheduled_at?: string;
  original?: string;
  source_hash?: string;
}

export interface BatchInput {
  article_id?: string;
  video_id?: string;
  lang?: string;
  original?: string;
  source_hash?: string;
  targets: { destination: Destination; account_id?: string }[];
}

export interface WriteResult {
  task_id?: string;
  /** hook: false when the Claude task queue is not connected yet. */
  hook: boolean;
}

export const contentApi = {
  destinations: () => request<{ destinations: DestInfo[]; rules?: unknown }>("GET", `${BASE}/destinations`),

  variants: (f: VariantFilter = {}) => request<{ variants: VariantView[] }>("GET", `${BASE}/variants${qs({ ...f })}`).then((r) => r.variants ?? []),
  variant: (id: string) => request<VariantView>("GET", `${BASE}/variants/${enc(id)}`),
  createVariant: (in_: VariantInput) => request<VariantView>("POST", `${BASE}/variants`, in_),
  batch: (in_: BatchInput) => request<{ variants: VariantView[] }>("POST", `${BASE}/variants/batch`, in_).then((r) => r.variants ?? []),
  patchVariant: (id: string, in_: VariantInput) => request<VariantView>("PATCH", `${BASE}/variants/${enc(id)}`, in_),
  deleteVariant: (id: string) => request<void>("DELETE", `${BASE}/variants/${enc(id)}`),
  submit: (id: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/submit`, {}),
  approve: (id: string, hash: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/approve`, { hash }),
  unapprove: (id: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/unapprove`, {}),
  schedule: (id: string, scheduledAt: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/schedule`, { scheduled_at: scheduledAt }),
  retry: (id: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/retry`, {}),
  markPublished: (id: string, url: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/published`, { url }),
  reset: (id: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/reset`, {}),
  k8sPreview: (id: string) => request<K8sPreviewView>("GET", `${BASE}/variants/${enc(id)}/k8s_preview`),
  prepare: (id: string) => request<VariantView>("POST", `${BASE}/variants/${enc(id)}/prepare`, {}),
  write: (articleId: string, variantIds: string[]) => request<WriteResult>("POST", `${BASE}/variants/write`, { article_id: articleId, variant_ids: variantIds }),
  checks: (variant: Partial<Variant>) => request<{ checks: Check[]; x_cost_usd?: number }>("POST", `${BASE}/checks`, { variant }),
  calendar: (from: string, to: string) => request<Calendar>("GET", `${BASE}/calendar${qs({ from, to })}`),

  videos: () => request<{ videos: Video[] }>("GET", `${BASE}/videos`).then((r) => r.videos ?? []),
  video: (id: string) => request<Video>("GET", `${BASE}/videos/${enc(id)}`),
  createVideo: (v: Partial<Video>) => request<Video>("POST", `${BASE}/videos`, v),
  patchVideo: (id: string, v: Partial<Video>) => request<Video>("PATCH", `${BASE}/videos/${enc(id)}`, v),
  deleteVideo: (id: string) => request<void>("DELETE", `${BASE}/videos/${enc(id)}`),
  publishVideo: (id: string, accountId: string, scheduledAt?: string) =>
    request<VariantView>("POST", `${BASE}/videos/${enc(id)}/publish`, { account_id: accountId, scheduled_at: scheduledAt }),

  accounts: () => request<{ accounts: AccountView[] }>("GET", `${BASE}/accounts`).then((r) => r.accounts ?? []),
  connect: (d: Destination, instance?: string) => request<{ url: string }>("POST", `${BASE}/accounts/connect/${enc(d)}`, { instance }),
  connectToken: (d: Destination, values: Record<string, string>) => request<AccountView>("POST", `${BASE}/accounts/token/${enc(d)}`, { values }),
  connectBrowser: (d: Destination, name: string) => request<AccountView>("POST", `${BASE}/accounts/browser/${enc(d)}`, { name }),
  patchAccount: (id: string, in_: { name?: string; slots?: Slot[]; premium?: boolean }) => request<AccountView>("PATCH", `${BASE}/accounts/${enc(id)}`, in_),
  deleteAccount: (id: string) => request<void>("DELETE", `${BASE}/accounts/${enc(id)}`),
  refreshAccount: (id: string) => request<AccountView>("POST", `${BASE}/accounts/${enc(id)}/refresh`, {}),

  browserJobs: (f: { variant_id?: string; account_id?: string } = {}) =>
    request<{ jobs: BrowserJob[] }>("GET", `${BASE}/browser/jobs${qs(f)}`).then((r) => r.jobs ?? []),
  browserView: () => request<{ url: string; available: boolean }>("GET", `${BASE}/browser/view`),
};

/** mediaUrl: where the browser reads a blob for a preview. */
export function mediaUrl(sha: string): string {
  return `${BASE}/media/${enc(sha)}`;
}

/** BROWSER_VIEW: the noVNC page the server proxies behind the admin
 *  sign-in. noVNC opens its websocket at `path` relative to the host, so
 *  behind the /content/browser-view/ prefix it must be told the prefixed
 *  websockify path. */
export const BROWSER_VIEW_BASE = "/content/browser-view/";
export const BROWSER_VIEW_URL = `${BROWSER_VIEW_BASE}vnc.html?autoconnect=1&resize=scale&reconnect=1&path=${enc("content/browser-view/websockify")}`;

export type AccountRef = Pick<Account, "id" | "name" | "destination" | "handle">;

// ---- resumable uploads ----

/** CHUNK: the size of one upload request. */
export const CHUNK = 8 * 1024 * 1024;

/** nextChunk: the byte range [start, end) to send after offset, or null when done. Pure. */
export function nextChunk(offset: number, size: number, chunk = CHUNK): { start: number; end: number } | null {
  if (offset >= size) {
    return null;
  }
  return { start: offset, end: Math.min(size, offset + chunk) };
}

/** contentRange: the Content-Range header of a chunk (end exclusive). Pure. */
export function contentRange(start: number, end: number, size: number): string {
  return `bytes ${start}-${end - 1}/${size}`;
}

/** chunkCount: how many requests a file takes. Pure. */
export function chunkCount(size: number, chunk = CHUNK): number {
  return size === 0 ? 1 : Math.ceil(size / chunk);
}

export interface UploadOptions {
  /** resumeId: an upload started earlier (kept in sessionStorage). */
  resumeId?: string;
  onStart?: (id: string) => void;
  onProgress?: (sent: number, total: number) => void;
  signal?: AbortSignal;
  chunk?: number;
  fetchImpl?: typeof fetch;
}

/** uploadFile sends a file to the blob store in chunks; an upload cut off
 *  (a network error, a reload) resumes from the offset the server has. */
export async function uploadFile(file: Blob & { name?: string }, opts: UploadOptions = {}): Promise<Media> {
  const f = opts.fetchImpl ?? fetch;
  const chunk = opts.chunk ?? CHUNK;
  const size = file.size;
  let state: UploadState | null = null;
  if (opts.resumeId) {
    try {
      state = await request<UploadState>("GET", `${BASE}/uploads/${enc(opts.resumeId)}`, undefined, f);
      if (state.size !== undefined && state.size !== size) {
        state = null;
      }
    } catch {
      state = null;
    }
  }
  if (!state) {
    state = await request<UploadState>("POST", `${BASE}/uploads`, { name: file.name ?? "file", type: file.type || "application/octet-stream", size }, f);
  }
  const id = state.id;
  opts.onStart?.(id);
  let offset = state.offset ?? 0;
  opts.onProgress?.(offset, size);
  let failures = 0;
  for (let c = nextChunk(offset, size, chunk); c; c = nextChunk(offset, size, chunk)) {
    if (opts.signal?.aborted) {
      throw new DOMException("The upload was paused.", "AbortError");
    }
    try {
      const res = await f(`${BASE}/uploads/${enc(id)}`, {
        method: "PUT",
        credentials: "same-origin",
        headers: { "Content-Range": contentRange(c.start, c.end, size), "Content-Type": "application/octet-stream" },
        body: file.slice(c.start, c.end),
        signal: opts.signal,
      });
      if (!res.ok) {
        throw new Error(`The server refused a part of the file (${res.status}).`);
      }
      const ans = (await res.json()) as { offset: number };
      offset = ans.offset;
      failures = 0;
    } catch (e) {
      if (opts.signal?.aborted || (e instanceof DOMException && e.name === "AbortError")) {
        throw e;
      }
      failures++;
      if (failures > 3) {
        throw e;
      }
      // Ask where the server stopped and go on from there.
      const st = await request<UploadState>("GET", `${BASE}/uploads/${enc(id)}`, undefined, f);
      offset = st.offset;
    }
    opts.onProgress?.(offset, size);
  }
  return request<Media>("POST", `${BASE}/uploads/${enc(id)}/finish`, {}, f);
}

/** imageSize reads an image file's pixel size in the browser. */
export function imageSize(file: Blob): Promise<{ width: number; height: number } | null> {
  if (!file.type.startsWith("image/") || typeof Image === "undefined") {
    return Promise.resolve(null);
  }
  return new Promise((resolve) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      resolve({ width: img.naturalWidth, height: img.naturalHeight });
      URL.revokeObjectURL(url);
    };
    img.onerror = () => {
      resolve(null);
      URL.revokeObjectURL(url);
    };
    img.src = url;
  });
}
