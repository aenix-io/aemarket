// The fetch wrapper for /api: JSON in and out, problem+json errors
// turned into a SalesError whose `detail` is what a toast shows.

import type {
  CompanyInput,
  ContentInput,
  ContentPiece,
  Feedback,
  FeedbackInput,
  ScorePoint,
  EventInput,
  ImportInput,
  ImportResult,
  Exclusion,
  Person,
  MoveInput,
  PassInput,
  PersonInput,
  PipelineReport,
  PrepItem,
  Snooze,
  Progress,
  ProgressActivity,
  PushInput,
  PushResult,
  SalesState,
  Settings,
  SignalInput,
  Touch,
  TouchInput,
  AttributionReport,
  Draft,
  EnrolResult,
  DraftInput,
  MailboxView,
  Playbook,
  PlaybookCheck,
  PlanItem,
  SendResult,
  Template,
  Me,
  Directory,
} from "./types";

import { humanError } from "./errors";

export class SalesError extends Error {
  readonly status: number;
  readonly title: string;
  /** detail: the sentence people read (errors.ts humanError). */
  readonly detail: string;
  readonly code: string;
  /** raw and debug: the server's own detail and its technical part, for
   *  the administrators' "Technical details". */
  readonly raw: string;
  readonly debug: string;
  /** body is the whole problem object, for codes that carry more (a 409
   *  recordChanged carries the current record). */
  readonly body?: Record<string, unknown>;

  constructor(status: number, title: string, detail: string, code: string, debug = "", body?: Record<string, unknown>) {
    const human = humanError(status, code, detail);
    super(human || title || `HTTP ${status}`);
    this.name = "SalesError";
    this.status = status;
    this.title = title;
    this.detail = human;
    this.code = code;
    this.raw = detail;
    this.debug = debug;
    this.body = body;
  }
}

/** problemOf: the error a failed response stands for — its problem+json when
 *  it carries one, else the status line. */
export function problemOf(status: number, statusText: string, body: string): SalesError {
  try {
    const p = JSON.parse(body) as { title?: unknown; detail?: unknown; code?: unknown; debug?: unknown };
    if (p && typeof p === "object") {
      const title = typeof p.title === "string" ? p.title : statusText;
      const detail = typeof p.detail === "string" && p.detail ? p.detail : "";
      const code = typeof p.code === "string" ? p.code : "";
      const debug = typeof p.debug === "string" ? p.debug : "";
      return new SalesError(status, title, detail, code, debug, p as Record<string, unknown>);
    }
  } catch {
    // not JSON
  }
  const text = body.trim().slice(0, 200);
  return new SalesError(status, statusText, "", "", text);
}

type Fetch = typeof fetch;

/** STATE_TIMEOUT_MS: how long the UI waits for GET /api/state before it says so and offers a retry. */
export const STATE_TIMEOUT_MS = 30_000;

/** timeoutError: what a request that ran out of time throws. */
function timeoutError(ms: number): SalesError {
  return new SalesError(0, "Timed out", `The server did not answer within ${Math.round(ms / 1000)} seconds.`, "timeout", `no answer in ${ms} ms`);
}

/** request: one call to the API. With timeoutMs, a call whose answer has not
 *  started by then is aborted and throws a "timeout" SalesError. Once the
 *  headers are in, the body may take as long as the link needs: on a slow
 *  connection the state is still on its way, not lost. */
export async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  fetchImpl: Fetch = fetch,
  timeoutMs?: number,
): Promise<T> {
  const init: RequestInit = { method, headers: { Accept: "application/json" }, credentials: "same-origin" };
  // A delete may be committed as the page closes (the undo window of a
  // soft delete ends then): keepalive lets it finish after the page is gone.
  if (method === "DELETE" && body === undefined) {
    init.keepalive = true;
  }
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers = { ...init.headers, "Content-Type": "application/json" };
  }
  const abort = timeoutMs ? new AbortController() : null;
  let timedOut = false;
  const timer = abort
    ? setTimeout(() => {
        timedOut = true;
        abort.abort();
      }, timeoutMs)
    : undefined;
  if (abort) {
    init.signal = abort.signal;
  }
  try {
    let res: Response;
    try {
      res = await fetchImpl(path, init);
    } catch (e) {
      if (timedOut) {
        throw timeoutError(timeoutMs ?? 0);
      }
      throw new SalesError(0, "Network error", "", "network", e instanceof Error ? e.message : "");
    }
    if (timer !== undefined) {
      clearTimeout(timer);
    }
    let text: string;
    try {
      text = await res.text();
    } catch (e) {
      if (timedOut) {
        throw timeoutError(timeoutMs ?? 0);
      }
      throw new SalesError(0, "Network error", "", "network", e instanceof Error ? `the answer was cut off: ${e.message}` : "the answer was cut off");
    }
    if (!res.ok) {
      throw problemOf(res.status, res.statusText, text);
    }
    return (text ? JSON.parse(text) : undefined) as T;
  } finally {
    if (timer !== undefined) {
      clearTimeout(timer);
    }
  }
}

