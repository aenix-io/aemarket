import { renderToStaticMarkup } from "react-dom/server";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, v4State } from "../fixture";
import type { Route } from "../routes";
import type { SalesState } from "../types";
import { ActionsScreen } from "./Actions";
import { CompanyDossier } from "./CompanyDossier";
import { EventsScreen } from "./Events";
import { FeedbackScreen } from "./Feedback";
import { PersonDossier } from "./PersonDossier";
import { SignalsScreen } from "./Signals";

function draw(node: ReactNode, route: Route, state: SalesState = v4State()) {
  return renderToStaticMarkup(<SalesProvider value={salesCtx(state, route)}>{node}</SalesProvider>);
}

const signals = (query: Route["query"] = {}, state?: SalesState) => draw(<SignalsScreen />, { view: "signals", query }, state);
const events = (query: Route["query"] = {}, state?: SalesState) => draw(<EventsScreen />, { view: "events", query }, state);

describe("Signals in v4", () => {
  it("puts the urgent first, with a flame, and counts each urgency", () => {
    const html = signals();
    expect(html).toContain('aria-label="Act now"');
    expect(html).toContain("Act now 3");
    expect(html).toContain("Worth a touch 1");
    expect(html).toContain("Background 1");
    expect(html.indexOf("Private cloud platform")).toBeLessThan(html.indexOf("Talk by someone"));
  });

  it("shows a tender's buyer, days left and the way to add the buyer", () => {
    const html = signals({ category: "tender" });
    expect(html).toContain("City of Lisbon");
    expect(html).toContain("sales-deadline-danger");
    expect(html).toContain(">Add as company</button>");
    expect(html).not.toContain("Acme Cloud raises");
  });

  it("reads a presence as who is doing what at which event, linked to it", () => {
    const html = signals({ events: "1" });
    expect(html).toContain("speaking at");
    expect(html).toContain('href="/events?e=e1"');
    expect(html).toMatch(/10\s?–\s?12 Jan 2027, Amsterdam/);
    expect(html).toContain("exhibiting at");
    expect(html).not.toContain("City of Lisbon");
  });

  it("names the person, muted when not on the list, with a way to link", () => {
    const html = signals();
    expect(html).toContain("Anna Berg");
    expect(html).toContain('title="Not in the list"');
    expect(html).toContain("Lena Stranger");
    expect(html).toContain(">Link</button>");
    const ro = signals({}, { ...v4State(), can_write: false });
    expect(ro).not.toContain(">Link</button>");
    expect(ro).not.toContain(">Add as company</button>");
  });
});

describe("the Events tab", () => {
  it("lists the upcoming by month with our role, the CFP and who of ours is there", () => {
    const html = events();
    expect(html).toContain('aria-label="Dec 2026"');
    expect(html).toContain('aria-label="Jan 2027"');
    expect(html.indexOf("Cloud Expo")).toBeLessThan(html.indexOf("KubeCon EU"));
    expect(html).toContain("CFP closes in 14 days");
    expect(html).toContain("Anna Berg");
    expect(html).toContain("· speaking");
    expect(html).toContain("Delta Compute");
    expect(html).toContain("Beta Systems");
    expect(html).toContain("Arno Diaz");
    expect(html).not.toContain("Old Summit");
    expect(html).toContain("Past <span");
  });

  it("filters and opens the past on request, or when the marked event is past", () => {
    expect(events({ kind: "exhibition" })).not.toContain("KubeCon EU");
    expect(events({ past: "open" })).toContain("Old Summit");
    const marked = events({ e: "e0" });
    expect(marked).toContain("Old Summit");
    expect(marked).toContain("sales-event-marked");
  });

  it("says so when there is nothing", () => {
    expect(events({}, { ...v4State(), events: [] })).toContain("No events on record yet.");
  });
});

describe("the dossiers in v4", () => {
  const company = (id: string) => draw(<CompanyDossier id={id} />, { view: "company", id, query: {} });
  const person = (id: string) => draw(<PersonDossier id={id} />, { view: "person", id, query: {} });

  it("show a company's upcoming events, its people's included, and its integrators", () => {
    const html = company("c1");
    expect(html).toContain('aria-label="Upcoming events"');
    expect(html).toContain("KubeCon EU");
    expect(html).toContain("Our Meetup");
    expect(html).toContain('aria-label="Delivered through"');
    expect(html).toContain("OpenShift rollout");
    expect(html).toContain("Untracked Partners");
    expect(html).toContain("Add integrator");
  });

  it("show an integrator's customers", () => {
    const html = company("c2");
    expect(html).toContain('aria-label="Customers we know of"');
    expect(html).toContain("Acme Cloud");
    expect(html).toContain("Cloud Expo");
  });

  it("show a person's events", () => {
    expect(person("p1")).toContain("KubeCon EU");
    expect(person("p3")).not.toContain('aria-label="Upcoming events"');
  });
});

describe("Actions in v4", () => {
  it("lists act now first, a company-less tender by its buyer, then the calls for papers", () => {
    const html = draw(<ActionsScreen />, { view: "actions", query: {} });
    expect(html.indexOf("Act now")).toBeLessThan(html.indexOf("Calls for papers closing"));
    expect(html).toContain("City of Lisbon");
    expect(html).toContain("Tender closes in 4 days");
    expect(html).toContain("CFP closes in 14 days");
    expect(html).toContain('href="/events?e=e1"');
  });
});

describe("feedback in v4", () => {
  it("shows a comment's quote", () => {
    const html = draw(<FeedbackScreen />, { view: "feedback", query: {} });
    expect(html).toContain('<blockquote class="sales-fb-quote">Our relationship</blockquote>');
  });
});
