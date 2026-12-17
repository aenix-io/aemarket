import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { bodyParts } from "../DraftRow";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import type { SalesState } from "../types";
import { ActionsScreen } from "./Actions";
import { MailboxesScreen } from "./Mailboxes";
import { PlaybookPreview, SequencesScreen } from "./Sequences";

function draw(view: Route["view"], el: ReactElement, query: Route["query"] = {}, state: SalesState = salesState()) {
  return renderToStaticMarkup(<SalesProvider value={salesCtx(state, { view, query })}>{el}</SalesProvider>);
}

describe("the Mailboxes screen", () => {
  it("lists each mailbox with today's cap, the warm-up score and its state", () => {
    const admin = salesState();
    admin.can_admin = true;
    const html = draw("mailboxes", <MailboxesScreen />, {}, admin);
    expect(html).toContain("timur@aenix.io");
    expect(html).toContain("<strong>3</strong> <span class=\"sales-muted\">of 38 today</span>");
    expect(html).toContain('aria-valuenow="86"');
    expect(html).toContain(">Sending<");
    expect(html).toContain("andrei@aenix.io is paused");
    expect(html).toContain(">Resume<");
    expect(html).toContain("Connect a Google mailbox");
    expect(html).toContain("at least 70");
  });

  it("lets an editor connect a mailbox and manage only their own", () => {
    const s = salesState();
    s.can_admin = false;
    s.can_write = true;
    s.mailboxes = s.mailboxes.map((m, i) => ({ ...m, owner: i === 0 ? s.me : "someone-else" }));
    const html = draw("mailboxes", <MailboxesScreen />, {}, s);
    expect(html).toContain("Connect a Google mailbox");
    expect(html).toContain("You connect and manage your own mailbox");
    expect(html.match(/>Pause</g)?.length ?? 0).toBe(1);
    expect(html).not.toContain(">Resume<");
    expect(html).not.toContain("Read warm-up scores now");
  });

  it("says why a mailbox cannot be connected instead of offering the button", () => {
    const s = salesState();
    s.connectors = { ...s.connectors, mail: { configured: false, can_connect: false, why: "set AEMARKET_GOOGLE_CLIENT_ID" } };
    const html = draw("mailboxes", <MailboxesScreen />, {}, s);
    expect(html).not.toContain("Connect a Google mailbox");
    expect(html).toContain("set AEMARKET_GOOGLE_CLIENT_ID");
  });
});

describe("the Sequences screen", () => {
  it("lists the running and paused sequences with what each waits for", () => {
    const html = draw("sequences", <SequencesScreen />);
    expect(html).toContain("Dream 100 — warm intro");
    expect(html).toContain("Email: intro");
    expect(html).toContain("a draft to Arno Diaz waits for approval");
    expect(html).toContain(">Paused<");
    expect(html).toContain(">holidays<");
    expect(html).toContain(">Pause<");
    expect(html).toContain(">Resume<");
    expect(html).toContain("Switch person…");
  });

  it("shows the templates with their approval", () => {
    const html = draw("sequences", <SequencesScreen />, { part: "templates", tpl: "intro" });
    expect(html).toContain("Approved by tym83 on 2026-11-30");
    const follow = draw("sequences", <SequencesScreen />, { part: "templates", tpl: "follow-up" });
    expect(follow).toContain("Approve this text");
  });

  it("previews a playbook's steps in words", () => {
    const html = draw("sequences", <PlaybookPreview pb={salesState().playbooks[0]} />);
    expect(html).toContain("Email from the template “intro”");
    expect(html).toContain("when the person is connected or further");
    expect(html).toContain("skipped when they replied");
    expect(html).toContain("when no reply 10d after our email or the address bounced or the person left");
    expect(html).toContain("News of relevance 3 or more restarts it at “intro”");
  });
});

describe("Actions with the sequences", () => {
  it("puts the approval queue and the LinkedIn tasks right after the hand-over", () => {
    const html = draw("actions", <ActionsScreen />, { cat: "all" });
    const order = ["Hand over", "Approve and send", "LinkedIn tasks from sequences", "Write"];
    let at = -1;
    for (const t of order) {
      const i = html.indexOf(`>${t} <span class="sales-count">`);
      expect(i, t).toBeGreaterThan(at);
      at = i;
    }
  });

  it("shows the email as it goes, with the paragraph slot and the buttons", () => {
    const html = draw("actions", <ActionsScreen />, { cat: "all" });
    expect(html).toContain("Acme Cloud and Cozystack");
    expect(html).toContain("arno@acme.example");
    expect(html).toContain('aria-label="The paragraph for this person"');
    expect(html).toContain("Approve and send</button>");
    expect(html).toContain(">Skip</button>");
    expect(html).toContain("Done: Commented on a post");
  });

  it("splits a body around its paragraph line", () => {
    expect(bodyParts("Hi Arno,\n\n{{personal}}\n\nBest")).toEqual({ before: "Hi Arno,\n", after: "\nBest", hasSlot: true });
    expect(bodyParts("No slot").hasSlot).toBe(false);
  });
});