/** Tagged: the answer of a tagged read — the data with its ETag, or null
 *  when the server says the copy the client holds (tag) is still current. */
export type Tagged<T> = { data: T; tag: string } | null;

/** requestTagged: a GET that sends the ETag of the copy held, so an
 *  unchanged answer comes back as 304 without a body. The If-None-Match
 *  header keeps the browser's own cache out of it, so the 304 reaches here. */
export async function requestTagged<T>(path: string, tag: string | null, fetchImpl: Fetch = fetch, timeoutMs?: number, priority?: "low" | "high"): Promise<Tagged<T>> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (tag) {
    headers["If-None-Match"] = tag;
  }
  const abort = timeoutMs ? new AbortController() : null;
  let timedOut = false;
  const timer = abort
    ? setTimeout(() => {
        timedOut = true;
        abort.abort();
      }, timeoutMs)
    : undefined;
  try {
    let res: Response;
    try {
      const init: RequestInit & { priority?: "low" | "high" } = { method: "GET", headers, credentials: "same-origin", cache: "no-store", signal: abort?.signal };
      if (priority) {
        init.priority = priority;
      }
      res = await fetchImpl(path, init);
    } catch (e) {
      if (timedOut) {
        throw timeoutError(timeoutMs ?? 0);
      }
      throw new SalesError(0, "Network error", e instanceof Error ? e.message : "The server did not answer.", "network");
    }
    if (timer !== undefined) {
      clearTimeout(timer);
    }
    if (res.status === 304) {
      return null;
    }
    const text = await res.text();
    if (!res.ok) {
      throw problemOf(res.status, res.statusText, text);
    }
    return { data: JSON.parse(text) as T, tag: res.headers.get("ETag") ?? "" };
  } finally {
    if (timer !== undefined) {
      clearTimeout(timer);
    }
  }
}

/** REFOCUS_MIN_MS: returning to the window refetches the state only when the last fetch is at least this old. */
export const REFOCUS_MIN_MS = 60_000;

/** refetchOnFocus: whether coming back to the window should fetch the state again —
 *  not while a fetch is running, and not when the last one started less than minMs ago. Pure. */
export function refetchOnFocus(lastStartedAt: number | null, inFlight: boolean, now: number, minMs = REFOCUS_MIN_MS): boolean {
  if (inFlight) {
    return false;
  }
  return lastStartedAt === null || now - lastStartedAt >= minMs;
}

const enc = encodeURIComponent;

