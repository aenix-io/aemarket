// A small, consistent sales state and Pipedrive report for the screen tests:
// what the server would answer for three companies on 2026-12-01.

import { vi } from "vitest";

import { indexState, type SalesCtx } from "./context";
import type { Route } from "./routes";
import { PERSON_STAGES } from "./kinds";
import type { Company, Person, PersonStage, PipelineReport, Progress, SalesState } from "./types";

export const TODAY = "2026-12-01";

function company(over: Partial<Company> & { id: string; name: string }): Company {
  return {
    segment: "dream100",
    stage: "research",
    people_count: 0,
    engaged_count: 0,
    quiet_days: null,
    signals_30d: 0,
    due: true,
    can_push: false,
    attention: [],
    warmth: 0,
    interest: 0,
    size: 50,
    covered: 0,
    coverage_target: 4,
    suggest_piece: false,
    ...over,
  };
}

function person(over: Partial<Person> & { id: string; name: string }): Person {
  return {
    stage: "cold",
    our_touches: 0,
    their_reactions: 0,
    quiet_days: null,
    quiet: false,
    ready_to_connect: false,
    offer_reasons: [],
    next_step: "Comment on a post",
    guest_invited: false,
    attention: [],
    category: "dream100",
    warmth: 0,
    interest: 0,
    size: 25,
    suggest_piece: false,
    ...over,
  };
}

/** The v3 part of the state: one playbook, two templates, two sequences, a
 *  waiting draft, two mailboxes and the month's credits. */
export const V3_STATE: Pick<SalesState, "playbooks" | "templates" | "sequences" | "drafts" | "mailboxes" | "credits" | "connectors"> = {
  playbooks: [
    {
      id: "warm-intro",
      name: "Dream 100 — warm intro",
      applies_to: { segment: "dream100" },
      roles: ["champion", "technical", "decision_maker"],
      steps: [
        { id: "intro", send: "email", to: "current", template: "intro", when: { stage_at_least: "connected" } },
        { id: "wait1", wait: "5d" },
        { id: "follow", send: "email", template: "follow-up", unless: { replied: true } },
        { id: "switch", switch: "next_role", when: { any: [{ no_reply_after: "10d" }, { bounced: true }, { person_left: true }] } },
      ],
      on: { replied: { stop: true, log: "replied" }, meeting: { stop: true }, signal: { relevance_at_least: 3, restart_at: "intro", reason: "news" } },
    },
  ],
  templates: [
    { id: "intro", subject: "{{company}} and Cozystack", body: "Hi {{first_name}},\n\n{{personal}}\n\nBest, {{sender_name}}\n", approved_by: "tym83", approved_at: "2026-11-30" },
    { id: "follow-up", subject: "Re: {{company}} and Cozystack", body: "Hi {{first_name}}, a short follow-up.\n" },
  ],
  sequences: [
    {
      company_id: "c1",
      playbook: "warm-intro",
      person_id: "p2",
      step: "intro",
      step_since: "2026-12-01",
      status: "active",
      started_at: "2026-12-01",
      round: 0,
      history: [
        { at: "2026-12-01", kind: "start", step: "intro", person_id: "p2", reason: "started with Arno Diaz (technical)" },
        { at: "2026-12-01", kind: "draft", step: "intro", person_id: "p2", draft_id: "dr1", reason: "a draft to Arno Diaz from intro" },
      ],
      playbook_name: "Dream 100 — warm intro",
      person_name: "Arno Diaz",
      step_kind: "email",
      step_label: "Email: intro",
      waiting: "a draft to Arno Diaz waits for approval",
      draft_id: "dr1",
    },
    {
      company_id: "c2",
      playbook: "warm-intro",
      person_id: "p3",
      step: "li",
      status: "paused",
      status_reason: "holidays",
      round: 1,
      history: [],
      playbook_name: "Dream 100 — warm intro",
      person_name: "Bob Ito",
      step_kind: "linkedin_task",
      step_label: "LinkedIn: Comment on their latest post",
      waiting: "holidays",
    },
  ],
  drafts: [
    {
      id: "dr1",
      company_id: "c1",
      person_id: "p2",
      playbook: "warm-intro",
      step: "intro",
      round: 0,
      template: "intro",
      to: "arno@acme.example",
      subject: "Acme Cloud and Cozystack",
      body: "Hi Arno,\n\n{{personal}}\n\nBest, Timur\n",
      status: "waiting",
      created_at: "2026-12-01T09:00:00Z",
    },
  ],
  mailboxes: [
    {
      id: "m1",
      email: "timur@aenix.io",
      provider: "gmail",
      paused: false,
      connected_at: "2026-11-20T10:00:00Z",
      warmup_id: "mr-1",
      warmup_state: "warming",
      warmup_score: 86,
      cap_today: 38,
      sent_today: 3,
      ready: true,
      connected: true,
    },
    {
      id: "m2",
      email: "andrei@aenix.io",
      provider: "gmail",
      paused: true,
      connected_at: "2026-12-01T10:00:00Z",
      warmup_state: "suspended",
      warmup_score: 52,
      cap_today: 5,
      sent_today: 0,
      ready: false,
      not_ready: "andrei@aenix.io is paused",
      connected: true,
    },
  ],
  credits: { budget: 500, spent: 120, left: 380 },
  connectors: {
    crm: { configured: true, name: "pipedrive", webhooks: true },
    enrichers: ["apollo", "clay"],
    mail: { configured: true, provider: "gmail", can_connect: true },
    warmup: { configured: true, name: "mailreach" },
    linkedin: "manual",
  },
};

