import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import { CompanySequence } from "../SequenceParts";
import { conditionWords, isGraph, stepKind, stepWords } from "../sequence";
import type { Playbook, SalesState } from "../types";
import { ActionsScreen } from "./Actions";
import { PlaybookPreview, SequencesScreen, VariantTable } from "./Sequences";

// A graph playbook (version 2) and a company's sequence on it: Anna at the
// connection request, Arno starting two days later.
const multi: Playbook = {
  id: "multi",
  name: "Dream 100 — multithread",
  applies_to: { segment: "dream100", tier: 1 },
  roles: [],
  people: { roles: ["decision_maker", "champion"], max_parallel: 3, stagger: "2d", min_seniority: "manager" },
  schedule: { days: ["mon", "tue", "wed", "thu"], window: "09:00-17:00", mailbox_cap: 30 },
  steps: [
    { id: "view", linkedin: "view_profile" },
    { id: "connect", linkedin: "connect", after: "2d", note: "{{personal}}" },
    {
      id: "branch_connect",
      branch: [
        { when: { connected: true }, goto: "li_message" },
        { when: { no_change_after: "5d" }, goto: "email1" },
      ],
    },
    { id: "li_message", linkedin: "message", template: "li-intro", next: "end" },
    { id: "email1", email: "intro", variants: ["intro-a", "intro-b"] },
    {
      id: "branch_email",
      branch: [
        { when: { replied: true }, goto: "end" },
        { when: { bounced: true }, goto: "switch" },
        { when: { no_reply_after: "4d" }, goto: "email2" },
      ],
    },
    { id: "email2", email: "follow-up", thread: "email1" },
    { id: "call", task: "call", after: "3d" },
  ],
  on: {},
  on_account: { replied: { stop_all: true }, meeting: { stop_all: true, create_deal: true }, signal: { relevance_at_least: 3, restart_at: "view" } },
};

function graphState(): SalesState {
  const s = salesState();
  s.playbooks = [...s.playbooks, multi];
  s.variants = [
    { playbook: "multi", step: "email1", variant: "intro-a", sent: 10, replied: 3, rate: 0.3 },
    { playbook: "multi", step: "email1", variant: "intro-b", sent: 10, replied: 1, rate: 0.1 },
  ];
  const connect = { person_id: "p1", step: "connect", kind: "linkedin" as const, action: "connect", label: "LinkedIn: send a connection request", text: "Send Anna Berg a connection request with a personal note.", touch: "connect_sent" as const };
  s.sequences = [
    {
      company_id: "c1",
      playbook: "multi",
      person_id: "p1",
      step: "connect",
      status: "active",
      round: 0,
      history: [{ at: "2026-12-01", kind: "branch", step: "branch_connect", person_id: "p1", reason: "branch_connect: we are connected, so go to li_message" }],
      playbook_name: "Dream 100 — multithread",
      graph: true,
      step_kind: "linkedin",
      step_label: "LinkedIn: send a connection request",
      waiting: "Anna Berg: LinkedIn: send a connection request; Arno Diaz: starts on 2026-12-03",
      positions: [
        { person_id: "p1", status: "active", step: "connect", visit: 2, name: "Anna Berg", role: "champion", step_kind: "linkedin", step_label: "LinkedIn: send a connection request", waiting: "LinkedIn: send a connection request", task: connect },
        { person_id: "p2", status: "scheduled", start_at: "2026-12-03", visit: 0, name: "Arno Diaz", waiting: "starts on 2026-12-03" },
        { person_id: "p9", status: "switched", visit: 4, name: "Zed Old", reason: "the next person takes the place of Zed Old: the address bounced" },
      ],
      tasks: [connect],
    },
  ];
  s.actions = [
    {
      kind: "linkedin_task",
      title: "LinkedIn tasks from sequences",
      items: [{ person_id: "p1", company_id: "c1", category: "dream100", reasons: ["LinkedIn: send a connection request", "Dream 100 — multithread"], touch: "connect_sent", sequence: "c1", step_kind: "linkedin", action: "connect", text: "Send Anna Berg a connection request with a personal note.", warmth: 40, interest: 39 }],
    },
    {
      kind: "sequence_task",
      title: "Calls and tasks from sequences",
      items: [{ person_id: "p3", company_id: "c2", category: "integrator", reasons: ["Task: call", "Dream 100 — multithread"], touch: "met", sequence: "c2", step_kind: "task", action: "call", text: "Call Bob Ito.", warmth: 48, interest: 30 }],
    },
  ];
  return s;
}

function draw(view: Route["view"], el: ReactElement, query: Route["query"] = {}, state: SalesState = graphState()) {
  return renderToStaticMarkup(<SalesProvider value={salesCtx(state, { view, query })}>{el}</SalesProvider>);
}

