import { describe, expect, it } from "vitest";

import type { FieldDef } from "../ui";
import type { CampaignCheck, DnsCheck } from "./campaignsApi";
import type { Form, FormField } from "./formsApi";
import { blocked, blocksKey, checklist, claudePrompt, consentRequired, dnsRows, dnsSummary, emailDoc, filterBlockKinds, imagesOff, moveBlock, newBlock, listLines, pct, postalAddressHint, rampPlan, ratePct, rates, removable, suppressionRows, zoneFile } from "./campaignlogic";
import type { Suppression } from "./types";
import {
  answerText,
  aoeInput,
  customAccepts,
  duplicate,
  embedSnippet,
  emptyForm,
  filterPalette,
  formFieldKey,
  insertAt,
  isIdentityField,
  mapsToOptions,
  newField,
  nextUnscored,
  PALETTE,
  parseProblems,
  previewDoc,
  problemCount,
  reviewOrder,
  sameForm,
  slugOf,
  speakerLabels,
  titleOf,
} from "./formlogic";
import { addressOf, bodyDoc, hasQuote, hasRemoteImages, nameOf, openByDefault, replyRecipients, replySubject, splitAddresses, textToHTML, validAddress } from "./maillogic";

const defs: FieldDef[] = [
  { key: "budget", entity: "deal", label: "Budget", type: "money" },
  { key: "track", entity: "deal", label: "Track", type: "select" },
  { key: "topics", entity: "deal", label: "Topics", type: "multiselect" },
  { key: "bio", entity: "person", label: "Bio", type: "textarea" },
  { key: "old", entity: "company", label: "Old", type: "text", archived: true },
  { key: "gdpr", entity: "person", label: "GDPR", type: "checkbox" },
];

describe("form builder rules", () => {
  it("makes unique keys from labels", () => {
    expect(formFieldKey("Work email", [])).toBe("work_email");
    expect(formFieldKey("Work email", ["work_email", "work_email_2"])).toBe("work_email_3");
    expect(formFieldKey("Größe", [])).toBe("grosse");
    expect(formFieldKey("1st", [])).toBe("field_1st");
    expect(formFieldKey("Имя", [])).toBe("imya");
    expect(formFieldKey("", [])).toBe("field");
  });

  it("filters the palette by the slash query", () => {
    expect(filterPalette("/email")[0].id).toBe("email");
    expect(filterPalette("gdpr").map((p) => p.id)).toContain("consent");
    expect(filterPalette("")).toHaveLength(PALETTE.length);
    expect(filterPalette("zzz")).toHaveLength(0);
  });

  it("inserts a palette item with a fresh key and drops a taken mapping", () => {
    const email = PALETTE.find((p) => p.id === "email")!;
    const fields: FormField[] = [{ key: "email", label: "Email", type: "email", maps_to: "person.email" }];
    const f = newField(email, fields);
    expect(f.key).toBe("email_2");
    expect(f.maps_to).toBeUndefined();
    const placed = insertAt(fields, f, 0);
    expect(placed.map((x) => x.key)).toEqual(["email", "email_2"]);
    expect(insertAt(fields, f, -1).map((x) => x.key)).toEqual(["email", "email_2"]);
    const dup = duplicate(placed, 0);
    expect(dup.map((x) => x.key)).toEqual(["email", "email_3", "email_2"]);
    expect(dup[1].maps_to).toBeUndefined();
  });

  it("lists the CRM fields a question may fill", () => {
    const sel = mapsToOptions("select", defs, "deal").map((o) => o.value);
    expect(sel).toContain("deal.track");
    expect(sel).toContain("deal.topics");
    expect(sel).toContain("company.country");
    expect(sel).not.toContain("person.email");
    expect(mapsToOptions("email", defs, "deal").map((o) => o.value)).toContain("person.email");
    expect(mapsToOptions("number", defs, "deal").map((o) => o.value)).toContain("deal.budget");
    expect(mapsToOptions("text", defs, "none").map((o) => o.value)).not.toContain("deal.title");
    expect(mapsToOptions("text", defs, "lead").map((o) => o.value)).not.toContain("company.old");
    expect(mapsToOptions("consent", defs, "deal").map((o) => o.value)).toEqual(["person.gdpr"]);
    expect(mapsToOptions("consent", defs, "deal", "deal.gone").map((o) => o.value)).toContain("deal.gone");
    const coc = { key: "coc", entity: "deal", label: "CoC", type: "select", options: [{ value: "Yes", label: "Yes" }] } as (typeof defs)[number];
    expect(mapsToOptions("consent", [...defs, coc], "deal").map((o) => o.value)).toEqual(["person.gdpr", "deal.coc"]);
    expect(mapsToOptions("speakers", defs, "deal")).toEqual([]);
    expect(customAccepts("textarea", "text")).toBe(true);
    expect(customAccepts("person", "hidden")).toBe(false);
  });

  it("does not count the server's counts and records as changes", () => {
    const f = emptyForm("CFP");
    const view = { ...f, id: "x", path: "/f/cfp", submissions: 3, new: 1, spam: 0, held: 0, warnings: [], closed: false, review_closed_at: "2026-12-17T10:00:00Z", review_closed_by: "tim" };
    expect(sameForm(f, view)).toBe(true);
  });

  it("writes co-speakers and deadlines", () => {
    expect(answerText([{ name: "Lin Wu", email: "lin@example.org" }, { name: "Max" }])).toBe("Lin Wu (lin@example.org), Max");
    expect(aoeInput("2027-03-01T23:59:00-12:00")).toBe("2027-03-01T23:59");
    expect(aoeInput("2027-03-02T11:59:00Z")).toBe("2027-03-01T23:59");
    expect(aoeInput("")).toBe("");
    expect(isIdentityField({ key: "co", label: "Co", type: "speakers" })).toBe(true);
  });

  it("places the server's problems on their fields", () => {
    const p = parseProblems("field 2 (email): the label is empty\nfield 3 (): the key must start with a letter\ntarget: a deal needs a pipeline\nslug \"A\": use lower-case letters");
    expect(p.fields.email).toEqual(["The label is empty."]);
    expect(p.fields["#3"]).toHaveLength(1);
    expect(p.target).toEqual(["A deal needs a pipeline."]);
    expect(p.general).toHaveLength(1);
    expect(problemCount(p)).toBe(4);
  });

  it("writes the embed snippet and the preview document", () => {
    expect(embedSnippet("https://aemarket.aenix.io/", "demo")).toBe('<div data-aemarket-form="demo"></div>\n<script src="https://aemarket.aenix.io/f/demo.js" async></script>');
    expect(previewDoc("<html><head></head><body></body></html>", true)).toContain("--aemarket-form-bg:#1c2029");
    expect(previewDoc("<html><head></head></html>", false)).toContain('<base target="_blank">');
  });

  it("knows unpublished changes", () => {
    const a = emptyForm("Book a call");
    expect(a.slug).toBe("book-a-call");
    expect(slugOf("Ärger & Co!")).toBe("arger-co");
    const b: Form = { ...a, fields: [...a.fields], notify: [], description: "" };
    expect(sameForm(a, b)).toBe(true);
    expect(sameForm(a, { ...a, title: "x" })).toBe(false);
    expect(sameForm(a, { ...a, id: "1", submissions: 3 } as Form)).toBe(true);
  });
});