export function salesState(over: Partial<SalesState> = {}): SalesState {
  return {
    settings: {
      stale_days: 14,
      connect_after_touches: 3,
      connect_after_reactions: 1,
      batch_size: 0,
      research_cycle_days: 7,
      offer_window_days: 14,
      event_lookahead_days: 30,
      research_rules: "Company news, hiring, talks.",
      currency: "EUR",
      fx: { USD: 0.92 },
      pipedrive: { deal_title_suffix: "Cozystack" },
      weekly_targets: { touches: 40, connections: 5, guest_invites: 2, offers: 3, meetings: 1 },
      people_per_company: 4,
      mail: { daily_cap: 40, ramp_start: 5, ramp_per_day: 3, warmup_floor: 70, sender_name: "Timur" },
      enrichment: { monthly_credits: 500 },
    },
    companies: [
      company({
        id: "c1",
        name: "Acme Cloud",
        domain: "acme.io",
        stage: "warming",
        researched_at: TODAY,
        research_note: "Raised a Series B; hiring platform engineers.",
        people_count: 2,
        engaged_count: 1,
        quiet_days: 2,
        last_touch: { at: "2026-11-29", by: "tym83", kind: "comment_post", person_id: "p1" },
        push_blocker: "Nobody at Acme Cloud has answered commercially yet.",
        attention: ["news"],
        last_signal: { id: "s1", at: "2026-11-28", title: "Acme Cloud raises Series B" },
        signals_30d: 1,
        warmth: 45,
        interest: 62,
        size: 55,
        employees: 1000,
        covered: 1,
        suggest_piece: true,
      }),
      company({ id: "c2", name: "Beta Systems", segment: "integrator", stage: "connected", people_checked_at: TODAY, people_count: 1, engaged_count: 1, quiet_days: 20, attention: ["quiet"], warmth: 48, interest: 12, covered: 1 }),
      company({ id: "c3", name: "Gamma Hosting", stage: "research", researched_at: "2026-11-20", attention: ["research"], warmth: 0, interest: 5, size: 20 }),
      company({
        id: "c4",
        name: "Delta Compute",
        domain: "delta.example",
        stage: "commercial",
        people_count: 14,
        engaged_count: 9,
        quiet_days: 1,
        can_push: true,
        attention: ["push", "news"],
        warmth: 92,
        interest: 80,
        size: 90,
        covered: 9,
      }),
      company({ id: "c5", name: "Parked Co", stage: "parked", parked: true }),
    ],
    people: [
      person({
        id: "p1",
        name: "Anna Berg",
        title: "CTO",
        company_id: "c1",
        stage: "ready",
        our_touches: 3,
        their_reactions: 1,
        quiet_days: 2,
        ready_to_connect: true,
        next_step: "Send a connection request",
        linkedin: "https://www.linkedin.com/in/anna",
        last_touch: { at: "2026-11-29", by: "tym83", kind: "comment_post" },
        attention: ["connect"],
        warmth: 40,
        interest: 39.3,
        level: "c_suite",
        level_inferred: true,
        size: 100,
      }),
      person({ id: "p2", name: "Arno Diaz", title: "SRE", company_id: "c1" }),
      person({
        id: "p3",
        name: "Bob Ito",
        title: "VP Engineering",
        company_id: "c2",
        stage: "connected",
        quiet: true,
        quiet_days: 20,
        offer_reasons: ["Talk at KubeCon: “Running VMs on Kubernetes”"],
        next_step: "Write with a reason",
        last_touch: { at: "2026-11-11", by: "kvaps", kind: "connect_accepted" },
        connected_at: "2026-11-11",
        attention: ["write", "invite_guest", "quiet"],
        category: "integrator",
        warmth: 48,
        interest: 30,
      }),
      // People of their own: science and community, no tracked company.
      person({
        id: "s1p",
        name: "Ada Lindqvist",
        title: "Professor of Distributed Systems",
        employer: "Uppsala Institute",
        segment: "science",
        category: "science",
        stage: "connected",
        warmth: 55,
        interest: 70,
        size: 60,
        level: "director",
        attention: ["write"],
        offer_reasons: ["Their talk: Scheduling VMs at scale"],
      }),
      person({ id: "g1", name: "Greta Holm", title: "Head of Platform", company_id: "c3", linkedin: "https://www.linkedin.com/in/gretaholm", role: "decision_maker", stage: "cold", category: "dream100", warmth: 0, interest: 5,
        post: { url: "https://www.linkedin.com/posts/gretaholm-sovereign-1", about: "On sovereign cloud in the Nordics", by: "leonella", at: "2026-12-01T08:00:00Z" } }),
      person({ id: "s2p", name: "Ravi Menon", title: "KCD organiser", employer: "KCD Pune", segment: "community", category: "community", stage: "warming", warmth: 16, interest: 22 }),
      // Delta Compute: fourteen people across every stage, two rings on the map.
      ...Array.from({ length: 14 }, (_, i) => {
        const stage: PersonStage = PERSON_STAGES[i % PERSON_STAGES.length];
        return person({
          id: `d${i}`,
          name: `Delta Person ${i}`,
          title: i === 0 ? "CEO" : "Engineer",
          company_id: "c4",
          stage,
          warmth: [0, 16, 40, 45, 55, 65, 70, 80, 92][i % 9],
          interest: (i * 7) % 60,
          guest_invited: stage === "guest",
          attention: stage === "commercial" ? ["push"] : stage === "connected" ? ["invite_guest"] : [],
        });
      }),
    ],
    touches: [{ id: "t1", at: "2026-11-29", kind: "comment_post", person_id: "p1", company_id: "c1", by: "tym83" }],
    signals: [
      { id: "s1", at: "2026-11-28", company_id: "c1", category: "funding", title: "Acme Cloud raises Series B", relevance: 3, url: "https://acme.io/news/b" },
    ],
    events: [],
    content: [
      { id: "k1", title: "Running VMs next to containers, for Acme", kind: "article", channel: "habr", published_at: "2026-11-30", person_ids: ["p1"], company_ids: ["c1"], url: "https://habr.com/x" },
    ],
    feedback: [
      { id: "f1", element: "map.axis.x", route: "/map", label: "Our relationship →", quote: "Our relationship", text: "What does 50 mean?", author: "anna", at: "2026-11-30T10:00:00Z", status: "open", replies: [] },
      { id: "f2", element: "actions.group.engage", route: "/", label: "Like or comment", text: "Too long", author: "bob", at: "2026-11-29T10:00:00Z", status: "done", replies: [{ by: "tym83", at: "2026-11-30T09:00:00Z", text: "Capped at ten" }] },
    ],
    actions: [
      { kind: "push", title: "Hand over", items: [{ company_id: "c4", category: "dream100", reasons: ["A commercial answer from Delta Person 8"], warmth: 92, interest: 80 }] },
      {
        kind: "approve",
        title: "Approve and send",
        items: [{ person_id: "p2", company_id: "c1", category: "dream100", reasons: ["“Acme Cloud and Cozystack” to arno@acme.example"], draft_id: "dr1", sequence: "c1", warmth: 10, interest: 5 }],
      },
      {
        kind: "linkedin_task",
        title: "LinkedIn tasks from sequences",
        items: [{ person_id: "p3", company_id: "c2", category: "integrator", reasons: ["Comment on their latest post", "Integrators — demo first"], touch: "comment_post", sequence: "c2", warmth: 48, interest: 30 }],
      },
      { kind: "write", title: "Write", items: [{ person_id: "p3", company_id: "c2", category: "integrator", reasons: ["Talk at KubeCon: “Running VMs on Kubernetes”"], touch: "offer", warmth: 48, interest: 30 }] },
      { kind: "connect", title: "Connect", items: [{ person_id: "p1", company_id: "c1", category: "dream100", reasons: ["3 public touches of ours, 1 reaction of theirs"], touch: "connect_sent", warmth: 40, interest: 39.3 }] },
      { kind: "invite_guest", title: "Invite as a guest", items: [] },
      { kind: "share", title: "Share the piece made for them", items: [] },
      { kind: "ping", title: "Ping", items: [] },
      { kind: "engage", title: "Like or comment", items: [{ person_id: "s2p", category: "community", reasons: ["Comment on their latest post"], touch: "comment_post", url: "https://www.linkedin.com/in/ravi/recent-activity/all/", warmth: 16, interest: 22 }] },
      {
        kind: "start",
        title: "Start warming",
        items: [
          {
            person_id: "g1",
            company_id: "c3",
            category: "dream100",
            reasons: ["First touch: comment on a recent post"],
            touch: "comment_post",
            url: "https://www.linkedin.com/in/gretaholm/recent-activity/all/",
            warmth: 0,
            interest: 5,
            post: { url: "https://www.linkedin.com/posts/gretaholm-sovereign-1", about: "On sovereign cloud in the Nordics", by: "leonella" },
            prepared: { for: "tym83", date: TODAY, by: "leonella" },
          },
        ],
      },
      { kind: "news", title: "React to news", items: [{ company_id: "c1", category: "dream100", reasons: ["Acme Cloud raises Series B"], touch: "comment_company_post", signal: { id: "s1", at: "2026-11-28", title: "Acme Cloud raises Series B" }, warmth: 45, interest: 62 }] },
      {
        kind: "update",
        title: "Update data",
        items: [{ company_id: "c3", category: "dream100", reasons: ["People pass due (ours, on LinkedIn)"], people: true, warmth: 0, interest: 5, prepared: { for: "tym83", date: TODAY, by: "leonella" } }],
      },
    ],
    segments: [
      { id: "dream100", person_centred: false, deals: true },
      { id: "integrator", person_centred: false, deals: true },
      { id: "industry", person_centred: true, deals: true },
      { id: "science", person_centred: true, deals: true },
      { id: "foundation", person_centred: true, deals: false },
      { id: "community", person_centred: true, deals: false },
      { id: "other", person_centred: false, deals: true },
    ],
    today: {
      date: TODAY,
      batch_size: 3,
      batch: ["c1", "c2", "c3"],
      due_total: 3,
      ready: ["p1"],
      offers: [{ person_id: "p3", reasons: ["Talk at KubeCon: “Running VMs on Kubernetes”"] }],
      quiet: ["p3"],
    },
    excluded_people: [
      person({
        id: "x1",
        name: "Xena Gone",
        title: "CIO",
        company_id: "c3",
        category: "dream100",
        stage: "warming",
        excluded: { reason: "broken_account", note: "The profile is empty", by: "leonella", at: "2026-12-01T08:10:00Z" },
      }),
    ],
    me: "tym83",
    can_write: true,
    pipedrive: { configured: true, url: "https://acme.pipedrive.com" },
    ...V3_STATE,
    ...over,
  };
}

