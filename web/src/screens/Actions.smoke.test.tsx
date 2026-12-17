import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import type { Route } from "../routes";
import type { ActionGroup } from "../types";
import { ActionsScreen, filterActions, splitIdle } from "./Actions";

function draw(query: Route["query"] = {}, state = salesState()) {
  return renderToStaticMarkup(
    <SalesProvider value={salesCtx(state, { view: "actions", query })}>
      <ActionsScreen />
    </SalesProvider>,
  );
}

// Actions is the landing tab: the server's groups in its order, each counted,
// each row saying why and what its button records; one category at a time.
describe("the Actions screen", () => {
  it("lists the groups with work in the server's order with their counts, the empty ones on one line below", () => {
    const html = draw({ cat: "all" });
    const order = ["Hand over", "Write", "Connect", "Like or comment", "Start warming", "React to news", "Update data"];
    let at = -1;
    for (const t of order) {
      const i = html.indexOf(`>${t} <span class="sales-count">`);
      expect(i, t).toBeGreaterThan(at);
      at = i;
    }
    expect(html).toContain('data-fb="actions.group.engage"');
    const idle = html.indexOf('data-fb="actions.idle"');
    expect(idle).toBeGreaterThan(at);
    expect(idle).toBeLessThan(html.indexOf('data-fb="actions.batch"'));
    const line = html.slice(idle, html.indexOf("</p>", idle));
    for (const t of ["Nothing to do today:", "Invite as a guest", "Share the piece made for them", "Ping"]) {
      expect(line).toContain(t);
    }
    expect(html).not.toContain(">Ping <span class=\"sales-count\">");
  });

  it("puts Start warming above an empty Like or comment", () => {
    const s = salesState();
    const html = draw({ cat: "all" }, { ...s, actions: s.actions.map((g) => (g.kind === "engage" ? { ...g, items: [] } : g)) });
    expect(html.indexOf(">Start warming <span")).toBeGreaterThan(-1);
    expect(html.indexOf(">Start warming <span")).toBeLessThan(html.indexOf("Like or comment"));
  });

  it("keeps each group's help mark on its heading line but out of the heading", () => {
    const html = draw({ cat: "all" });
    const head = html.slice(html.indexOf('id="sales-act-start-h"'));
    expect(head.slice(0, head.indexOf("</h2>"))).not.toContain("help-tip");
    expect(head.slice(head.indexOf("</h2>"), head.indexOf("</div>"))).toContain('data-help="actions.group.start"');
  });

  it("shows the reasons and what each button records", () => {
    const html = draw({ cat: "all" });
    expect(html).toContain("Talk at KubeCon: “Running VMs on Kubernetes”");
    expect(html).toContain("Log: Offer sent");
    expect(html).toContain("Log: Request sent");
    expect(html).toContain("Create deal…");
    expect(html).toContain(">People checked</button>");
    expect(html).toContain("Their activity on LinkedIn");
  });

  it("starts warming the batch's cold people: title and company, their activity, a comment to log", () => {
    const html = draw({ cat: "all" });
    const row = html.slice(html.indexOf('data-fb="actions.group.start"'), html.indexOf('data-fb="actions.group.news"'));
    expect(row).toContain(">Start warming <span class=\"sales-count\">1</span>");
    expect(row).toContain('data-help="actions.group.start"');
    expect(row).toContain("Greta Holm");
    expect(row).toContain("Head of Platform · Gamma Hosting");
    expect(row).toContain('href="https://www.linkedin.com/in/gretaholm/recent-activity/all/"');
    expect(row).toContain("Their activity on LinkedIn");
    expect(row).toContain("Log: Commented");
  });

  it("shows one category at a time, Dream 100 first", () => {
    const html = draw();
    expect(html).toContain("Anna Berg");
    expect(html).not.toContain("Ravi Menon");
    const community = draw({ cat: "community" });
    expect(community).toContain("Ravi Menon");
    expect(community).not.toContain("Anna Berg");
    expect(community).not.toContain("Bob Ito");
  });

  it("keeps today's batch as a section, folded until opened", () => {
    const html = draw({ cat: "all" });
    expect(html).toContain("Today&#x27;s batch");
    expect(html).not.toContain('aria-label="Gamma Hosting"');
    expect(draw({ cat: "all", batch: "open" })).toContain('aria-label="Gamma Hosting"');
  });

  it("shows six rows of a long group and the rest on request", () => {
    const s = salesState();
    const write = s.actions.find((g) => g.kind === "write")!;
    const many = { ...write, items: Array.from({ length: 9 }, (_, i) => ({ ...write.items[0], person_id: i === 0 ? "p3" : `x${i}` })) };
    const html = draw({ cat: "all" }, { ...s, actions: s.actions.map((g) => (g.kind === "write" ? many : g)) });
    expect(html).toContain("Show all 9");
  });

  it("gives a reader no buttons that write", () => {
    const html = draw({ cat: "all" }, { ...salesState(), can_write: false });
    expect(html).not.toContain("Log: ");
    expect(html).not.toContain("Create deal…");
    expect(html).toContain("Anna Berg");
  });

  it("filters by owner", () => {
    const s = salesState();
    const groups = filterActions(s.actions.map((g) => ({ ...g, items: g.items.map((i, n) => ({ ...i, owner: n === 0 ? "kvaps" : "tym83" })) })), "all", "kvaps");
    expect(groups.flatMap((g) => g.items).every((i) => i.owner === "kvaps")).toBe(true);
  });
});

