// @vitest-environment jsdom
//
// The findings of the six-persona walkthrough (agent-proof U-14 to U-16),
// each held by a test on made-up data: the role choice when adding a
// person, the review setup of a call for papers, what stops a sequence, the
// CSV import, the deal's next task and next step, the board's ways to open a
// deal, the article editor's posts and publishing, a text kept only in the
// project folder, the title of a translation, the article list's columns,
// the palette's records, actions and screens, the sidebar that slides out
// on hover, and the owner filters that list every user with a seat.

import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import { emptyPolicy } from "../access";
import Editor from "../content/Editor";
import { articleColumns, shippedArticleViews, versionTitle } from "../content/model";
import type { ArticleView } from "../content/articleTypes";
import { SalesProvider } from "../context";
import { actionHits, actionQuery, hitCommand, recordActions, screenCommands } from "../crm/commands";
import { crmData } from "../crm/crmfixture";
import { ReviewSetup } from "../crm/CfpReview";
import { DealsScreen } from "../crm/Deals";
import type { FormView } from "../crm/formsApi";
import { BLIND_TEXT, CONFLICT_TEXT, REVIEWER_ROLE_TEXT } from "../crm/formlogic";
import { salesCtx, salesState } from "../fixture";
import { applyMapping, autoMapping, mappingProblem, parseRows, sniffDelimiter } from "../importcsv";
import type { Route } from "../routes";
import { AccessScreen, roleChoices, roleHint } from "../screens/Access";
import { ActionsScreen } from "../screens/Actions";
import { CompaniesScreen } from "../screens/Companies";
import { ImportScreen, MATCHING, UNDO_TEXT } from "../screens/Import";
import { PeopleScreen } from "../screens/People";
import { SequencesScreen } from "../screens/Sequences";
import { startChoices, stopWords } from "../sequence";
import { StartSequence } from "../SequenceParts";
import type { Playbook, SalesState } from "../types";
import { AppProviders, AppShell, PEEK_REST_MS } from "../ui/AppShell";
import { Board } from "../ui/Board";
import { flatten, KIND_WORD, rank, type Command } from "../ui/palette";
import { setUserSeats } from "../users";

/** CfpSetup: a call for papers with the review on, for the setup card. */
function CfpSetup({ reviewers, deadline }: { reviewers: string[]; deadline?: string }) {
  const form: FormView = { id: "f1", slug: "cfp", title: "CFP", fields: [], target: { kind: "none" }, active: true, review: true, reviewers, deadline, path: "/f/cfp", submissions: 0, new: 0, spam: 0, held: 0 };
  return <ReviewSetup form={form} />;
}

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });

/** serve answers the routes a test names and 204 to the rest. */
function serve(routes: Record<string, unknown>, calls: string[] = []) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? "GET"} ${url}`);
      const path = url.split("?")[0];
      if (path in routes) {
        return json(routes[path]);
      }
      return new Response("", { status: 204 });
    }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  setUserSeats([]);
  document.body.innerHTML = "";
});

/** text: the words a page shows, entities read. */
function text(html: string): string {
  const el = document.createElement("div");
  el.innerHTML = html;
  return el.textContent ?? "";
}

async function settle() {
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function mount(node: ReactElement) {
  const el = document.createElement("div");
  document.body.appendChild(el);
  const root = createRoot(el);
  await act(async () => root.render(node));
  await settle();
  return el;
}

function withSales(node: ReactElement, state: SalesState = salesState(), route: Route = { view: "today", query: {} }) {
  return (
    <AppProviders>
      <SalesProvider value={salesCtx(state, route)}>{node}</SalesProvider>
    </AppProviders>
  );
}

function click(el: Element) {
  act(() => {
    el.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
}

function buttonNamed(root: ParentNode, name: string): HTMLButtonElement | undefined {
  return [...root.querySelectorAll("button")].find((b) => b.textContent?.trim() === name);
}

describe("sven-chair: a new person gets a real role choice", () => {
  it("offers Viewer, Editor, Reviewer, Administrator and the custom roles, each with what it allows", () => {
    const policy = { ...emptyPolicy(), roles: { auditor: { verbs: ["view" as const] } } };
    const choices = roleChoices(policy);
    expect(choices.map((c) => c.label)).toEqual(["Viewer", "Editor", "Reviewer", "Administrator", "auditor"]);
    for (const c of choices) {
      expect(c.hint).toBeTruthy();
    }
    expect(roleHint("reviewer")).toContain("only the calls for papers that name them");
    expect(roleHint("viewer")).toContain("changes nothing");
    expect(roleHint("auditor", policy)).toBe("A custom role: view.");
  });

  it("draws the add row with a role picker, Reviewer chosen when the CFP settings sent the admin", async () => {
    serve({ "/api/access/policy": emptyPolicy(), "/api/access/review": { principals: [], bootstrap_admins: [] } });
    const state = { ...salesState(), can_admin: true };
    const el = await mount(withSales(<AccessScreen />, state, { view: "access", query: { role: "reviewer" } }));
    const picker = el.querySelector('[aria-label^="New person\'s role"]');
    expect(picker).not.toBeNull();
    expect(picker?.textContent).toContain("Reviewer");
    expect(el.querySelector(".access-role-hint")?.textContent).toBe(roleHint("reviewer"));
  });

  it("asks for a role before adding a person without one", async () => {
    serve({ "/api/access/policy": emptyPolicy(), "/api/access/review": { principals: [], bootstrap_admins: [] } });
    const el = await mount(withSales(<AccessScreen />, { ...salesState(), can_admin: true }, { view: "access", query: {} }));
    const id = el.querySelector<HTMLInputElement>('input[aria-label="New person\'s sign-in name"]') ?? el.querySelector<HTMLInputElement>("tbody tr:last-child input");
    expect(id).not.toBeNull();
    act(() => {
      const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
      set.call(id, "sven");
      id!.dispatchEvent(new Event("input", { bubbles: true }));
    });
    click(buttonNamed(el, "Add person")!);
    expect(el.textContent).toContain("Choose the new person's role: Viewer, Editor, Reviewer or Administrator.");
  });
});

describe("sven-chair: the Review tab shows the review setup", () => {
  it("lists the reviewers, the blind review, the conflicts rule, the deadline and the Reviewer role, with a link to Settings", () => {
    const html = text(renderToStaticMarkup(withSales(<CfpSetup reviewers={["olya", "max"]} deadline="2027-01-31T23:59:00-12:00" />)));
    expect(html).toContain("Review setup");
    expect(html).toContain("olya, max");
    expect(html).toContain(BLIND_TEXT);
    expect(html).toContain(CONFLICT_TEXT);
    expect(html).toContain(REVIEWER_ROLE_TEXT);
    expect(html).toContain("Anywhere on Earth");
    expect(html).toContain("Change in Settings");
    expect(renderToStaticMarkup(withSales(<CfpSetup reviewers={[]} />))).toContain("tab=settings");
    const none = renderToStaticMarkup(withSales(<CfpSetup reviewers={[]} />));
    expect(none).toContain("Nobody yet. Name the program committee in Settings.");
  });
});

describe("maria-ae: starting a sequence says what stops it", () => {
  const pb = (over: Partial<Playbook>): Playbook => ({ ...salesState().playbooks[0], ...over });

  it("says a reply and a meeting stop it, from the playbook's rules", () => {
    expect(stopWords(pb({ on: {} as Playbook["on"] }))).toContain("stops for the whole company when anyone there replies");
    const noReply = stopWords(pb({ on: { replied: { stop: false } } as unknown as Playbook["on"] }));
    expect(noReply).toContain("A reply does not stop it.");
    expect(noReply).toContain("bounces");
  });

  it("shows the words next to the start button", () => {
    const state = salesState();
    const html = renderToStaticMarkup(withSales(<StartSequence company={state.companies[0]} />, state));
    expect(html).toContain("sales-seq-stops");
    expect(html).toContain(stopWords(state.playbooks[0]));
  });

  it("picks the company in a searchable combobox with one entry per name", () => {
    const html = renderToStaticMarkup(withSales(<SequencesScreen />, salesState(), { view: "sequences", query: {} }));
    expect(html).toMatch(/aria-haspopup="listbox" aria-expanded="false" aria-label="Start a sequence at/);
    const choices = startChoices([
      { id: "a", name: "Equinix", people_count: 0 },
      { id: "b", name: "equinix ", domain: "equinix.com", people_count: 0 },
      { id: "c", name: "Equinix", people_count: 3 },
      { id: "d", name: "Acme", people_count: 1 },
    ]);
    expect(choices).toEqual([
      { value: "d", label: "Acme" },
      { value: "c", label: "Equinix" },
    ]);
  });
});

describe("olya-sdr: one Import screen for any CSV", () => {
  it("offers a CSV file and an Apollo export and says how existing records are handled and undone", () => {
    const html = renderToStaticMarkup(withSales(<ImportScreen />, salesState(), { view: "import", query: {} }));
    expect(html).toContain("Import people and companies");
    expect(html).toContain("A CSV file");
    expect(html).toContain("An Apollo export");
    expect(html).toContain("How existing people and companies are handled");
    expect(html).toContain(MATCHING);
    expect(html).toContain(UNDO_TEXT);
  });

  it("maps a badge scanner's columns, lets a column be left out and rewrites the header for the server", () => {
    const csv = "First Name;Last Name;Company;E-mail;Badge ID\nAnna;Berg;Acme;anna@acme.io;77\n";
    const delim = sniffDelimiter(csv);
    expect(delim).toBe(";");
    const { rows } = parseRows(csv, delim, 5);
    const mapping = autoMapping(rows[0]);
    expect(mapping.slice(0, 4)).toEqual(["firstname", "lastname", "company", "email"]);
    expect(mapping[4]).toBe("");
    expect(mappingProblem(mapping)).toBe("");
    expect(mappingProblem(["", "", "", "", ""])).not.toBe("");
    const out = applyMapping(csv, mapping);
    expect(out.split("\n")[0]).toBe("firstname;lastname;company;email;skipped column 5");
    expect(out.split("\n")[1]).toBe("Anna;Berg;Acme;anna@acme.io;77");
  });

  it("is reachable from the palette and the people and company lists", () => {
    const go: string[] = [];
    const cmds = screenCommands((h) => go.push(h), true, false);
    const top = flatten(rank(cmds, "import csv", []))[0];
    expect(top.label).toBe("Import CSV");
    top.run?.({ alt: false });
    expect(go).toEqual(["/import"]);
    const state = salesState();
    for (const view of ["companies", "people"] as const) {
      const html = renderToStaticMarkup(withSales(view === "companies" ? <CompaniesScreen /> : <PeopleScreen />, state, { view, query: {} }));
      expect(html).toContain('href="/import"');
      expect(html).toContain("Import CSV");
    }
  });
});

describe("maria-ae: the deal's next task and next step", () => {
  const draw = (id: string | undefined, query: Record<string, string> = {}) => {
    const route: Route = { view: "crm", crm: "deals", id, query };
    return renderToStaticMarkup(withSales(<DealsScreen route={route} initial={crmData()} />, salesState(), route));
  };

  it("names the open task and the Next step field apart", () => {
    const d1 = draw("d1");
    expect(d1).toContain("Next open task: Book the demo");
    expect(d1).not.toContain("<span>Next step: ");
    // The Next step block shows the open task itself, with Done and Plan another.
    expect(d1).toContain('<span class="ns-next-subject">Book the demo</span>');
    const d2 = draw("d2");
    expect(d2).toContain("<span>Next step: Send the order form");
    expect(d2).not.toContain("Next open task");
  });

  it("puts Open the deal page in the side panel", () => {
    const html = draw(undefined, { deal: "d1" });
    expect(html).toContain("Open the deal page");
  });

  it("has a way to the files on the deal page", () => {
    expect(draw("d1")).toContain("Skip to the files");
  });
});

describe("maria-ae: a click opens the panel, Enter or a double click the deal page", () => {
  it("opens the page on Enter and on a double click, the panel on Shift+Enter", async () => {
    const opened: [string, boolean][] = [];
    const el = await mount(
      <AppProviders>
        <Board
          stages={[{ id: "s1", label: "Qualified", probability: 20 }]}
          cards={[{ id: "d1", stage: "s1", title: "Acme PoC", daysInStage: 1 }]}
          currency="EUR"
          today="2026-12-03"
          onMove={() => undefined}
          onWon={() => undefined}
          onLost={() => undefined}
          onOpen={(id, { full }) => opened.push([id, full])}
        />
      </AppProviders>,
    );
    const card = el.querySelector<HTMLElement>('[data-drag-id="d1"]')!;
    act(() => {
      card.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    });
    act(() => {
      card.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", shiftKey: true, bubbles: true }));
    });
    act(() => {
      card.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    });
    expect(opened).toEqual([
      ["d1", true],
      ["d1", false],
      ["d1", true],
    ]);
  });
});

const VIEW = (over: Partial<ArticleView>): ArticleView => ({
  id: "a1",
  title: "Как переехал кластер",
  stage: "ready",
  langs: [],
  hash: {},
  publications: [],
  for: [],
  open_comments: 0,
  images: {},
  comments: [],
  texts: {},
  tasks: [],
  ...over,
});

function editor(view: ArticleView, lang: string, calls: string[] = []) {
  serve({ "/api/content/articles/a1": view, "/api/content/tasks": [] }, calls);
  return mount(withSales(<Editor id="a1" />, salesState({ can_write: true }), { view: "content", content: "editor", id: "a1", query: { lang } }));
}

describe("lena-marketing: asking Claude for posts and publishing are told apart", () => {
  it("labels the free request and the publishing panel, and says the request publishes nothing", async () => {
    const el = await editor(VIEW({ langs: ["ru"], hash: { ru: "h" }, texts: { ru: { text: "# Как переехал кластер\n\nТекст.", hash: "h", findings: [] } } }), "ru");
    expect(buttonNamed(el, "Announce")).toBeUndefined();
    const publish = buttonNamed(el, "Publish…");
    expect(publish).toBeDefined();
    expect(publish!.className).toContain("ui-btn-primary");
    click(buttonNamed(el, "Ask Claude for posts")!);
    expect(el.textContent).toContain("Nothing is published. To choose the networks and see each post in its own format, use Publish…");
    expect(el.querySelector('label[for="ce-ann"]')?.textContent).toBe("What the posts should say");
  });
});

describe("lena-marketing: a text kept only in the project folder", () => {
  it("says where the text is and offers the sync and a paste, not an empty draft", async () => {
    const calls: string[] = [];
    const el = await editor(VIEW({ local: { ru: "/projects/blog/article.ru.md", en: "/projects/blog/article.md" } }), "ru", calls);
    expect(el.textContent).not.toContain("There is no draft yet");
    expect(el.textContent).toContain("/projects/blog/article.ru.md");
    expect(el.textContent).toContain("/projects/blog/article.md");
    expect(el.querySelector("#ce-paste")).not.toBeNull();
    const sync = buttonNamed(el, "Sync from the folder");
    expect(sync).toBeDefined();
    click(sync!);
    await settle();
    expect(calls).toContain("POST /api/content/articles/a1/tasks");
  });
});

describe("lena-marketing: the English tab shows the English title", () => {
  it("reads the title from the version's own first line, or shows a placeholder", async () => {
    expect(versionTitle("# How the cluster moved\n\nText.")).toBe("How the cluster moved");
    const ru = { text: "# Как переехал кластер\n\nТекст.", hash: "h", findings: [] };
    const both = await editor(VIEW({ langs: ["ru", "en"], hash: { ru: "h", en: "e" }, texts: { ru, en: { text: "# How the cluster moved\n\nText.", hash: "e", findings: [] } } }), "en");
    const title = both.querySelector<HTMLInputElement>('input[aria-label="Title of the English version"]');
    expect(title?.value).toBe("How the cluster moved");
    document.body.innerHTML = "";
    const only = await editor(VIEW({ langs: ["ru"], hash: { ru: "h" }, texts: { ru } }), "en");
    const empty = only.querySelector<HTMLInputElement>('input[aria-label="Title of the English version"]');
    expect(empty?.value).toBe("");
    expect(empty?.placeholder).toBe("No English version yet");
  });
});

describe("lena-marketing: the article list starts with fewer columns", () => {
  it("shows five columns by default and keeps the rest in the column picker", () => {
    const shown = shippedArticleViews()[0].columns.map((c) => c.key);
    expect(shown).toEqual(["title", "stage", "langs", "project", "updated"]);
    const all = articleColumns([]).map((c) => c.key);
    for (const k of ["publications", "for_people", "for_companies", "with"]) {
      expect(all).toContain(k);
      expect(shown).not.toContain(k);
    }
  });
});

describe("ravi-se: the palette puts the deal first and names each kind", () => {
  it("ranks a deal above same-named companies and shows the kind", () => {
    const cmds: Command[] = [
      { id: "company:c1", kind: "company", label: "Equinix", found: true },
      { id: "company:c2", kind: "company", label: "Equinix", found: true },
      { id: "deal:d1", kind: "deal", label: "Equinix — GPU cloud", found: true },
    ];
    const first = flatten(rank(cmds, "equinix", []))[0];
    expect(first.id).toBe("deal:d1");
    expect(KIND_WORD.deal).toBe("Deal");
    expect(KIND_WORD.company).toBe("Company");
  });
});

describe("every run: record actions from the palette", () => {
  it("lists Log call, Add note, Attach file, New task and Move stage on a found deal", () => {
    const go: string[] = [];
    const hit = hitCommand({ kind: "deal", id: "d1", label: "Equinix — GPU cloud" }, (h) => go.push(h));
    const labels = (hit.actions?.() ?? []).map((a) => a.label);
    expect(labels.slice(0, 5)).toEqual(["Log call", "Add note", "Attach file", "New task", "Move stage"]);
    const file = recordActions("company", "c1", (h) => go.push(h)).find((a) => a.label === "Attach file")!;
    file.run?.({ alt: false });
    expect(go).toEqual(["/crm/accounts/c1?do=file"]);
  });

  it("reads Log call on the Equinix deal as an action on the deal found", () => {
    const q = actionQuery("Log call on the Equinix deal");
    expect(q).toEqual({ action: "call", rest: "Equinix", kind: "deal" });
    expect(actionQuery("Equinix")).toBeNull();
    const go: string[] = [];
    const cmds = actionHits(q!, [
      { kind: "company", id: "c1", label: "Equinix" },
      { kind: "deal", id: "d1", label: "Equinix — GPU cloud" },
    ], (h) => go.push(h));
    expect(cmds[0].label).toBe("Log call on Equinix — GPU cloud");
    cmds[0].run?.({ alt: false });
    expect(go).toEqual(["/crm/deals/d1?do=call"]);
  });

  it("finds screens and reports by name", () => {
    const cmds = screenCommands(() => undefined, true, true);
    const top = (q: string) => flatten(rank(cmds, q, []))[0]?.label;
    expect(top("forecast")).toBe("Dashboards › Pipeline");
    expect(top("dashboards")).toMatch(/^Dashboards › /);
    expect(top("import")).toMatch(/^Import /);
    expect(top("trash")).toBe("CRM settings › Trash");
    expect(top("settings fields")).toBe("CRM settings › Fields");
    expect(screenCommands(() => undefined, true, false).some((c) => c.label.startsWith("CRM settings"))).toBe(false);
    // a person whose title merely contains the word does not push the report down
    const person: Command = { id: "person:p1", kind: "person", label: "Manuel Viceiro", keywords: ["Team Leader at the Weather Forecasts Centre"] };
    expect(flatten(rank([person, ...cmds], "forecast", []))[0].label).toBe("Dashboards › Pipeline");
    expect(flatten(rank([person, ...cmds], "manuel", []))[0].label).toBe("Manuel Viceiro");
  });
});

describe("every run: the hover sidebar does not take a click meant for the content", () => {
  it("slides out only after the pointer rests, never right after a click, and closes when it leaves", async () => {
    vi.useFakeTimers();
    window.localStorage.removeItem("aemarket.sidebar.pinned");
    const el = await mount(
      <AppProviders>
        <AppShell brand="aemarket" sections={[{ id: "crm", label: "CRM", icon: "deal", href: "/crm", tabs: [] }]} activeSection="crm" activeTab={null} navigate={() => undefined}>
          <p>content</p>
        </AppShell>
      </AppProviders>,
    );
    const nav = el.querySelector<HTMLElement>("nav.ui-sidebar")!;
    const fire = (type: string) =>
      act(() => {
        nav.dispatchEvent(new MouseEvent(type, { bubbles: true }));
      });
    fire("pointerover");
    fire("pointermove");
    act(() => {
      vi.advanceTimersByTime(PEEK_REST_MS - 50);
    });
    expect(nav.className).not.toContain("ui-sidebar-open");
    act(() => {
      vi.advanceTimersByTime(100);
    });
    expect(nav.className).toContain("ui-sidebar-open");
    fire("pointerout");
    expect(nav.className).not.toContain("ui-sidebar-open");
    fire("pointerover");
    fire("pointerdown");
    fire("pointermove");
    act(() => {
      vi.advanceTimersByTime(PEEK_REST_MS * 3);
    });
    expect(nav.className).not.toContain("ui-sidebar-open");
  });
});

describe("every run: owner filters list every user with a seat", () => {
  it("lists editors with no rows today and puts one's own rows under Mine", () => {
    const state = { ...salesState(), users: ["tym83", "olya"] };
    const html = renderToStaticMarkup(withSales(<ActionsScreen />, state, { view: "actions", query: {} }));
    const owner = html.slice(html.indexOf('aria-label="Owner"'), html.indexOf("</select>", html.indexOf('aria-label="Owner"')));
    expect(owner).toContain('<option value="tym83">Mine</option>');
    expect(owner).toContain('<option value="olya">olya</option>');
    const prep = html.slice(html.indexOf('aria-label="Prepare for"'));
    expect(prep).toContain("Ready for olya");
  });
});
