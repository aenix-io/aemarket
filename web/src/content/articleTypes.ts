// The JSON shapes of the Content routes (internal/service/content.go,
// pkg/content): articles, their versions with the readiness findings,
// comments, pictures, publications and the Claude tasks.

export type Stage = "idea" | "draft" | "review" | "agent" | "ready" | "published";

export interface Publication {
  destination: string;
  account?: string;
  url?: string;
  remote_id?: string;
  at?: string;
}

export interface ForRef {
  id: string;
  kind: "person" | "company";
  name: string;
}

/** TaskBrief: the active task of an article: who has it. */
export interface TaskBrief {
  id: string;
  kind: TaskKind;
  status: TaskStatus;
  taken_by?: string;
  session?: string;
  via?: string;
  taken_at?: string;
  at?: string;
}

export interface ArticleSummary {
  id: string;
  title: string;
  slug?: string;
  project?: string;
  stage: Stage;
  set_stage?: Stage;
  langs: string[];
  hash: Record<string, string>;
  local?: Record<string, string>;
  publications: Publication[];
  for: ForRef[];
  comments: number;
  open_comments: number;
  task?: TaskBrief;
  hold_until_k8s?: string;
  updated_at?: string;
  created_at?: string;
}

export interface Finding {
  code: string;
  level: "warning" | "note";
  line?: number;
  text?: string;
  message: string;
  destinations?: string[];
}

export interface TextView {
  text?: string;
  hash: string;
  findings: Finding[];
}

export interface Image {
  sha256: string;
  size: number;
  type?: string;
  alt?: string;
}

export type CommentStatus = "open" | "sent" | "done";

export interface Comment {
  id: string;
  lang: string;
  quote: string;
  before?: string;
  text: string;
  author?: string;
  at?: string;
  status: CommentStatus;
  reply?: string;
  resolved_by?: string;
  resolved_at?: string;
}

export type TaskKind = "comments" | "translate" | "draft" | "opennet" | "announce" | "variants" | "video_meta" | "sync_local";
export type TaskStatus = "queued" | "taken" | "done" | "cancelled";

export interface Task {
  id: string;
  article_id?: string;
  kind: TaskKind;
  to?: string;
  lines: string[];
  comment_ids?: string[];
  status: TaskStatus;
  created_by?: string;
  created_at?: string;
  taken_by?: string;
  session?: string;
  via?: string;
  taken_at?: string;
  done_at?: string;
  note?: string;
}

/** ArticleView: one article for the editor. The list's comment count is
 *  replaced by the comments themselves. */
export interface ArticleView extends Omit<ArticleSummary, "comments"> {
  note?: string;
  canonical?: string;
  created_by?: string;
  images: Record<string, Image>;
  comments: Comment[];
  texts: Record<string, TextView>;
  tasks: Task[];
}

export interface TextResult {
  hash: string;
  changed: boolean;
  stage: Stage;
  findings: Finding[];
}

export interface TextVersion {
  commit: string;
  at: string;
  actor: string;
  summary: string;
  hash: string;
  deleted?: boolean;
}

export interface TaskInput {
  kind: TaskKind;
  to?: string;
  retake?: boolean;
  wishes?: string;
  comment_ids?: string[];
}

export interface ArticleInput {
  title?: string;
  project?: string;
  stage?: string;
  note?: string;
  for?: { people?: string[]; companies?: string[] };
  lang?: string;
  text?: string;
}

export interface ArticlePatch {
  title?: string;
  slug?: string;
  project?: string;
  stage?: string;
  note?: string;
  canonical?: string;
  hold_until_k8s?: string;
  for?: { people?: string[]; companies?: string[] };
}