describe("CFP review rules", () => {
  it("orders per reviewer, stably", () => {
    const ids = ["a", "b", "c", "d", "e", "f"];
    const tim = reviewOrder(ids, "tim");
    expect([...tim].sort()).toEqual(ids);
    expect(reviewOrder(ids, "tim")).toEqual(tim);
    expect(reviewOrder(ids, "kvaps")).not.toEqual(tim);
  });

  it("finds the next unscored one, wrapping", () => {
    const order = ["a", "b", "c", "d"];
    expect(nextUnscored(order, new Set(["b"]), "a")).toBe("c");
    expect(nextUnscored(order, new Set(["c", "d"]), "b")).toBe("a");
    expect(nextUnscored(order, new Set(order), "a")).toBeNull();
    expect(nextUnscored(order, new Set(), null)).toBe("a");
  });

  it("hides who the speaker is", () => {
    expect(isIdentityField({ key: "first_name", label: "First", type: "text", maps_to: "person.first_name" })).toBe(true);
    expect(isIdentityField({ key: "bio", label: "Speaker bio", type: "textarea", maps_to: "deal.speaker_bio" })).toBe(true);
    expect(isIdentityField({ key: "abstract", label: "Abstract", type: "textarea", maps_to: "deal.talk_abstract" })).toBe(false);
    const labels = speakerLabels([{ id: "x", at: "2026-12-02" }, { id: "y", at: "2026-12-01" }]);
    expect(labels.get("y")).toBe("Speaker 1");
    expect(labels.get("x")).toBe("Speaker 2");
  });

  it("titles a submission by its talk", () => {
    const f: Form = { slug: "cfp", title: "CFP", fields: [{ key: "talk_title", label: "Talk", type: "text", maps_to: "deal.title" }], target: { kind: "deal" }, active: true };
    expect(titleOf(f, { answers: { talk_title: "Postgres at scale" } })).toBe("Postgres at scale");
    expect(titleOf(f, { answers: {} })).toBe("CFP");
  });
});

