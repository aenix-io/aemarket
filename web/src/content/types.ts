// The publishing records as the REST API sends them: the JSON of
// pkg/content (variant.go, video.go, account.go, variant_browser.go,
// variant_destinations.go). Design: docs/design/content.md.

export type Destination =
  | "linkedin_page"
  | "linkedin_profile"
  | "linkedin_article"
  | "mastodon"
  | "x"
  | "facebook_page"
  | "youtube"
  | "telegram"
  | "bluesky"
  | "devto"
  | "hashnode"
  | "medium"
  | "habr"
  | "reddit"
  | "hn"
  | "opennet"
  | "aenix_blog"
  | "cozystack_blog"
  | "k8s_blog";

export type ConnectorKind = "api" | "git" | "browser" | "handoff";
export type Group = "networks" | "blogs" | "video" | "by_hand";
export type AuthKind = "oauth" | "token" | "browser" | "git" | "none";

export interface FieldInfo {
  key: string;
  label: string;
  options?: string[];
  secret?: boolean;
  help?: string;
}

export interface DestInfo {
  id: Destination;
  label: string;
  group: Group;
  connector: ConnectorKind;
  auth: AuthKind;
  thread?: boolean;
  first_comment?: boolean;
  long?: boolean;
  fields?: FieldInfo[];
  token_fields?: FieldInfo[];
  owner_action: string;
}

export type Status = "draft" | "needs_approval" | "approved" | "scheduled" | "publishing" | "published" | "failed" | "handed_off";

export const STATUSES: readonly Status[] = ["draft", "needs_approval", "approved", "scheduled", "publishing", "published", "failed", "handed_off"];

export const STATUS_LABEL: Record<Status, string> = {
  draft: "Draft",
  needs_approval: "Needs approval",
  approved: "Approved",
  scheduled: "Scheduled",
  publishing: "Publishing",
  published: "Published",
  failed: "Failed",
  handed_off: "Waiting for you",
};

export interface Media {
  sha: string;
  name?: string;
  type: string;
  size?: number;
  alt?: string;
  width?: number;
  height?: number;
  duration?: number;
  pages?: number;
  focus?: string;
}

export interface Poll {
  options: string[];
  minutes: number;
}

export interface Part {
  text: string;
  media?: Media[];
  poll?: Poll;
}

export interface Check {
  level: "error" | "warning";
  code: string;
  message: string;
  part?: number;
}

export interface Screenshot {
  step: string;
  sha: string;
  at: string;
}

export interface Result {
  remote_id?: string;
  url?: string;
  published_at?: string;
  steps?: Record<string, string>;
  error?: string;
  error_code?: string;
  attempts?: number;
  next_attempt_at?: string;
  last_attempt_at?: string;
  handoff?: string;
  screenshots?: Screenshot[];
  cost_usd?: number;
}

export interface Variant {
  id: string;
  article_id?: string;
  video_id?: string;
  destination: Destination;
  account_id?: string;
  lang?: string;
  title?: string;
  parts: Part[];
  fields?: Record<string, string>;
  first_comment?: string;
  status: Status;
  scheduled_at?: string;
  approved_by?: string;
  approved_at?: string;
  approved_hash?: string;
  checks?: Check[];
  result?: Result;
  idempotency_key: string;
  source_hash?: string;
  original?: string;
  edited?: boolean;
  created_by?: string;
  created_at: string;
  updated_by?: string;
  updated_at?: string;
}

/** VariantView is a variant as the list and the composer get it. */
export interface VariantView extends Variant {
  checks: Check[];
  account_name?: string;
  x_cost_usd?: number;
  stale?: boolean;
  day?: string;
  /** hash: the hash of the text as the server has it, sent back on approve. */
  hash?: string;
}

export interface Chapter {
  at: string;
  title: string;
}

export interface Caption {
  lang: string;
  name?: string;
  sha: string;
  type?: string;
}

export interface VideoResult {
  video_id?: string;
  url?: string;
  processing?: string;
}

export interface Video {
  id: string;
  article_id?: string;
  file: Media;
  title: string;
  description?: string;
  chapters?: Chapter[];
  tags?: string[];
  category?: string;
  lang?: string;
  privacy?: string;
  publish_at?: string;
  for_kids: boolean;
  synthetic: boolean;
  thumbnail?: Media;
  captions?: Caption[];
  playlist?: string;
  shorts: boolean;
  result?: VideoResult;
  created_by?: string;
  created_at: string;
  updated_at?: string;
}

export type AccountState = "ok" | "expiring" | "expired" | "revoked" | "login";

export interface Slot {
  weekday: number;
  time: string;
}

export interface Account {
  id: string;
  destination: Destination;
  name: string;
  handle?: string;
  url?: string;
  remote_id?: string;
  instance?: string;
  max_characters?: number;
  premium?: boolean;
  connected_by: string;
  connected_at: string;
  scopes?: string[];
  expires_at?: string;
  state: AccountState;
  state_note?: string;
  slots?: Slot[];
}

/** AccountView is an account with its state now. */
export interface AccountView extends Account {
  state_now: AccountState;
  expires_in_days?: number;
}

export type JobStatus = "queued" | "taken" | "handed_off" | "done" | "failed";

export interface BrowserJob {
  id: string;
  variant_id?: string;
  account_id: string;
  destination: Destination;
  script: string;
  status: JobStatus;
  taken_by?: string;
  taken_at?: string;
  steps?: Screenshot[];
  url?: string;
  error?: string;
  attempts?: number;
  created_at: string;
  done_at?: string;
}

/** Upload is a resumable upload in progress. */
export interface UploadState {
  id: string;
  offset: number;
  size?: number;
}

export interface CalendarDay {
  day: string;
  variants: VariantView[];
}

export interface CalendarSlot {
  account_id: string;
  destination: Destination;
  weekday: number;
  time: string;
}

export interface Calendar {
  days: CalendarDay[];
  slots: CalendarSlot[];
}

export const GROUP_LABEL: Record<Group, string> = {
  networks: "Networks",
  blogs: "Blogs and sites",
  video: "Video",
  by_hand: "By hand",
};

export const GROUPS: readonly Group[] = ["networks", "blogs", "video", "by_hand"];
