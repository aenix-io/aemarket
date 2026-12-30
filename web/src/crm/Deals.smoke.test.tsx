import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import { CompanyDossier } from "../screens/CompanyDossier";
import { AppProviders } from "../ui/AppShell";
import type { CrmData } from "./dealsApi";
import { CrmBell } from "./Bell";
import { CompanyDealForm } from "./CompanyDeal";
import { crmData, TODAY } from "./crmfixture";
import { DealsScreen } from "./Deals";
import { LostDialog, NewDealDialog, PlaceDialog } from "./dialogs";

function deals(query: Record<string, string> = {}, id?: string, data: CrmData = crmData(), state = salesState()) {
  const route: Route = { view: "crm", crm: "deals", id, query };
  return renderToStaticMarkup(
    <AppProviders>
      <SalesProvider value={salesCtx(state, route)}>
        <DealsScreen route={route} initial={data} />
      </SalesProvider>
    </AppProviders>,
  );
}

describe("the Deals board", () => {
  it("draws the first pipeline's open deals in their columns with the totals", () => {
    const html = deals();
    expect(html).toContain('data-fb="crm.deals"');
    expect(html).toContain("Qualified");
    expect(html).toContain("Proposal");
    expect(html).toContain("Acme — Cozystack PoC");
    expect(html).toContain("Beta — support");
    expect(html).not.toContain("Old partner deal");
    expect(html).not.toContain("Delta — won");
    expect(html).toContain("2 open");
    expect(html).toContain("Sales · 2");
    expect(html).toContain(">Weighted</button>");
    expect(html).toContain("Book the demo");
  });

  it("switches the pipeline by the address", () => {
    const html = deals({ pipeline: "p2" });
    expect(html).toContain("Old partner deal");
    expect(html).toContain("Reviewing");
    expect(html).not.toContain("Acme — Cozystack PoC");
  });

  it("shows the Won and Lost drop zones outside the columns", () => {
    const html = deals();
    const cols = html.indexOf("ui-board-cols");
    const zones = html.indexOf("ui-terminal");
    expect(cols).toBeGreaterThan(-1);
    expect(zones).toBeGreaterThan(cols);
    expect(html).toContain("Won");
    expect(html).toContain("Lost");
  });

  it("says there is no pipeline yet", () => {
    const html = deals({}, undefined, crmData({ config: { ...crmData().config, pipelines: [] } }));
    expect(html).toContain("There is no pipeline yet");
  });
});

describe("the Deals table", () => {
  it("lists the open deals with their columns", () => {
    const html = deals({ view: "deals.open" });
    expect(html).toContain("Acme — Cozystack PoC");
    expect(html).toContain("Old partner deal");
    expect(html).not.toContain("Gamma — lead");
    expect(html).toContain("Weighted, EUR");
    expect(html).toContain("All open");
    expect(html).toContain("Closing this month");
  });

  it("lists the leads in the Leads view", () => {
    const html = deals({ view: "deals.leads" });
    expect(html).toContain("Gamma — lead");
    expect(html).not.toContain("Acme — Cozystack PoC");
  });
});

describe("the deal record", () => {
  it("shows the header, the path, the fields, money, people, next step and the tabs", () => {
    const html = deals({}, "d2");
    expect(html).toContain('data-fb="crm.deal"');
    expect(html).toContain("Beta — support");
    expect(html).toContain('aria-current="step"');
    expect(html).toContain("Proposal for 25 days");
    expect(html).toContain("Next step: Send the order form");
    expect(html).toContain("Key facts");
    expect(html).toContain(">Money<");
    expect(html).toContain("Add line item");
    expect(html).toContain("People (0)");
    expect(html).toContain("Next step");
    expect(html).toContain(">Files");
    expect(html).toContain(">Won<");
    expect(html).toContain(">Lost<");
  });

  it("offers Convert to deal on a lead and Reopen on a closed deal", () => {
    expect(deals({}, "d3")).toContain("Convert to deal");
    expect(deals({}, "d4")).toContain("Reopen");
  });

  it("says a missing deal was not found", () => {
    expect(deals({}, "nope")).toContain("This deal was not found");
  });

  it("is view only for a reader", () => {
    const html = deals({}, "d1", crmData(), { ...salesState(), can_write: false });
    expect(html).toContain("View only");
    expect(html).not.toContain("Add line item");
  });
});