/** progress: twelve weeks of a segment growing, this week last. */
/** v4State: the state with what signals v4 added — a tender closing soon, events of others with our people there, integrators, and the act-now and CFP actions. */
export function v4State(over: Partial<SalesState> = {}): SalesState {
  const s = salesState();
  const companies = s.companies.map((c) =>
    c.id === "c1"
      ? { ...c, integrators: [{ company_id: "c2", name: "Beta Systems", what: "OpenShift rollout", url: "https://beta.example/case", at: "2024" }, { name: "Untracked Partners", what: "Support" }] }
      : c.id === "c2"
        ? { ...c, customers: [{ company_id: "c1", name: "Acme Cloud", what: "OpenShift rollout", url: "https://beta.example/case", at: "2024" }] }
        : c,
  );
  return {
    ...s,
    companies,
    signals: [
      ...s.signals,
      {
        id: "s2",
        at: "2026-11-30",
        category: "tender",
        title: "Private cloud platform for the city",
        buyer: "City of Lisbon",
        platform: "TED",
        deadline: "2026-12-05",
        notice_id: "2026/S 123-456",
        value: "EUR 2M",
        relevance: 2,
        urgency: 3,
        days_left: 4,
      },
      { id: "s3", at: "2026-11-25", company_id: "c1", person_id: "p1", category: "event", event_id: "e1", presence: "speaking", title: "Speaking at KubeCon EU", relevance: 1, urgency: 2, event_days: 40 },
      { id: "s4", at: "2026-11-25", company_id: "c2", category: "event", event_id: "e2", presence: "exhibiting", title: "Exhibiting at Cloud Expo", relevance: 1, urgency: 3, event_days: 9 },
      { id: "s5", at: "2026-11-20", company_id: "c3", category: "appearance", title: "Talk by someone", person_name: "Lena Stranger", relevance: 1, urgency: 1 },
    ],
    events: [
      { id: "e1", name: "KubeCon EU", date: "2027-01-10", end_date: "2027-01-12", location: "Amsterdam", kind: "conference", role: "speaking", region: "eu", cfp_deadline: "2026-12-15", cfp_url: "https://cfp.example", cost: "EUR 900", company_ids: ["c4"] },
      { id: "e2", name: "Cloud Expo", date: "2026-12-10", location: "London", kind: "exhibition", region: "eu" },
      { id: "e3", name: "Our Meetup", date: "2026-12-20", location: "Prague", person_ids: ["p2"] },
      { id: "e0", name: "Old Summit", date: "2026-10-01", kind: "conference", region: "na" },
    ],
    actions: [
      { kind: "act_now", title: "Act now", items: [{ category: "", reasons: ["Tender closes in 4 days"], signal: { id: "s2", at: "2026-11-30", title: "Private cloud platform for the city" }, warmth: 0, interest: 0 }, { company_id: "c2", category: "integrator", reasons: ["Exhibiting at Cloud Expo"], signal: { id: "s4", at: "2026-11-25", title: "Exhibiting at Cloud Expo" }, warmth: 48, interest: 12 }] },
      { kind: "cfp", title: "Calls for papers closing", items: [{ category: "", event_id: "e1", reasons: ["CFP closes in 14 days"], url: "https://cfp.example", warmth: 0, interest: 0 }] },
      ...s.actions,
    ],
    ...over,
  };
}