export const salesApi = {
  state: () => request<SalesState>("GET", "/api/state", undefined, fetch, STATE_TIMEOUT_MS).then(normalizeState),
  /** stateTagged: the state unless the copy tagged `tag` is still current (null). */
  stateTagged: (tag: string | null) =>
    requestTagged<SalesState>("/api/state", tag, fetch, STATE_TIMEOUT_MS).then((r) => (r ? { data: normalizeState(r.data), tag: r.tag } : null)),
  me: () => request<Me>("GET", "/api/me", undefined, fetch, STATE_TIMEOUT_MS),
  /** directory: the names, asked for at low priority: a screen's own data
   *  comes first on a slow link, and the names fill in after. */
  directory: (tag: string | null) => requestTagged<Directory>("/api/directory", tag, fetch, STATE_TIMEOUT_MS, "low"),

  createCompany: (body: CompanyInput) => request<unknown>("POST", "/api/companies", body),
  updateCompany: (id: string, body: CompanyInput) => request<unknown>("PATCH", `/api/companies/${enc(id)}`, body),
  deleteCompany: (id: string) => request<unknown>("DELETE", `/api/companies/${enc(id)}`),
  pass: (id: string, body: PassInput) => request<unknown>("POST", `/api/companies/${enc(id)}/pass`, body),
  push: (id: string, body: PushInput) => request<PushResult>("POST", `/api/companies/${enc(id)}/push`, body),

  createPerson: (body: PersonInput) => request<unknown>("POST", "/api/people", body),
  updatePerson: (id: string, body: PersonInput) => request<unknown>("PATCH", `/api/people/${enc(id)}`, body),
  deletePerson: (id: string) => request<unknown>("DELETE", `/api/people/${enc(id)}`),
  movePerson: (id: string, body: MoveInput) => request<unknown>("POST", `/api/people/${enc(id)}/move`, body),
  excludePerson: (id: string, body: { reason: Exclusion["reason"]; note?: string }) =>
    request<Person>("POST", `/api/people/${enc(id)}/exclude`, body),
  restorePerson: (id: string) => request<Person>("POST", `/api/people/${enc(id)}/restore`),
  setPost: (id: string, body: { url: string; about?: string }) => request<Person>("PUT", `/api/people/${enc(id)}/post`, body),
  clearPost: (id: string) => request<Person>("DELETE", `/api/people/${enc(id)}/post`),
  snoozePerson: (id: string, body: { days: number; reason: Snooze["reason"]; note?: string }) =>
    request<Person>("POST", `/api/people/${enc(id)}/snooze`, body),
  unsnoozePerson: (id: string) => request<Person>("POST", `/api/people/${enc(id)}/unsnooze`),
  /** signalToPerson: move a signal that is a person's LinkedIn post into the person's row (the post to comment on); the signal goes. */
  signalToPerson: (signalId: string, personId: string) => request<Person>("POST", `/api/signals/${enc(signalId)}/to-person`, { person_id: personId }),
  /** prepare: mark rows of today's Actions as prepared for someone ("" = each row's owner, else tym83). */
  prepare: (forWho: string, items: PrepItem[]) =>
    request<{ prepared: string[]; skipped: string[] }>("POST", "/api/prepare", { for: forWho, items }),
  unprepare: (items: PrepItem[]) => request<{ prepared: string[]; skipped: string[] }>("DELETE", "/api/prepare", { items }),

  logTouch: (body: TouchInput) => request<Touch>("POST", "/api/touches", body),
  deleteTouch: (id: string) => request<unknown>("DELETE", `/api/touches/${enc(id)}`),

  createSignal: (body: SignalInput) => request<unknown>("POST", "/api/signals", body),
  updateSignal: (id: string, body: Partial<SignalInput>) => request<unknown>("PATCH", `/api/signals/${enc(id)}`, body),
  deleteSignal: (id: string) => request<unknown>("DELETE", `/api/signals/${enc(id)}`),
  linkSignalPerson: (id: string, personId: string) => request<unknown>("POST", `/api/signals/${enc(id)}/person`, { person_id: personId }),
  addTenderBuyer: (id: string) => request<{ company: { id: string; name: string }; created: boolean }>("POST", `/api/signals/${enc(id)}/buyer`),

  createEvent: (body: EventInput) => request<unknown>("POST", "/api/events", body),
  updateEvent: (id: string, body: EventInput) => request<unknown>("PATCH", `/api/events/${enc(id)}`, body),
  deleteEvent: (id: string) => request<unknown>("DELETE", `/api/events/${enc(id)}`),

  updateSettings: (body: Partial<Settings>) => request<unknown>("PATCH", "/api/settings", body),
  importCsv: (body: ImportInput) => request<ImportResult>("POST", "/api/import", body),
  /** progress: the weekly series of a segment ("" = every segment). */
  progress: (segment: string, weeks = 12) =>
    request<Progress>(
      "GET",
      `/api/progress?${new URLSearchParams({ ...(segment ? { segment } : {}), weeks: String(weeks) }).toString()}`,
    ).then(normalizeProgress),
  history: (target: { company_id?: string; person_id?: string }, weeks = 26) =>
    request<ScorePoint[]>(
      "GET",
      `/api/history?${new URLSearchParams({ ...target, weeks: String(weeks) } as Record<string, string>).toString()}`,
    ).then((h) => list(h)),
  createContent: (body: ContentInput) => request<ContentPiece>("POST", "/api/content", body),
  updateContent: (id: string, body: ContentInput) => request<ContentPiece>("PATCH", `/api/content/${enc(id)}`, body),
  deleteContent: (id: string) => request<unknown>("DELETE", `/api/content/${enc(id)}`),
  createFeedback: (body: FeedbackInput) => request<Feedback>("POST", "/api/feedback", body),
  replyFeedback: (id: string, text: string) => request<Feedback>("POST", `/api/feedback/${enc(id)}/replies`, { text }),
  setFeedbackStatus: (id: string, status: Feedback["status"], reply = "") =>
    request<Feedback>("PATCH", `/api/feedback/${enc(id)}`, { status, reply }),
  // ---- v3 ----
  enrichCompany: (id: string, source: string, dryRun = false) =>
    request<{ credits: number; filled: string[]; dry_run: boolean }>("POST", `/api/enrich/companies/${enc(id)}`, { source, dry_run: dryRun }),
  connectMailbox: (email: string) => request<{ url: string }>("POST", "/api/mailboxes/connect", { email }),
  updateMailbox: (id: string, body: { paused?: boolean; daily_cap?: number; name?: string }) =>
    request<MailboxView>("PATCH", `/api/mailboxes/${enc(id)}`, body),
  removeMailbox: (id: string) => request<unknown>("DELETE", `/api/mailboxes/${enc(id)}`),
  refreshMailboxes: () => request<unknown>("POST", "/api/mailboxes/refresh"),
  playbook: (id: string) => request<PlaybookCheck>("GET", `/api/playbooks/${enc(id)}`),
  checkPlaybook: (id: string, yaml: string) => request<PlaybookCheck>("POST", "/api/playbooks/check", { id, yaml }),
  savePlaybook: (id: string, yaml: string) => request<Playbook>("PUT", `/api/playbooks/${enc(id)}`, { yaml }),
  deletePlaybook: (id: string) => request<unknown>("DELETE", `/api/playbooks/${enc(id)}`),
  saveTemplate: (id: string, body: { subject: string; body: string }) => request<Template>("PUT", `/api/templates/${enc(id)}`, body),
  approveTemplate: (id: string) => request<Template>("POST", `/api/templates/${enc(id)}/approve`),
  deleteTemplate: (id: string) => request<unknown>("DELETE", `/api/templates/${enc(id)}`),
  sequence: (company: string, action: "start" | "pause" | "resume" | "switch" | "task-done", body: { playbook?: string; person_id?: string; reason?: string } = {}) =>
    request<unknown>("POST", `/api/sequences/${enc(company)}/${action}`, body),
  tick: () => request<unknown>("POST", "/api/sequences/tick"),
  /** personDeal: "Create deal" for a person without a company of ours. */
  personDeal: (personId: string) => request<{ id: string; title: string }>("POST", `/api/people/${enc(personId)}/deal`, {}),
  attribution: (from: string, to: string, by: "first" | "last") =>
    request<AttributionReport>("GET", `/api/attribution?${new URLSearchParams({ from, to, by })}`),
  /** enrol: start a playbook at the companies named, else at those the
   *  CRM list's filter (query, as /api/crm/companies reads it) selects. */
  enrol: (playbook: string, filter: Record<string, string>, dryRun: boolean, companyIds: string[] = []) =>
    request<EnrolResult>("POST", `/api/sequences/enrol${Object.keys(filter).length ? `?${new URLSearchParams(filter)}` : ""}`, { playbook, dry_run: dryRun, company_ids: companyIds }),
  plan: (days = 7) => request<PlanItem[]>("GET", `/api/sequences/plan?days=${days}`).then((p) => list(p)),
  editDraft: (id: string, body: DraftInput) => request<Draft>("PATCH", `/api/drafts/${enc(id)}`, body),
  approveDraft: (id: string, body: DraftInput = {}) => request<SendResult>("POST", `/api/drafts/${enc(id)}/approve`, body),
  skipDraft: (id: string) => request<Draft>("POST", `/api/drafts/${enc(id)}/skip`),
  devReply: (draftId: string, kind: string, text: string) =>
    request<unknown>("POST", "/api/dev/reply", { draft_id: draftId, kind, text }),
  pipeline: (refresh = false) =>
    request<PipelineReport>("GET", refresh ? "/api/pipeline?refresh=1" : "/api/pipeline"),
};