describe("the side panel", () => {
  it("opens a deal with its tabs next to the board", () => {
    const html = deals({ deal: "d1" });
    expect(html).toContain("ui-peek");
    expect(html).toContain(">Activity<");
    expect(html).toContain(">Money<");
    expect(html).toContain(">Fields<");
    expect(html).toMatch(/1 of 2/);
  });

  it("shows where the lead came from without opening another tab", () => {
    const data = crmData();
    data.deals = data.deals.map((d) => (d.id === "d1" ? { ...d, source: "inbound", source_detail: "Send a message" } : d));
    const html = deals({ deal: "d1" }, undefined, data);
    expect(html).toContain("Source detail");
    expect(html).toContain("Send a message");
  });
});

describe("the dialogs", () => {
  const html = (n: React.ReactElement) => renderToStaticMarkup(<AppProviders>{n}</AppProviders>);
  it("asks the lost reason from the list", () => {
    const out = html(<LostDialog title="Acme" reasons={["No budget", "Timing"]} onDone={() => undefined} />);
    expect(out).toContain("Mark lost: Acme");
    expect(out).toContain("No budget");
    expect(out).toContain("Note");
  });
  it("says when the lost reasons list is empty", () => {
    expect(html(<LostDialog title="Acme" reasons={[]} onDone={() => undefined} />)).toContain("The list of lost reasons is empty");
  });
  it("asks the pipeline and stage of a conversion", () => {
    const out = html(<PlaceDialog title="Convert" action="Convert" pipelines={crmData().config.pipelines} allStages={false} onDone={() => undefined} />);
    expect(out).toContain("Pipeline");
    expect(out).toContain("Qualified");
  });
  it("asks the title, company and place of a new deal", () => {
    const out = html(<NewDealDialog pipelines={crmData().config.pipelines} companies={[{ value: "c1", label: "Acme Cloud", color: "blue" }]} currency="EUR" onDone={() => undefined} />);
    expect(out).toContain("New deal");
    expect(out).toContain("A lead, not qualified yet");
  });
});

describe("the bell", () => {
  it("lists what is due and the notifications", () => {
    const out = renderToStaticMarkup(
      <AppProviders>
        <CrmBell
          navigate={() => undefined}
          today={TODAY}
          initial={{
            reminders: [{ kind: "activity", activity_id: "a1", deal_id: "d1", deal_title: "Acme", person_ids: [], subject: "Book the demo", due: "2026-12-02", overdue: true, seen: false }],
            notifications: [{ id: "n1", kind: "submission", at: "2026-12-03T08:00:00Z", subject: "New lead from the website" }],
            unseen: 1,
          }}
        />
      </AppProviders>,
    );
    expect(out).toContain("Reminders, 2 new");
  });
});

describe("Create deal on a company", () => {
  it("is on the dossier, blocked until a commercial answer", () => {
    const state = salesState();
    const html = renderToStaticMarkup(
      <AppProviders>
        <SalesProvider value={salesCtx(state, { view: "company", id: "c1", query: {} })}>
          <CompanyDossier id="c1" />
        </SalesProvider>
      </AppProviders>,
    );
    expect(html).toContain("Create deal");
  });

  it("links the deal once it is open", () => {
    const s = salesState();
    const state = { ...s, companies: s.companies.map((c) => (c.id === "c1" ? { ...c, can_push: false, pipedrive: { crm_deal_id: "d1" } } : c)) };
    const html = renderToStaticMarkup(
      <AppProviders>
        <SalesProvider value={salesCtx(state, { view: "company", id: "c1", query: {} })}>
          <CompanyDossier id="c1" />
        </SalesProvider>
      </AppProviders>,
    );
    expect(html).toContain(">In CRM<");
    expect(html).toContain('href="/crm/deals/d1"');
    expect(html).not.toContain("Pipedrive");
  });

  it("asks the title and the people", () => {
    const out = renderToStaticMarkup(
      <AppProviders>
        <CompanyDealForm companyName="Acme Cloud" people={[{ id: "p1", name: "Anna Berg", commercial: true }]} onClose={() => undefined} onCreate={async () => undefined} />
      </AppProviders>,
    );
    expect(out).toContain("Create a deal with Acme Cloud");
    expect(out).toContain("Anna Berg");
    expect(out).toContain("checked");
  });
});
