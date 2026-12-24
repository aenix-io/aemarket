// @vitest-environment jsdom
//
// The Portal tab: what an employee sees and what is sent when they decide.
// Made-up people and companies only.

import axe from "axe-core";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { AppProviders } from "../ui/AppShell";
import { PortalTab, warningText } from "./CompanyPortal";
import type { CompanyPortal, PortalMember, PortalSpace } from "./portalApi";
import { portalApi } from "./portalApi";
import { useLoad } from "./useLoad";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const acme = { id: "c1", name: "Acme", domain: "acme.example" };

function member(over: Partial<PortalMember> = {}): PortalMember {
  return { id: "m1", person_id: "p1", name: "Anna", email: "anna@acme.example", state: "active", expires_at: "2027-03-01T10:00:00Z", invited_at: "2026-12-01T10:00:00Z", invited_by: "vera", unconfirmed: false, ...over };
}

function space(members: PortalMember[], over: Partial<PortalSpace> = {}): PortalSpace {
  return { id: "s1", face: "client", company_id: "c1", state: "open", responsible: "vera", title: "Account manager", language: "en", contact: { login: "vera", name: "Vera Sales" }, needs_responsible: false, members, ...over };
}

function data(over: Partial<CompanyPortal> = {}): CompanyPortal {
  return {
    links: [{ face: "client", address: "https://clients.example.com", state: "ok", completed_at: "2026-12-01T09:59:00Z", unavailable: false }],
    spaces: [],
    people: [
      { id: "p1", name: "Anna", title: "CTO", email: "anna@acme.example", warnings: [] },
      { id: "p2", name: "Boris", email: "boris@gmail.com", warnings: ["free_mail"] },
      { id: "p3", name: "Carl", warnings: [] },
    ],
    employees: [{ login: "vera", name: "Vera Sales" }],
    days: { client: 90, partner: 365 },
    can_manage: true,
    can_confirm: true,
    ...over,
  };
}

let root: Root;
let box: HTMLElement;
let sent: { method: string; path: string; body: Record<string, unknown> }[];
let answers: Record<string, { status: number; body: unknown }>;
let current: CompanyPortal;

beforeEach(() => {
  sent = [];
  answers = {};
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      if (method === "GET") {
        return new Response(JSON.stringify(current), { status: 200 });
      }
      sent.push({ method, path, body: JSON.parse(String(init?.body ?? "{}")) });
      const a = answers[path] ?? { status: 200, body: member() };
      return new Response(JSON.stringify(a.body), { status: a.status });
    }),
  );
  box = document.createElement("div");
  document.body.replaceChildren(box);
  root = createRoot(box);
});

afterEach(() => {
  act(() => root.unmount());
  vi.unstubAllGlobals();
  vi.useRealTimers();
  document.body.innerHTML = "";
});

function Tab() {
  const portal = useLoad(() => portalApi.company("c1"), []);
  return <PortalTab company={acme} portal={portal} />;
}