describe("splitIdle", () => {
  const g = (kind: string, n: number) => ({ kind, title: kind, items: Array.from({ length: n }, () => ({ category: "dream100", reasons: [] })) }) as unknown as ActionGroup;

  it("keeps the order of the groups with work and moves the empty ones aside", () => {
    const { busy, idle } = splitIdle([g("act_now", 1), g("engage", 0), g("start", 3), g("ping", 0)], new Set());
    expect(busy.map((x) => x.kind)).toEqual(["act_now", "start"]);
    expect(idle.map((x) => x.kind)).toEqual(["engage", "ping"]);
  });

  it("keeps a group whose rows were all done in this visit where it was, for its undo", () => {
    const { busy, idle } = splitIdle([g("engage", 0), g("start", 1)], new Set(["engage"]));
    expect(busy.map((x) => x.kind)).toEqual(["engage", "start"]);
    expect(idle).toEqual([]);
  });

  it("shows the post to comment on first, its line among the reasons, and the activity as a second link", () => {
    const html = draw({ cat: "all" });
    const row = html.slice(html.indexOf('data-fb="actions.group.start"'), html.indexOf('data-fb="actions.group.news"'));
    expect(row).toContain('href="https://www.linkedin.com/posts/gretaholm-sovereign-1"');
    expect(row).toContain(">The post</a>");
    expect(row).toContain("On sovereign cloud in the Nordics");
    expect(row.indexOf(">The post</a>")).toBeLessThan(row.indexOf("Their activity on LinkedIn"));
    expect(row).toContain(">Change post</button>");
    expect(row).toContain(">Exclude</button>");
    expect(row).toContain("✓ Ready for tym83");
  });

  it("offers Ready on every person's and company's row, Add post on comment rows, and Exclude a person on Update data", () => {
    const html = draw({ cat: "all" });
    expect(html).toContain(">Ready</button>");
    const engage = html.slice(html.indexOf('data-fb="actions.group.engage"'), html.indexOf('data-fb="actions.group.start"'));
    expect(engage).toContain(">Add post</button>");
    const update = html.slice(html.indexOf('data-fb="actions.group.update"'), html.indexOf('data-fb="actions.batch"'));
    expect(update).toContain("Exclude a person…");
    expect(html).toContain('data-help="actions.row.ready"');
    expect(engage).toContain('data-help="actions.row.add_post"');
    expect(html).toContain('data-help="actions.view.prepared"');
  });

  it("says how many rows are prepared for whom today", () => {
    expect(draw({ cat: "all" })).toContain("to do today · 2 prepared for tym83 today ·");
  });

  it("shows only the rows prepared for the signed-in user in the prepared view, groups and categories kept", () => {
    const html = draw({ cat: "all", view: "prepared" });
    expect(html).toContain('aria-pressed="true">Prepared for me</button>');
    expect(html).toContain(">Start warming <span class=\"sales-count\">1</span>");
    expect(html).toContain(">Update data <span class=\"sales-count\">1</span>");
    expect(html).not.toContain(">Write <span");
    expect(html).not.toContain("Anna Berg");
    expect(html).toContain("2 to do today");
  });

  it("says so when nothing is prepared for the signed-in user", () => {
    const html = draw({ cat: "all", view: "prepared" }, { ...salesState(), me: "leonella" });
    expect(html).toContain("Nothing is prepared for leonella today.");
  });

  it("leaves the prep controls out for a reader", () => {
    const html = draw({ cat: "all" }, { ...salesState(), can_write: false });
    expect(html).not.toContain(">Ready</button>");
    expect(html).not.toContain(">Add post</button>");
    expect(html).not.toContain(">Exclude</button>");
    expect(html).toContain(">The post</a>");
  });
});

describe("snoozing and a person's post in the Actions", () => {
  it("offers Snooze next to Exclude in Start warming and Snooze a person on Update data", () => {
    const html = draw({ cat: "all" });
    const start = html.slice(html.indexOf('data-fb="actions.group.start"'), html.indexOf('data-fb="actions.group.news"'));
    expect(start.indexOf(">Exclude</button>")).toBeLessThan(start.indexOf(">Snooze</button>"));
    expect(start).toContain('data-help="actions.row.snooze"');
    const update = html.slice(html.indexOf('data-fb="actions.group.update"'), html.indexOf('data-fb="actions.batch"'));
    expect(update).toContain("Snooze a person…");
  });

  it("offers To person's row on news that is a person's LinkedIn post, and only there", () => {
    expect(draw({ cat: "all" })).not.toContain("To person&#x27;s row");
    const s = salesState();
    const state = { ...s, signals: s.signals.map((x) => (x.id === "s1" ? { ...x, url: "https://www.linkedin.com/posts/anna_sovereign-ai-activity-1" } : x)) };
    const html = draw({ cat: "all" }, state);
    const news = html.slice(html.indexOf('data-fb="actions.group.news"'), html.indexOf('data-fb="actions.group.update"'));
    expect(news).toContain("To person&#x27;s row</button>");
    expect(news).toContain('data-help="actions.row.to_person"');
  });

  it("leaves Snooze out for a reader", () => {
    const html = draw({ cat: "all" }, { ...salesState(), can_write: false });
    expect(html).not.toContain(">Snooze</button>");
  });
});
