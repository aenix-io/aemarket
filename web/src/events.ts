// The events we care about, as the Events tab and the dossiers read them:
// filters, the months they fall in, who of ours is there (the event's own
// lists and the presence signals naming it), and the calls for papers.
// Pure.

import { dayDiff } from "./format";
import type { EventKind, Presence, SalesEvent, Signal } from "./types";
import { formatDayRange } from "./ui/format";

export interface EventFilters {
  kind?: string;
  role?: string;
  region?: string;
}

/** eventKind: the event's kind, ours when unset. */
export function eventKind(e: SalesEvent): EventKind {
  return e.kind ?? "ours";
}

/** eventEnd: the last day of an event. */
export function eventEnd(e: SalesEvent): string {
  return e.end_date || e.date;
}

/** filterEvents: the events of a kind, a role of ours and a region ("" any). */
export function filterEvents(events: readonly SalesEvent[], f: EventFilters): SalesEvent[] {
  return events.filter(
    (e) => (!f.kind || eventKind(e) === f.kind) && (!f.role || e.role === f.role) && (!f.region || e.region === f.region),
  );
}

/** splitEvents: the upcoming (not over), the earliest first; the past, the latest first. */
export function splitEvents(events: readonly SalesEvent[], today: string): { upcoming: SalesEvent[]; past: SalesEvent[] } {
  const upcoming = events.filter((e) => eventEnd(e) >= today).sort((a, b) => a.date.localeCompare(b.date) || a.name.localeCompare(b.name));
  const past = events.filter((e) => eventEnd(e) < today).sort((a, b) => b.date.localeCompare(a.date) || a.name.localeCompare(b.name));
  return { upcoming, past };
}

/** byMonth: events grouped by the month they start in ("2027-03"), in the given order. */
export function byMonth(events: readonly SalesEvent[]): { month: string; events: SalesEvent[] }[] {
  const out: { month: string; events: SalesEvent[] }[] = [];
  for (const e of events) {
    const m = e.date.slice(0, 7);
    const last = out[out.length - 1];
    if (last && last.month === m) {
      last.events.push(e);
    } else {
      out.push({ month: m, events: [e] });
    }
  }
  return out;
}

/** Attendee: a company or a person of ours at an event, with what they do there (none: the event's own list says only that they are there). */
export interface Attendee {
  id: string;
  presence?: Presence;
}

const PRESENCE_RANK: Record<Presence, number> = { speaking: 0, exhibiting: 1, sponsoring: 2, attending: 3 };

function add(list: Attendee[], id: string, presence?: Presence) {
  const have = list.find((a) => a.id === id);
  if (!have) {
    list.push({ id, presence });
  } else if (presence && (!have.presence || PRESENCE_RANK[presence] < PRESENCE_RANK[have.presence])) {
    have.presence = presence;
  }
}

/** attendees: the companies and people of ours at an event — its own lists and the presence signals naming it, each once, with the most visible presence. */
export function attendees(e: SalesEvent, signals: readonly Signal[]): { companies: Attendee[]; people: Attendee[] } {
  const companies: Attendee[] = [];
  const people: Attendee[] = [];
  for (const id of e.company_ids ?? []) {
    add(companies, id);
  }
  for (const id of e.person_ids ?? []) {
    add(people, id);
  }
  for (const s of signals) {
    if (s.event_id !== e.id) {
      continue;
    }
    if (s.person_id) {
      add(people, s.person_id, s.presence);
    } else if (s.company_id) {
      add(companies, s.company_id, s.presence);
    }
  }
  return { companies, people };
}

/** EventPresence: an event someone of ours is at, with what they do there. */
export interface EventPresence {
  event: SalesEvent;
  presence?: Presence;
}

/** eventsOf: the events a company or a person is at — named on the event or by a presence signal (a company's include its people's), upcoming first, the earliest first. */
export function eventsOf(
  events: readonly SalesEvent[],
  signals: readonly Signal[],
  target: { companyId?: string; personIds?: readonly string[] },
): EventPresence[] {
  const people = new Set(target.personIds ?? []);
  const out: EventPresence[] = [];
  for (const e of events) {
    const named = (!!target.companyId && (e.company_ids ?? []).includes(target.companyId)) || (e.person_ids ?? []).some((id) => people.has(id));
    let presence: Presence | undefined;
    let found = named;
    for (const s of signals) {
      const mine = (s.person_id && people.has(s.person_id)) || (!s.person_id && !!target.companyId && s.company_id === target.companyId);
      if (s.event_id === e.id && mine) {
        found = true;
        if (s.presence && (!presence || PRESENCE_RANK[s.presence] < PRESENCE_RANK[presence])) {
          presence = s.presence;
        }
      }
    }
    if (found) {
      out.push({ event: e, presence });
    }
  }
  return out.sort((a, b) => a.event.date.localeCompare(b.event.date));
}

/** cfpLeft: the days until an event's call for papers closes; undefined without one. */
export function cfpLeft(e: SalesEvent, today: string): number | undefined {
  return e.cfp_deadline ? dayDiff(today, e.cfp_deadline) : undefined;
}

/** eventDates: "23–26 Mar 2027", or the one day, with the year when it is
 *  not today's. */
export function eventDates(e: SalesEvent, today?: string): string {
  return formatDayRange(e.date, e.end_date, today);
}