describe("graph playbooks in words", () => {
  it("tells a graph playbook from a linear one as the server does", () => {
    expect(isGraph(multi)).toBe(true);
    expect(isGraph(salesState().playbooks[0])).toBe(false);
    expect(isGraph({ ...salesState().playbooks[0], version: 2 })).toBe(true);
  });

  it("names the graph steps", () => {
    expect(stepKind({ id: "a", linkedin: "connect" })).toBe("linkedin");
    expect(stepKind({ id: "a", task: "call" })).toBe("task");
    expect(stepKind({ id: "a", branch: [{ when: {}, goto: "end" }] })).toBe("branch");
    expect(stepKind({ id: "a", goto: "x" })).toBe("goto");
    expect(stepKind({ id: "a", email: "intro" })).toBe("email");
    expect(stepWords({ id: "a", variants: ["a", "b"], thread: "x" })).toBe("Email, A/B: “a” or “b”, split evenly, in the thread of “x”");
    expect(stepWords({ id: "a", linkedin: "message", template: "li" })).toBe("LinkedIn: send a message with the text of “li”");
    expect(conditionWords({ not: { connected: true }, no_change_after: "5d", signal: 3 })).toBe("nothing changed for 5d and news of relevance 3 or more and not (we are connected)");
  });
});

describe("the Sequences screen with a graph sequence", () => {
  it("shows each person's position, what they wait for and the task's text", () => {
    const html = draw("sequences", <SequencesScreen />);
    expect(html).toContain("1 in the work, 1 starting later");
    expect(html).toContain("Anna Berg");
    expect(html).toContain("In the work");
    expect(html).toContain("Starts later");
    expect(html).toContain("starts on 2026-12-03");
    expect(html).toContain("Switched");
    expect(html).toContain("the address bounced");
    expect(html).toContain("Send Anna Berg a connection request with a personal note.");
    expect(html).toContain('data-fb="sequences.positions"');
  });

  it("draws the playbook as a vertical flow with its branches", () => {
    const html = draw("sequences", <PlaybookPreview pb={multi} />);
    expect(html).toContain("3 people at once, each next one 2d later, by decision maker, then champion, manager or more senior");
    expect(html).toContain("Acts on mon, tue, wed, thu, sends between 09:00-17:00 in each person&#x27;s time, at most 30 emails a mailbox a day");
    expect(html).toContain("LinkedIn: view the profile");
    expect(html).toContain("2d after the step before");
    expect(html).toContain("if we are connected</span> → go to “li_message”");
    expect(html).toContain("if nothing changed for 5d</span> → go to “email1”");
    expect(html).toContain("if the address bounced</span> → the next person takes over");
    expect(html).toContain("while none holds, the person waits here");
    expect(html).toContain("↓ the person is done");
    expect(html).toContain("Email, A/B: “intro-a” or “intro-b”, split evenly");
    expect(html).toContain("in the thread of “email1”");
    expect(html).toContain("A meeting stops everyone and creates the deal in the CRM.");
    expect(html).toContain("News of relevance 3 or more brings the people back to “view”.");
    const flow = html.indexOf('id="pb-step-view"');
    expect(flow).toBeGreaterThan(-1);
    expect(html.indexOf('id="pb-step-call"')).toBeGreaterThan(flow);
  });

  it("shows the replies per variant", () => {
    const html = draw("sequences", <VariantTable stats={graphState().variants!} />);
    expect(html).toContain("Replies per variant");
    expect(html).toContain("<td>intro-a</td><td>10</td><td>3</td><td>30%</td>");
    expect(html).toContain("<td>intro-b</td><td>10</td><td>1</td><td>10%</td>");
    expect(draw("sequences", <VariantTable stats={[]} />)).toBe("");
  });

  it("shows the positions in the company's panel", () => {
    const s = graphState();
    const html = draw("sequences", <CompanySequence company={s.companies[0]} />, {}, s);
    expect(html).toContain("Dream 100 — multithread");
    expect(html).toContain("Starts later");
    expect(html).toContain("Send Anna Berg a connection request");
  });
});

describe("Actions with graph sequences", () => {
  it("shows the step kind and the ready text, and a done button for each", () => {
    const html = draw("actions", <ActionsScreen />, { cat: "all" });
    expect(html).toContain("LinkedIn step");
    expect(html).toContain("<blockquote>Send Anna Berg a connection request with a personal note.</blockquote>");
    expect(html).toContain("Done: Sent connection request");
    expect(html).toContain("Calls and tasks from sequences");
    expect(html).toContain("Task step");
    expect(html).toContain("<blockquote>Call Bob Ito.</blockquote>");
    expect(html).toContain("Done: Met in person");
  });

  it("offers Done on a task that logs no touch", () => {
    const s = graphState();
    s.actions[1].items[0] = { ...s.actions[1].items[0], touch: undefined, action: "other", text: "Read the annual report" };
    const html = draw("actions", <ActionsScreen />, { cat: "all" }, s);
    expect(html).toContain("<blockquote>Read the annual report</blockquote>");
    expect(html).toMatch(/>Done<\/button>/);
  });
});