async function settle() {
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function show(d: CompanyPortal) {
  current = d;
  await act(async () =>
    root.render(
      <AppProviders>
        <SalesProvider value={salesCtx({ ...salesState(), me: "vera" })}>
          <Tab />
        </SalesProvider>
      </AppProviders>,
    ),
  );
  await settle();
}

function button(name: string): HTMLButtonElement {
  const found = [...document.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") ?? b.textContent ?? "").trim() === name);
  expect(found, `a button named ${name}`).toBeDefined();
  return found as HTMLButtonElement;
}

async function press(name: string) {
  await act(async () => button(name).click());
  await settle();
}

const page = () => document.body.textContent ?? "";

describe("the Portal tab", () => {
  it("starts with an invitation, and asks about a public address before it sends", async () => {
    await show(data());
    expect(page()).toContain("Nobody from Acme has access to the client portal.");
    await press("Invite a person");
    expect(page()).toContain("Without an email address on record: Carl.");
    expect(button("Send the invitation").disabled).toBe(true);
    await press("Person: Choose a person");
    const boris = [...document.querySelectorAll("[role=option]")].find((o) => o.textContent?.includes("Boris"));
    await act(async () => boris?.dispatchEvent(new MouseEvent("click", { bubbles: true })));
    await settle();
    expect(page()).toContain("boris@gmail.com is at a public mail provider");
    expect(button("Send the invitation").disabled).toBe(true);
    await act(async () => document.querySelector<HTMLInputElement>("input[type=checkbox]")?.click());
    await press("Send the invitation");
    expect(sent).toEqual([
      {
        method: "POST",
        path: "/api/portal/companies/c1/invitations",
        body: { face: "client", person_id: "p2", email: "boris@gmail.com", days: 90, responsible: "vera", language: "en", confirmed_warnings: ["free_mail"] },
      },
    ]);
  });

  it("says that an access is closed only when the portal confirmed it", async () => {
    await show(data({ spaces: [space([member()])] }));
    answers["/api/portal/members/m1/close"] = { status: 200, body: { ...member({ state: "revoked", unconfirmed: true }), closed: false, detail: "The portal has not confirmed yet that the access is closed." } };
    await press("Close the access of Anna");
    expect(page()).toContain("signed out of the client portal at once");
    current = data({ spaces: [space([member({ state: "revoked", unconfirmed: true })])] });
    await press("Close access");
    expect(page()).not.toContain("The access of Anna is closed.");
    expect(page()).toContain("The portal has not confirmed yet that this access is closed.");
    expect(page()).toContain("Closing");
  });

  it("follows the portal while something waits, and then moves the access to the closed ones", async () => {
    vi.useFakeTimers();
    await show(data({ spaces: [space([member({ state: "revoked", unconfirmed: true })])] }));
    current = data({ spaces: [space([member({ state: "revoked", reason: "left", revoked_at: "2026-12-01T10:00:00Z" })])] });
    await act(async () => vi.advanceTimersByTime(3000));
    await settle();
    expect(page()).toContain("1 closed access");
    expect(page()).toContain("left the company");
  });

  it("shows an address that was changed on the card and invites the new one instead", async () => {
    await show(data({ spaces: [space([member({ email: "old@acme.example", card_email: "anna@acme.example" })])] }));
    expect(page()).toContain("The card now has anna@acme.example, but Anna still signs in with old@acme.example.");
    await press("Invite the new address");
    expect(page()).toContain("The access under the old address is closed.");
    await press("Send the invitation");
    expect(sent[0].body).toMatchObject({ person_id: "p1", email: "anna@acme.example", replace: true });
  });

  const stopped = data({
    links: [{ face: "client", address: "", state: "stopped", unavailable: true, difference: { id: "d1", items: [{ membership: "m1", effect: "stays_closed", name: "Anna", email: "anna@acme.example", organization: "Acme" }] } }],
  });

  it("shows what a confirmation changes, to an administrator with the button", async () => {
    await show(stopped);
    expect(page()).toContain("Anna (anna@acme.example), Acme, stays closed");
    expect(page()).toContain("guests cannot enter");
    await press("Confirm and deliver");
    expect(sent[0]).toMatchObject({ path: "/api/portal/links/client/confirm", body: { difference: "d1" } });
  });

  it("names the records the portal did not take, and says that the others are there", async () => {
    const link = { ...data().links[0], refused: [{ kind: "member" as const, name: "Anna", organization: "Acme", reason: "email is not a mail address in lower case" }] };
    await show(data({ links: [link], spaces: [space([member()])] }));
    expect(page()).toContain("Up to date, except 1 record");
    expect(page()).toContain("Anna, Acme: email is not a mail address in lower case");
    expect(page()).toContain("Everything else is delivered");
    expect((await axe.run(document.body, { rules: { "color-contrast": { enabled: false }, region: { enabled: false } } })).violations.map((v) => v.id)).toEqual([]);
  });

  it("gives an administrator the reason of a failed delivery", async () => {
    await show(data({ links: [{ ...data().links[0], state: "failing", error: "the portal reports version 9 of the access m1, which the CRM never gave it" }] }));
    expect(document.querySelector("details")?.textContent).toContain("which the CRM never gave it");
  });

  it("sends anybody else to an administrator", async () => {
    await show({ ...stopped, can_confirm: false });
    expect(page()).toContain("Ask an administrator");
  });

  it("offers a reader no decision", async () => {
    await show(data({ can_manage: false, can_confirm: false, spaces: [space([member()])] }));
    expect(page()).toContain("Anna");
    expect([...box.querySelectorAll("button")].map((b) => b.textContent)).toEqual([]);
  });

  it("keeps the reason of a refusal in the dialog", async () => {
    await show(data({ spaces: [space([member()])] }));
    answers["/api/portal/members/m1/extend"] = { status: 409, body: { detail: "This access already lasts longer, until 1 March 2028.", code: "notLonger" } };
    await press("Extend the access of Anna");
    await press("Extend");
    expect(document.querySelector("[role=dialog] [role=alert]")?.textContent).toContain("already lasts longer");
  });

  it("has no accessibility violations, with and without a dialog", async () => {
    await show(data({ spaces: [space([member(), member({ id: "m2", name: "Boris", state: "expired" }), member({ id: "m3", name: "Eve", state: "revoked", reason: "left" })])] }));
    const check = async () => (await axe.run(document.body, { rules: { "color-contrast": { enabled: false }, region: { enabled: false } } })).violations.map((v) => `${v.id}: ${v.nodes[0]?.html}`);
    expect(await check()).toEqual([]);
    await press("Invite");
    expect(await check()).toEqual([]);
  });
});

describe("warningText", () => {
  it("names what is wrong with the address", () => {
    const p = { id: "p", name: "Eve", email: "eve@other.example", warnings: [] };
    expect(warningText("other_domain", p, "Acme", "acme.example")).toBe("eve@other.example is not at acme.example, the domain of Acme.");
    expect(warningText("other_domain", p, "Acme")).toContain("has no domain on record");
  });
});
