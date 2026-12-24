// The client and partner portals of a company (internal/portal): the spaces
// with their guests, the state of the link to each portal, and what an
// employee may change. Every change needs the browser session: the server
// refuses it with a token.

import { request, SalesError } from "../api";

export type Face = "client" | "partner";
export type MemberState = "invited" | "active" | "expired" | "revoked";
export type AddressWarning = "free_mail" | "other_domain";
export type Effect = "stays_closed" | "loses_access" | "new_term" | "gets_access";

export interface PortalMember {
  id: string;
  person_id: string;
  name: string;
  email: string;
  state: MemberState;
  expires_at: string;
  invited_at: string;
  invited_by: string;
  joined_at?: string;
  revoked_at?: string;
  revoked_by?: string;
  reason?: string;
  /** card_email: the address on the person's card when it is another one. */
  card_email?: string;
  /** unconfirmed: closed here, and the portal has not answered yet. */
  unconfirmed: boolean;
}

export interface PortalSpace {
  id: string;
  face: Face;
  company_id: string;
  state: "open" | "closing" | "closed";
  responsible: string;
  title?: string;
  language: "en" | "ru";
  contact: { login: string; name: string; email?: string } | null;
  needs_responsible: boolean;
  members: PortalMember[];
}

export interface PortalDifference {
  id: string;
  items: { membership: string; effect: Effect; name: string; email: string; organization: string }[];
}

export interface PortalLink {
  face: Face;
  address: string;
  state: "starting" | "ok" | "failing" | "stopped";
  completed_at?: string;
  /** unavailable: it is so long ago that the portal lets nobody in. */
  unavailable: boolean;
  /** error: the last failure, in the server's words. */
  error?: string;
  difference?: PortalDifference;
  /** refused: the records the portal did not take; the others are there. */
  refused?: PortalRefusal[];
}

export interface PortalRefusal {
  kind: "organization" | "member";
  name: string;
  organization: string;
  reason: string;
}

export interface PortalCandidate {
  id: string;
  name: string;
  title?: string;
  email?: string;
  warnings: AddressWarning[];
}

export interface CompanyPortal {
  links: PortalLink[];
  spaces: PortalSpace[];
  people: PortalCandidate[];
  employees: { login: string; name: string; email?: string }[];
  /** days: the usual term by face. */
  days: Record<Face, number>;
  can_manage: boolean;
  can_confirm: boolean;
}

export interface Invitation {
  face: Face;
  person_id: string;
  email: string;
  days?: number;
  responsible?: string;
  title?: string;
  language?: string;
  confirmed_warnings?: AddressWarning[];
  replace?: boolean;
}

const base = "/api/portal";
const at = (id: string) => encodeURIComponent(id);

export const portalApi = {
  company: (id: string) => request<CompanyPortal>("GET", `${base}/companies/${at(id)}`),
  invite: (company: string, in_: Invitation) => request<PortalMember>("POST", `${base}/companies/${at(company)}/invitations`, in_),
  extend: (member: string, days?: number) => request<PortalMember>("POST", `${base}/members/${at(member)}/extend`, { days: days ?? 0 }),
  close: (member: string) => request<PortalMember & { closed: boolean; detail: string }>("POST", `${base}/members/${at(member)}/close`, {}),
  setSpace: (space: string, change: { responsible?: string; title?: string; language?: string }) => request<PortalSpace>("PATCH", `${base}/spaces/${at(space)}`, change),
  closeSpace: (space: string) => request<PortalSpace>("POST", `${base}/spaces/${at(space)}/close`, {}),
  confirm: (face: Face, difference: string) => request<PortalLink>("POST", `${base}/links/${face}/confirm`, { difference }),
};

/** noPortal: the server has no portals at all, which is no failure. */
export function noPortal(e: unknown): boolean {
  return e instanceof SalesError && e.status === 404;
}