/** noAccess: the state answer that means this account has no sales seat. */
export function isNoAccess(e: unknown): boolean {
  return e instanceof SalesError && (e.status === 403 || e.status === 404);
}

// ---- tolerance: a list the server left out (or sent as null) is an empty one ----

const list = <T,>(v: readonly T[] | null | undefined): T[] => (Array.isArray(v) ? [...v] : []);

const NO_TARGETS: SalesState["settings"]["weekly_targets"] = { touches: 0, connections: 0, guest_invites: 0, offers: 0, meetings: 0 };

function normalizePerson(p: Person): Person {
  return {
    ...p,
    attention: list(p.attention),
    offer_reasons: list(p.offer_reasons),
    history: p.history ?? undefined,
    guest_invited: !!p.guest_invited,
    category: p.category ?? "other",
    warmth: p.warmth ?? 0,
    interest: p.interest ?? 0,
    size: p.size ?? 25,
    suggest_piece: !!p.suggest_piece,
  };
}

/** normalizeState: the state with every list present, so a screen never
 *  trips over a missing one. Values are the server's; nothing is derived. */
export function normalizeState(s: SalesState): SalesState {
  const today = s.today ?? ({} as SalesState["today"]);
  const settings = s.settings ?? ({} as SalesState["settings"]);
  return {
    ...s,
    settings: {
      ...settings,
      pipedrive: settings.pipedrive ?? {},
      weekly_targets: { ...NO_TARGETS, ...(settings.weekly_targets ?? {}) },
      people_per_company: settings.people_per_company || 4,
      mail: settings.mail ?? { daily_cap: 40, ramp_start: 5, ramp_per_day: 3, warmup_floor: 70 },
      enrichment: settings.enrichment ?? { monthly_credits: 0 },
    },
    companies: list(s.companies).map((c) => ({
      ...c,
      attention: list(c.attention),
      tags: c.tags ?? undefined,
      warmth: c.warmth ?? 0,
      interest: c.interest ?? 0,
      size: c.size ?? 50,
      covered: c.covered ?? 0,
      coverage_target: c.coverage_target ?? 4,
      suggest_piece: !!c.suggest_piece,
    })),
    people: list(s.people).map(normalizePerson),
    excluded_people: list(s.excluded_people).map(normalizePerson),
    touches: list(s.touches),
    signals: list(s.signals),
    events: list(s.events),
    content: list(s.content),
    feedback: list(s.feedback).map((f) => ({ ...f, replies: list(f.replies) })),
    actions: list(s.actions).map((g) => ({ ...g, items: list(g.items).map((i) => ({ ...i, reasons: list(i.reasons) })) })),
    segments: list(s.segments),
    playbooks: list(s.playbooks).map((p) => ({ ...p, roles: list(p.roles), steps: list(p.steps), on: p.on ?? {}, applies_to: p.applies_to ?? {} })),
    templates: list(s.templates),
    sequences: list(s.sequences).map((q) => ({ ...q, history: list(q.history), round: q.round ?? 0 })),
    drafts: list(s.drafts),
    mailboxes: list(s.mailboxes),
    credits: s.credits ?? { budget: 0, spent: 0, left: 0 },
    connectors: s.connectors ?? {
      crm: { configured: false, webhooks: false },
      enrichers: [],
      mail: { configured: false, can_connect: false },
      warmup: { configured: false },
      linkedin: "manual",
    },
    today: {
      ...today,
      batch: list(today.batch),
      ready: list(today.ready),
      quiet: list(today.quiet),
      offers: list(today.offers).map((o) => ({ ...o, reasons: list(o.reasons) })),
    },
  };
}

const NO_ACTIVITY: ProgressActivity = {
  our_touches: 0,
  reactions: 0,
  connect_sent: 0,
  connected: 0,
  guest_invites: 0,
  guests: 0,
  offers: 0,
  replies: 0,
  meetings: 0,
  pushed: 0,
};

export function normalizeProgress(p: Progress): Progress {
  return {
    ...p,
    weeks: list(p.weeks).map((w) => ({
      ...w,
      people: { ...(w.people ?? {}) } as Progress["weeks"][number]["people"],
      companies: w.companies ?? {},
      activity: { ...NO_ACTIVITY, ...(w.activity ?? {}) },
      advanced: w.advanced ?? 0,
    })),
    now: { ...p.now, by_stage: { ...(p.now?.by_stage ?? {}) } as Progress["now"]["by_stage"] },
    pace: list(p.pace),
    movers: list(p.movers),
  };
}