describe("campaign rules", () => {
  it("edits blocks", () => {
    const bs = [newBlock("heading"), newBlock("text"), newBlock("button")];
    expect(moveBlock(bs, 0, 2).map((b) => b.type)).toEqual(["text", "button", "heading"]);
    expect(moveBlock(bs, 2, 0).map((b) => b.type)).toEqual(["button", "heading", "text"]);
    expect(newBlock("columns").columns).toHaveLength(2);
    expect(filterBlockKinds("/cta").map((k) => k.type)).toEqual(["button"]);
    expect(blocksKey(bs, "a")).not.toBe(blocksKey(bs, "b"));
  });

  it("writes the prompt for Claude with the MCP tools", () => {
    const p = claudePrompt({ id: "c1", name: "December", subject: "" }, "Release 1.9", "Plain", "Short");
    expect(p).toContain("crm_campaign_draft with campaign_id c1");
    expect(p).toContain("crm_campaign_set_blocks");
    expect(p).toContain("Release 1.9");
    const one = claudePrompt({ id: "c1", name: "December", subject: "" }, "", "Plain", "Short", { index: 2, block: { type: "text", text: "x" }, action: "shorten it" });
    expect(one).toContain("Change only block 3 (Text): shorten it");
  });

  it("previews without images and in dark mode", () => {
    expect(imagesOff('<p><img src="https://x/y.png" alt="Logo" width="120"></p>')).toContain(">Logo</span>");
    expect(imagesOff('<img src="a.png">')).toContain("image without alt text");
    const html = "<html><head><style>@media (prefers-color-scheme: dark){body{background:#000}}</style></head><body></body></html>";
    expect(emailDoc(html, { dark: true, images: true })).toContain("@media all{");
    expect(emailDoc(html, { dark: false, images: true })).toContain("@media not all{");
  });

  it("builds the checklist with passed lines and blocking errors", () => {
    const check: CampaignCheck = {
      blocking: true,
      issues: [
        { code: "subject_long", severity: "warning", message: "The subject has 64 characters." },
        { code: "url_shortener", severity: "error", message: "A link goes to bit.ly." },
        { code: "brand_new", severity: "info", message: "Something new." },
      ],
    };
    const lines = checklist(check, { recipients: 900, allowanceLeft: 50, tested: false });
    const by = Object.fromEntries(lines.map((l) => [l.id, l]));
    expect(by.subject.state).toBe("warn");
    expect(by.links.state).toBe("fail");
    expect(by.dns.state).toBe("pass");
    expect(by.other.messages).toEqual(["Something new."]);
    expect(by.volume.state).toBe("warn");
    expect(by.test.state).toBe("warn");
    expect(blocked(lines)).toBe(true);
    const ok = checklist({ blocking: false, issues: [] }, { recipients: 10, allowanceLeft: 50, tested: true });
    expect(blocked(ok)).toBe(false);
    expect(ok.find((l) => l.id === "volume")?.label).toBe("10 recipients fit today's allowance of 50 emails");
  });

  it("plans the ramp and computes rates", () => {
    expect(rampPlan(50, { start: 50, growth: 1.5, max_bounce_rate: 0.02, max_complaint_rate: 0.001 }, 4)).toEqual([50, 75, 113, 169]);
    expect(rampPlan(100, { start: 50, growth: 2, max_bounce_rate: 0.02, max_complaint_rate: 0.001, max: 300 }, 4)).toEqual([100, 200, 300, 300]);
    expect(rates([{ day: "d", sent: 200, bounced: 2, complained: 1 }])).toEqual({ bounce: 0.01, complaint: 0.005 });
    expect(rates([])).toEqual({ bounce: 0, complaint: 0 });
    expect(pct(1, 3)).toBe("33%");
    expect(pct(1, 200)).toBe("0.5%");
    expect(pct(1, 0)).toBe("–");
  });

  it("lists every DNS record with its state and writes a zone file", () => {
    const checks: DnsCheck[] = [
      { id: "main_domain", title: "Main", status: "ok", explanation: "" },
      { id: "spf_all", title: "SPF all", status: "ok", explanation: "", found: { type: "TXT", name: "news.aenix.io", value: "v=spf1 ~all" } },
      { id: "spf_relay", title: "SPF relay", status: "fail", explanation: "", found: { type: "TXT", name: "news.aenix.io", value: "v=spf1 ~all" }, record: { type: "TXT", name: "news.aenix.io", value: "v=spf1 include:amazonses.com ~all" } },
      { id: "dmarc", title: "DMARC", status: "fail", explanation: "", record: { type: "TXT", name: "_dmarc.news.aenix.io", value: "v=DMARC1; p=quarantine" } },
      { id: "mx_sending", title: "MX", status: "ok", explanation: "", found: { type: "MX", name: "news.aenix.io", value: "10 a.example.com, 20 b.example.com" } },
      { id: "dkim:s1", title: "DKIM", status: "fail", explanation: "", record: { type: "TXT (or the CNAME the relay gives)", name: "s1._domainkey.news.aenix.io", value: "the value the relay shows for selector s1" } },
    ];
    const rows = dnsRows(checks);
    expect(rows.map((r) => [r.name, r.state])).toEqual([
      ["news.aenix.io", "ok"],
      ["news.aenix.io", "wrong"],
      ["_dmarc.news.aenix.io", "pending"],
      ["news.aenix.io", "ok"],
      ["s1._domainkey.news.aenix.io", "pending"],
    ]);
    expect(rows[1].found).toBe("v=spf1 ~all");
    const z = zoneFile(rows.filter((r) => r.state !== "ok" || r.type === "MX").map((r) => ({ type: r.type, name: r.name, value: r.value })), "news.aenix.io");
    expect(z).toContain('news.aenix.io.\t3600\tIN\tTXT\t"v=spf1 include:amazonses.com ~all"');
    expect(z).toContain("news.aenix.io.\t3600\tIN\tMX\t20 b.example.com.");
    expect(z).toContain("; s1._domainkey.news.aenix.io. TXT (or the CNAME the relay gives): the value the relay shows");
  });
});

