// @vitest-environment jsdom
//
// Accessibility check of the main screens: each is drawn from the made-up
// fixture into a page and run through axe-core (WCAG 2.2 A and AA rules).
// A serious or critical violation fails the test. Colour contrast needs a
// real layout, so it is checked on the tokens in contrast.test.ts and in
// the browser audit instead.

import axe from "axe-core";
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { crmData } from "../crm/crmfixture";
import { DealsScreen } from "../crm/Deals";
import { TasksInbox, type TasksInboxProps } from "../crm/Tasks";
import type { TaskList } from "../crm/api";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import { CompanyDossier } from "../screens/CompanyDossier";
import { PersonDossier } from "../screens/PersonDossier";
import { TodayScreen } from "../screens/Today";
import { AppProviders, AppShell, Bell } from "../ui/AppShell";
import { UIKitDemo } from "../ui/Demo";

const noop = () => undefined;
const later = async () => undefined;

function page(route: Route, node: ReactElement): string {
  return renderToStaticMarkup(
    <AppProviders>
      <SalesProvider value={salesCtx(salesState(), route)}>
        <AppShell
          brand={<span>aemarket</span>}
          sections={[
            { id: "d", label: "Dream 100", icon: "star", href: "/", tabs: [{ id: "today", label: "Today", href: "/today" }] },
            { id: "crm", label: "CRM", icon: "deal", href: "/crm/deals", tabs: [{ id: "deals", label: "Deals", href: "/crm/deals" }] },
            { id: "help", label: "Help", icon: "info", href: "/help", tabs: [], bottom: true },
          ]}
          activeSection="crm"
          activeTab="deals"
          navigate={noop}
          bell={<Bell count={2}>none</Bell>}
        >
          {node}
        </AppShell>
      </SalesProvider>
    </AppProviders>,
  );
}

async function violations(markup: string): Promise<string[]> {
  document.documentElement.lang = "en";
  document.title = "aemarket";
  document.body.innerHTML = markup;
  const res = await axe.run(document.body, {
    runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] },
    rules: { "color-contrast": { enabled: false } },
    resultTypes: ["violations"],
  });
  return res.violations
    .filter((v) => v.impact === "serious" || v.impact === "critical")
    .map((v) => `${v.id} (${v.impact}): ${v.help}\n  ${v.nodes.slice(0, 3).map((n) => n.target.join(" ")).join("\n  ")}`);
}

const TODAY = "2026-12-02";
const LIST: TaskList = {
  today: TODAY,
  total: 2,
  owners: ["alice", "bob"],
  tasks: [
    { id: "t1", kind: "call", subject: "Call about the pilot", due: "2026-11-30", show_on: "2026-11-30", overdue: true, owner: "alice", deal_id: "d1", deal_title: "Northwind pilot", people: [{ id: "p1", name: "Jane Roe" }] },
    { id: "t2", kind: "task", subject: "Send the security answers", due: TODAY, due_time: "15:00", show_on: TODAY, overdue: false, owner: "alice", company_id: "c1", company_name: "Contoso", people: [] },
  ],
  next_steps: [],
};
const INBOX: TasksInboxProps = {
  list: LIST,
  done: { ...LIST, tasks: [], total: 0 },
  error: null,
  retry: noop,
  me: "alice",
  today: TODAY,
  owner: "me",
  view: "open",
  kinds: [],
  groupBy: "due",
  search: "",
  selected: "t:t1",
  leaving: new Set(),
  canWrite: true,
  setQuery: noop,
  onDone: noop,
  onReopen: noop,
  onSnooze: noop,
  onReschedule: noop,
  onUpdate: later,
  onUpdateStep: later,
  onCreate: later,
  onDelete: noop,
  onReassign: noop,
  onOpenRecord: noop,
};

const deals = (id?: string): [Route, ReactElement] => {
  const route: Route = { view: "crm", crm: "deals", id, query: {} };
  return [route, <DealsScreen route={route} initial={crmData()} />];
};

const SCREENS: Record<string, () => [Route, ReactElement]> = {
  "the Deals board": () => deals(),
  "a deal's page": () => deals("d2"),
  "the tasks inbox": () => [{ view: "crm", crm: "tasks", query: {} }, <TasksInbox {...INBOX} />],
  "the Today screen": () => [{ view: "today", query: {} }, <TodayScreen />],
  "a company dossier": () => [{ view: "company", id: "c1", query: {} }, <CompanyDossier id="c1" />],
  "a person dossier": () => [{ view: "person", id: "p1", query: {} }, <PersonDossier id="p1" />],
  "the UI kit (fields, timeline, composer, tables)": () => [{ view: "today", query: {} }, <UIKitDemo />],
};

describe("axe-core finds no serious or critical violation on", () => {
  for (const [name, draw] of Object.entries(SCREENS)) {
    it(name, async () => {
      const [route, node] = draw();
      expect(await violations(page(route, node))).toEqual([]);
    });
  }
});
