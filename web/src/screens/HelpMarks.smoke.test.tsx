import { renderToStaticMarkup } from "react-dom/server";
import type { ReactNode } from "react";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState, v4State } from "../fixture";
import { HELP } from "../help.ru";
import type { Route } from "../routes";
import type { SalesState } from "../types";
import { ActionsScreen } from "./Actions";
import { CompaniesScreen } from "./Companies";
import { CompanyDossier } from "./CompanyDossier";
import { EventsScreen } from "./Events";
import { MapScreen } from "./Map";
import { AlumniScreen, PeopleScreen } from "./People";
import { PersonDossier } from "./PersonDossier";
import { SettingsScreen } from "./Settings";
import { SignalsScreen } from "./Signals";

function draw(node: ReactNode, route: Route, state: SalesState = salesState()) {
  return renderToStaticMarkup(<SalesProvider value={salesCtx(state, route)}>{node}</SalesProvider>);
}

/** marks: the help keys a page draws marks for. */
function marks(html: string): Set<string> {
  return new Set([...html.matchAll(/data-help="([^"]+)"/g)].map((m) => m[1]));
}

// With every text written, every placed mark shows; the texts are put back after.
const saved = { ...HELP };
beforeAll(() => {
  for (const k of Object.keys(HELP)) {
    HELP[k] = `About ${k}`;
  }
});
afterAll(() => {
  for (const k of Object.keys(HELP)) {
    HELP[k] = saved[k];
  }
});

describe("the help marks on the screens", () => {
  it("draw nothing while the texts are empty", () => {
    for (const k of Object.keys(HELP)) {
      HELP[k] = "";
    }
    expect(marks(draw(<SignalsScreen />, { view: "signals", query: {} }, v4State())).size).toBe(0);
    for (const k of Object.keys(HELP)) {
      HELP[k] = `About ${k}`;
    }
  });

  it("explain Actions: the screen, the owner filter, each group and the batch", () => {
    const m = marks(draw(<ActionsScreen />, { view: "actions", query: {} }));
    for (const k of ["nav.actions", "common.category", "actions.filter.owner", "actions.rows", "actions.group.connect", "actions.group.update", "actions.batch"]) {
      expect(m).toContain(k);
    }
  });

  it("explain the map's filters, facets, axes and legend", () => {
    const m = marks(draw(<MapScreen />, { view: "map", query: {} }));
    for (const k of ["nav.map", "map.filter.attention", "map.filter.attention_only", "map.region", "map.sector", "map.axis.x", "map.axis.y", "map.quadrants", "map.legend.ring", "map.zoom"]) {
      expect(m).toContain(k);
    }
  });

  it("explain the tables' filters and column headers, once per column", () => {
    const html = draw(<CompaniesScreen />, { view: "companies", query: {} });
    const m = marks(html);
    for (const k of ["nav.companies", "companies.filter.due", "companies.col.warmth", "companies.col.coverage", "companies.col.people_pass"]) {
      expect(m).toContain(k);
    }
    expect(html.split('data-help="companies.col.warmth"').length - 1).toBe(1);
    const people = marks(draw(<PeopleScreen />, { view: "people", query: {} }));
    expect(people).toContain("people.col.touches");
    expect(people).toContain("people.filter.ready");
    const base = salesState();
    const withAlumnus = { ...base, people: base.people.map((p, i) => (i === 0 ? { ...p, alumni: true } : p)) };
    expect(marks(draw(<AlumniScreen />, { view: "alumni", query: {} }, withAlumnus))).toContain("alumni.col.leftco");
  });

  it("explain the signal filters and the parts of a row, once each", () => {
    const html = draw(<SignalsScreen />, { view: "signals", query: {} }, v4State());
    const m = marks(html);
    for (const k of ["nav.signals", "signals.urgency", "signals.period", "signals.filter.at_events", "signals.filter.by_date", "signals.row.person", "signals.row.tender"]) {
      expect(m).toContain(k);
    }
    expect(html.split('data-help="signals.row.tender"').length - 1).toBe(1);
  });

  it("explain the events' filters and their calls for papers", () => {
    const m = marks(draw(<EventsScreen />, { view: "events", query: {} }, v4State()));
    for (const k of ["nav.events", "events.kind", "events.role", "events.region", "events.row.cfp"]) {
      expect(m).toContain(k);
    }
  });

  it("explain the company dossier: scores, people, park and the hand-over", () => {
    const state = salesState();
    const m = marks(draw(<CompanyDossier id={state.companies[0].id} />, { view: "company", id: state.companies[0].id, query: {} }, state));
    for (const k of ["nav.company", "company.park", "company.push", "dossier.scores", "dossier.what_moved", "company.people", "company.people.col.touches", "dossier.content", "dossier.timeline"]) {
      expect(m).toContain(k);
    }
  });

  it("explain the person dossier: the stages, the next step and the thresholds", () => {
    const state = salesState();
    const p = state.people.find((x) => ["cold", "warming", "ready", "invited"].includes(x.stage)) ?? state.people[0];
    const m = marks(draw(<PersonDossier id={p.id} />, { view: "person", id: p.id, query: {} }, state));
    for (const k of ["nav.person", "person.stepper", "person.next_step", "person.quick_log", "dossier.scores"]) {
      expect(m).toContain(k);
    }
  });

  it("explain every setting", () => {
    const m = marks(draw(<SettingsScreen />, { view: "settings", query: {} }));
    for (const k of ["nav.settings", "settings.rhythm", "settings.stale_days", "settings.batch_size", "settings.fx", "settings.deal_title_suffix", "settings.mail.warmup_floor", "settings.research_rules"]) {
      expect(m).toContain(k);
    }
  });
});