export function progress(over: Partial<Progress> = {}): Progress {
  const zero = Object.fromEntries(PERSON_STAGES.map((s) => [s, 0])) as Record<PersonStage, number>;
  const weeks = Array.from({ length: 12 }, (_, i) => {
    const d = new Date(Date.UTC(2026, 8, 14 + i * 7));
    return {
      week_start: d.toISOString().slice(0, 10),
      people: { ...zero, cold: 60 - i * 3, warming: 10 + i, ready: 2 + (i % 3), invited: i % 4, connected: i, guest: Math.floor(i / 3), pitched: Math.floor(i / 2), replied: Math.floor(i / 4), commercial: i > 9 ? 1 : 0 },
      companies: { research: 20 - i, warming: 8 + i, connected: Math.floor(i / 2) },
      activity: {
        our_touches: 20 + i * 2,
        reactions: 5 + i,
        connect_sent: 2 + (i % 3),
        connected: 1 + (i % 2),
        guest_invites: i % 3,
        guests: i % 2,
        offers: i % 4,
        replies: i % 2,
        meetings: i > 9 ? 1 : 0,
        pushed: 0,
      },
      advanced: 3 + (i % 5),
    };
  });
  return {
    segment: "dream100",
    weeks,
    now: {
      companies: 40,
      engaged: 22,
      connected: 12,
      conversation: 5,
      commercial: 2,
      pipedrive: 1,
      on_schedule: 31,
      people: 120,
      guests: 3,
      by_stage: weeks[11].people,
    },
    pace: [
      { metric: "touches", done: 26, target: 40, expected: 16 },
      { metric: "connections", done: 1, target: 5, expected: 2 },
      { metric: "guest_invites", done: 2, target: 2, expected: 0.8 },
      { metric: "offers", done: 0, target: 3, expected: 1.2 },
      { metric: "meetings", done: 0, target: 1, expected: 0.4 },
    ],
    movers: [
      { person_id: "p1", from: "warming", to: "ready" },
      { person_id: "p3", from: "connected", to: "guest" },
    ],
    ...over,
  };
}