describe("mail rules", () => {
  it("renders a body for the sandboxed frame", () => {
    const doc = bodyDoc({ body_html: '<p>Hi</p><div class="gmail_quote">old</div><img src="https://t.example/p.gif">' }, { showImages: false, showQuote: false });
    expect(doc).toContain("img-src 'self' data:;");
    expect(doc).toContain(".gmail_quote");
    expect(doc).toContain('<img data-blocked-src="https://t.example/p.gif">');
    expect(bodyDoc({ body_html: '<img alt="x" src="https://t.example/p.gif">' }, { showImages: true, showQuote: false })).toContain(' src="https://t.example/p.gif"');
    expect(bodyDoc({ body_text: "Hi" }, { showImages: true, showQuote: true })).toContain("img-src 'self' https: data:");
    expect(hasQuote('<div class="gmail_quote">x</div>')).toBe(true);
    expect(hasQuote("<p>x</p>")).toBe(false);
    expect(hasRemoteImages('<img src="https://x/y.png">')).toBe(true);
    expect(hasRemoteImages('<img src="/api/files/1">')).toBe(false);
  });

  it("turns plain text into HTML with quotes and links", () => {
    const h = textToHTML("Hi <Anna>\nsee https://aenix.io\n> old line\n> older");
    expect(h).toContain("Hi &lt;Anna&gt;");
    expect(h).toContain('<a href="https://aenix.io">https://aenix.io</a>');
    expect(h).toContain('<blockquote type="cite">old line<br>older</blockquote>');
  });

  it("reads addresses and picks reply recipients", () => {
    expect(addressOf("Anna Schmidt <Anna@Acme.com>")).toBe("anna@acme.com");
    expect(nameOf('"Anna Schmidt" <anna@acme.com>')).toBe("Anna Schmidt");
    expect(nameOf("anna@acme.com")).toBe("anna@acme.com");
    const t = { messages: [{ from: "Anna <anna@acme.com>", to: ["tim@aenix.io", "max@acme.com"], cc: ["eva@acme.com"], at: "x" }] };
    expect(replyRecipients(t, ["tim@aenix.io"], false)).toEqual({ to: ["anna@acme.com"], cc: [] });
    expect(replyRecipients(t, ["tim@aenix.io"], true)).toEqual({ to: ["anna@acme.com"], cc: ["max@acme.com", "eva@acme.com"] });
    const ours = { messages: [{ from: "tim@aenix.io", to: ["anna@acme.com"], at: "x", sent: true }] };
    expect(replyRecipients(ours, ["tim@aenix.io"], false).to).toEqual(["anna@acme.com"]);
    expect(replySubject("Re: PoC")).toBe("Re: PoC");
    expect(replySubject("PoC")).toBe("Re: PoC");
    expect(splitAddresses("a@x.io, b@y.io;c@z.io")).toEqual(["a@x.io", "b@y.io", "c@z.io"]);
    expect(validAddress("a@x.io")).toBe(true);
    expect(validAddress("a@x")).toBe(false);
    expect([...openByDefault(5)].sort()).toEqual([3, 4]);
    expect([...openByDefault(1)]).toEqual([0]);
  });
});

