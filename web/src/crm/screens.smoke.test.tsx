import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { parseRoute, type Route } from "../routes";
import { AppProviders } from "../ui/AppShell";
import type { Deliverability } from "./campaignsApi";
import type { FormView, Submission } from "./formsApi";
import Campaigns, { RampChart } from "./Campaigns";
import Forms from "./Forms";
import Mail from "./Mail";
import { SubmissionDetail } from "./Submissions";

const draw = (route: Route, node: React.ReactElement, admin = true) =>
  renderToStaticMarkup(
    <AppProviders>
      <SalesProvider value={salesCtx({ ...salesState(), can_admin: admin }, route)}>{node}</SalesProvider>
    </AppProviders>,
  );

describe("CRM screens render", () => {
  it("draws every tab of Email campaigns and Forms while loading", () => {
    for (const path of ["/campaigns", "/campaigns/deliverability", "/campaigns/suppressions", "/campaigns/c1"]) {
      const r = parseRoute(path, "");
      expect(() => draw(r, <Campaigns route={r} />)).not.toThrow();
    }
    expect(draw(parseRoute("/campaigns", ""), <Campaigns route={parseRoute("/campaigns", "")} />)).toContain("<h1");
    for (const path of ["/forms", "/forms/submissions", "/forms/review", "/forms/f1"]) {
      const r = parseRoute(path, "");
      expect(() => draw(r, <Forms route={r} />)).not.toThrow();
    }
    expect(draw(parseRoute("/forms/review", ""), <Forms route={parseRoute("/forms/review", "")} />)).toContain("CFP review");
  });

  it("keeps the suppression list to admins", () => {
    const r = parseRoute("/campaigns/suppressions", "");
    expect(draw(r, <Campaigns route={r} />, false)).toContain("Only admins");
    expect(draw(r, <Campaigns route={r} />, true)).not.toContain("Only admins");
  });

  it("draws the mail screen with its filters", () => {
    const r = parseRoute("/crm/mail", "?link=unlinked");
    const out = draw(r, <Mail route={r} />);
    expect(out).toContain("Your mailboxes");
    expect(out).toContain("Not linked");
  });

  it("draws the warm-up plan from the deliverability report", () => {
    const d: Deliverability = {
      sending_domain: "mail.example.com",
      main_domain: "example.com",
      checked_at: "2026-12-17T10:00:00Z",
      blocking: false,
      checks: [],
      allowance: 50,
      sent_today: 10,
      history: [{ day: "2026-12-16", sent: 40, bounced: 1, complained: 0 }],
      suppressed: 3,
      relay: true,
      bounce_hook: true,
      ramp: { start: 50, growth: 1.5, max_bounce_rate: 0.02, max_complaint_rate: 0.001, max: 2000 },
    };
    const out = renderToStaticMarkup(<RampChart d={d} />);
    expect(out).toContain("<svg");
    expect(out).toContain("50, 75");
    expect(out).toContain("bounce rate 2.5%");
  });

  it("lists a submission's answers in form order with what it created", () => {
    const form = { id: "f1", slug: "demo", title: "Demo", fields: [{ key: "email", label: "Email", type: "email" }, { key: "topic", label: "Topic", type: "text" }] } as unknown as FormView;
    const s = { id: "s1", form_id: "f1", at: "2026-12-17T10:00:00Z", status: "new", answers: { topic: "GPU", email: "a@example.com" }, deal_id: "d1", deal: "Example deal", utm: { source: "newsletter" } } as unknown as Submission;
    const out = renderToStaticMarkup(<SubmissionDetail s={s} form={form} navigate={() => undefined} />);
    expect(out.indexOf("Email")).toBeLessThan(out.indexOf("Topic"));
    expect(out).toContain("Example deal");
    expect(out).toContain("UTM source");
  });

  it("says why a submission waits and hides the speakers of a blind review", () => {
    const form = { id: "f1", slug: "cfp", title: "CFP", fields: [{ key: "email", label: "Email", type: "email" }, { key: "talk", label: "Talk", type: "text" }] } as unknown as FormView;
    const held = { id: "s1", form_id: "f1", at: "2026-12-17T10:00:00Z", status: "held", spam_reason: "too fast", answers: { email: "a@example.com", talk: "GPU" } } as unknown as Submission;
    expect(renderToStaticMarkup(<SubmissionDetail s={held} form={form} navigate={() => undefined} />)).toContain("Held for review: too fast.");
    const blind = { id: "s2", form_id: "f1", at: "2026-12-17T10:00:00Z", status: "new", speakers_hidden: true, answers: { talk: "GPU" } } as unknown as Submission;
    const out = renderToStaticMarkup(<SubmissionDetail s={blind} form={form} navigate={() => undefined} />);
    expect(out).toContain("hidden until the committee");
    expect(out).not.toContain("Email");
    expect(out).not.toContain("Where it came from");
  });
});