export function salesCtx(state: SalesState = salesState(), route: Route = { view: "today", query: {} }): SalesCtx {
  return {
    state,
    today: state.today.date,
    ...indexState(state),
    canWrite: state.can_write,
    route,
    navigate: vi.fn(),
    setQuery: vi.fn(),
    run: vi.fn(async () => ({ ok: false as const })),
    toast: vi.fn(),
    feedbackMode: false,
    setFeedbackMode: vi.fn(),
    openPanel: vi.fn(),
  };
}

export function pipelineReport(over: Partial<PipelineReport> = {}): PipelineReport {
  return {
    generated_at: "2026-12-01T09:00:00Z",
    currency: "EUR",
    totals: {
      open_value: 1_234_567,
      open_count: 18,
      weighted_value: 410_000,
      open_value_30d_ago: 1_028_806,
      new_30d_value: 340_000,
      new_30d_count: 5,
      new_prev_30d_value: 400_000,
      new_prev_30d_count: 6,
      won_30d_value: 120_000,
      won_30d_count: 2,
      lost_30d_value: 45_000,
      lost_30d_count: 1,
      win_rate_90d: 0.4166,
      avg_days_to_win: 47.6,
      overdue_count: 3,
      overdue_value: 90_000,
    },
    pipelines: [
      {
        id: 1,
        name: "Platform deals",
        open_value: 1_234_567,
        open_count: 18,
        stages: [
          { id: 11, name: "Qualified", probability: 10, count: 9, value: 400_000, weighted: 40_000 },
          { id: 12, name: "Proposal sent", probability: 50, count: 6, value: 634_567, weighted: 317_283 },
          { id: 13, name: "Negotiation", probability: 80, count: 3, value: 200_000, weighted: 160_000 },
        ],
      },
    ],
    weekly_new: Array.from({ length: 12 }, (_, i) => ({
      week_start: `2026-${i < 4 ? "09" : i < 8 ? "10" : "11"}-0${(i % 4) + 1}`,
      count: i % 3,
      value: (i % 3) * 40_000,
    })),
    monthly: ["2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"].map((month, i) => ({
      month,
      won_value: i * 20_000,
      won_count: i,
      lost_value: (5 - i) * 10_000,
      lost_count: 5 - i,
    })),
    forecast: [
      { bucket: "overdue", count: 3, value: 90_000, weighted: 40_000 },
      { bucket: "2026-12", count: 4, value: 300_000, weighted: 150_000 },
      { bucket: "2027-01", count: 2, value: 200_000, weighted: 60_000 },
      { bucket: "later", count: 5, value: 500_000, weighted: 100_000 },
      { bucket: "undated", count: 4, value: 144_567, weighted: 60_000 },
    ],
    moved: [{ id: 501, title: "Delta — Cozystack", org: "Delta", stage: "Proposal sent", status: "open", value: 80_000, at: "2026-11-28" }],
    lost_recent: [
      { id: 502, title: "Epsilon — Cozystack", org: "Epsilon", stage: "Qualified", status: "lost", value: 45_000, at: "2026-11-20", lost_reason: "Chose a hyperscaler" },
    ],
    overdue: [],
    from_sales: [
      { id: 503, title: "Acme Cloud — Cozystack", org: "Acme Cloud", stage: "Qualified", status: "open", value: 60_000, at: "2026-11-30", company_id: "c1" },
    ],
    unknown_currencies: ["GBP"],
    ...over,
  };
}