describe("deliverability fixes", () => {
  it("counts every check in the DNS step, DKIM without a selector included", () => {
    const checks: DnsCheck[] = [
      { id: "spf_relay", title: "SPF", status: "ok", explanation: "", found: { type: "TXT", name: "news.aenix.io", value: "v=spf1 include:amazonses.com ~all" } },
      { id: "dmarc", title: "DMARC", status: "ok", explanation: "", found: { type: "TXT", name: "_dmarc.news.aenix.io", value: "v=DMARC1; p=quarantine" } },
      { id: "mx_sending", title: "MX", status: "ok", explanation: "", found: { type: "MX", name: "news.aenix.io", value: "10 a.example.com" } },
      { id: "dkim", title: "DKIM", status: "fail", explanation: "No DKIM selector is configured." },
      { id: "dkim:s1", title: "DKIM s1", status: "warn", explanation: "1024 bits", found: { type: "TXT", name: "s1._domainkey.news.aenix.io", value: "p=x" } },
    ];
    // The old count saw three records with values and called them all verified.
    expect(dnsRows(checks).filter((r) => r.state === "ok").length).toBe(3);
    expect(dnsSummary(checks)).toEqual({ passing: 4, total: 5, failing: 1 });
    expect(dnsSummary(checks, 2)).toEqual({ passing: 3, total: 5, failing: 2 });
    expect(dnsSummary([])).toEqual({ passing: 0, total: 0, failing: 0 });
  });

  it("checks the consent box unless the audience turns consent off", () => {
    expect(consentRequired({})).toBe(true);
    expect(consentRequired({ require_consent: true })).toBe(true);
    expect(consentRequired({ require_consent: false })).toBe(false);
  });

  it("splits the suppression list into active entries and history", () => {
    const list: Suppression[] = [
      { email: "a@x.org", reason: "unsubscribed", at: "2026-12-01T00:00:00Z", source: "c1" },
      { email: "b@x.org", reason: "manual", at: "2026-12-03T00:00:00Z", removed: { by: "tim", at: "2026-12-05T00:00:00Z", reason: "typo" } },
      { email: "", hash: "ab12", reason: "erased", at: "2026-12-04T00:00:00Z" },
      { email: "c@x.org", reason: "reply_opt_out", at: "2026-12-02T00:00:00Z", note: "please stop" },
    ];
    expect(suppressionRows(list, "active").map((s) => s.reason)).toEqual(["erased", "reply_opt_out", "unsubscribed"]);
    expect(suppressionRows(list, "history").map((s) => s.email)).toEqual(["b@x.org"]);
    expect(suppressionRows(list, "active", "stop").map((s) => s.email)).toEqual(["c@x.org"]);
    expect(list.map(removable)).toEqual([true, false, false, true]);
    expect(ratePct(0.0015)).toBe("0.15%");
    expect(ratePct(undefined)).toBe("0%");
  });
});

describe("sending settings", () => {
  it("asks for a full postal address and reads lists", () => {
    expect(postalAddressHint("")).toMatch(/needs/);
    expect(postalAddressHint("x")).toMatch(/street/);
    expect(postalAddressHint("Example street 1\n10115 Berlin\nGermany")).toBe("");
    expect(listLines("a@x.org, b@y.org\n\n c@z.org ")).toEqual(["a@x.org", "b@y.org", "c@z.org"]);
  });
});

describe("server-only checks (R9-9)", () => {
  it("offer no Fix and show the setting only to administrators", () => {
    const check = { blocking: true, issues: [{ code: "no_relay", severity: "error" as const, message: "Campaign mail cannot be sent yet: the server has no outgoing mail server.", hint: "AEMARKET_SMTP_HOST" }] };
    const people = checklist(check, { recipients: 1, allowanceLeft: 10, tested: true });
    const relay = people.find((l) => l.id === "relay")!;
    expect(relay.fix).toBeUndefined();
    expect(relay.messages.join(" ")).not.toContain("AEMARKET_");
    const admin = checklist(check, { recipients: 1, allowanceLeft: 10, tested: true, admin: true });
    expect(admin.find((l) => l.id === "relay")!.messages[0]).toContain("AEMARKET_SMTP_HOST");
  });
});
