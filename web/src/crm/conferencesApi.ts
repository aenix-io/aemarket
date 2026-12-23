// The typed client of the conferences' routes (internal/api/conferences.go).

import { request } from "../api";
import type { Confirmation, Decision } from "./formsApi";

const enc = encodeURIComponent;

export type ConferenceStatus = "planned" | "announced" | "over" | "cancelled";

export interface ReviewerProgress {
  login: string;
  scored: number;
  abstained: number;
  left: number;
}

/** ConferenceCall: a call for papers (a form) of a conference with the committee's progress. */
export interface ConferenceCall {
  form_id: string;
  slug: string;
  title: string;
  language?: string;
  active: boolean;
  deadline?: string;
  closed: boolean;
  review: boolean;
  review_closed: boolean;
  talks: number;
  reviewers: ReviewerProgress[];
  /** mine: the visitor's own progress, when they score this call. */
  mine?: ReviewerProgress;
  proposals?: number;
}

/** ConferenceFields: what a person edits. */
export interface ConferenceFields {
  name: string;
  slug: string;
  starts?: string;
  ends?: string;
  time_zone?: string;
  online?: boolean;
  place?: string;
  url?: string;
  status: ConferenceStatus;
  form_ids: string[];
  decision_date?: string;
  notes?: string;
}

export interface Conference extends ConferenceFields {
  id: string;
  created_at?: string;
  created_by?: string;
  calls: ConferenceCall[];
  talks: number;
  accepted: number;
  waitlisted: number;
  rejected: number;
  confirmed: number;
}

export interface SpeakerTalk {
  submission_id: string;
  title: string;
  co_speaker?: boolean;
  decision?: Decision;
  decision_sent?: Decision;
  confirmation?: Confirmation;
}

export interface Speaker {
  person_id?: string;
  name: string;
  email?: string;
  company?: string;
  talks: SpeakerTalk[];
}

export interface Track {
  id: string;
  name: string;
}

export interface Slot {
  id: string;
  track_id?: string;
  day: string;
  start: string;
  minutes: number;
  submission_id?: string;
  title?: string;
}

/** Session: a slot with what stands in it, as the server reads it. */
export interface Session extends Slot {
  track?: string;
  end: string;
  starts_at: string;
  ends_at: string;
  speakers?: string[];
  speakers_hidden?: boolean;
  problem?: string;
}

export interface Clash {
  kind: "track" | "speaker";
  slot_ids: string[];
  speaker?: string;
}

export interface ScheduleView {
  conference: string;
  time_zone: string;
  starts?: string;
  ends?: string;
  updated_at?: string;
  tracks: Track[];
  sessions: Session[];
  clashes: Clash[];
}

export const schedulePath = (id: string, ics = false) => `/api/crm/conferences/${enc(id)}/schedule${ics ? ".ics" : ""}`;

export const conferencesApi = {
  list: () => request<Conference[]>("GET", "/api/crm/conferences"),
  get: (id: string) => request<Conference>("GET", `/api/crm/conferences/${enc(id)}`),
  create: (b: Partial<ConferenceFields>) => request<Conference>("POST", "/api/crm/conferences", b),
  update: (id: string, b: Partial<ConferenceFields>) => request<Conference>("PATCH", `/api/crm/conferences/${enc(id)}`, b),
  remove: (id: string) => request<unknown>("DELETE", `/api/crm/conferences/${enc(id)}`),
  speakers: (id: string) => request<{ speakers: Speaker[]; hidden: number }>("GET", `/api/crm/conferences/${enc(id)}/speakers`),
  schedule: (id: string) => request<ScheduleView>("GET", schedulePath(id)),
  setSchedule: (id: string, s: { tracks: Track[]; slots: Slot[]; updated_at?: string }) => request<ScheduleView>("PUT", schedulePath(id), s),
};
