import { expect, PEOPLE, scenario } from "../lib/scenario.ts";
import { makeCompany, makeDeal, makePipeline } from "../lib/steps.ts";

/** Texts people paste: each of them once came back from a YAML file changed
 *  or not at all. */
const HARD_TEXTS = [
  "   > You wrote on Monday:\n   > the offer is too high\n\nLet us talk.",
  "\n\n  Two empty lines and an indent first.",
  "\tcol\tcol\n\t1\t2\n\nA table with tabs.",
  "Signed,\n-- \nAnna: Berg # head of purchasing\n",
  "- one\n  - two\n    code: |\n      deeper\n...\n---\nend",
];

scenario("mail-thread", async ({ world, as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const { page } = erik;
  const client = `paula-${tag}@parcels.test`;
  const subject = `Your parcels ${tag}`;
  const first = "    > We need it by Friday.\n    > Paula\n\nFriday works.";
  const second = "One more thing: the invoice goes to Oslo.";
  await given(1, async () => {
    const company = await makeCompany(erik, `Parcels ${tag}`);
    await erik.ask("POST", "/api/people", { name: `Paula Parcel ${tag}`, company_id: company.id, email: client });
    await erik.open("/crm/mail");
    const boxes = await erik.ask<{ mailboxes?: { email: string }[] }>("GET", "/api/crm/mail/mailboxes");
    if (!JSON.stringify(boxes).includes(PEOPLE.erik.email)) {
      await page.getByRole("button", { name: "Connect a mailbox" }).click();
      await page.getByRole("dialog").getByLabel("Address").fill(PEOPLE.erik.email);
      await page.getByRole("button", { name: "Continue to Google" }).click();
      await expect(page.getByText(PEOPLE.erik.email).first()).toBeVisible();
    }
  });
  const threads = page.getByRole("region", { name: "Threads" });
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await when(1, async () => {
    await erik.open("/crm/mail");
    await page.getByRole("button", { name: "Write", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox", { name: /^To/ }).fill(client);
    await dialog.getByLabel("Subject").fill(subject);
    await dialog.getByRole("textbox", { name: "Message" }).fill(first);
    await dialog.getByRole("button", { name: /^Send/ }).click();
    await expect(dialog).toHaveCount(0);
    // The program holds a mail for a few seconds, so that it can be taken back.
    await expect.poll(async () => (await erik.send("GET", "/api/crm/mail/threads")).body, { timeout: 20_000 }).toContain(subject);
  });
  await when(2, async () => {
    await erik.open("/crm/mail");
    await threads.getByText(subject).first().click();
    await thread.getByRole("button", { name: /^Reply/ }).first().click();
    await thread.getByRole("textbox", { name: "Message" }).fill(second);
    await thread.getByRole("button", { name: /^Send/ }).click();
    await expect.poll(() => world.stored("mail").some((f) => f.text.includes("the invoice goes to Oslo")), { timeout: 25_000 }).toBe(true);
  });
  await when(3, () => world.restart(true));
  await then(1, async () => {
    await erik.open("/crm/mail");
    await expect(threads.getByText(subject)).toHaveCount(1);
  });
  await then(2, async () => {
    await threads.getByText(subject).first().click();
    // The program shows a mail in a frame of its own.
    await expect(thread.locator("iframe").last().contentFrame().getByText(second)).toBeVisible();
    await expect(thread.locator("iframe").first().contentFrame().getByText("Friday works.")).toBeVisible();
    const list = (await erik.send("GET", "/api/crm/mail/threads")).body;
    const id = new RegExp(`"id":"([^"]+)","subject":"${subject}"`).exec(list)?.[1];
    const detail = (await erik.send("GET", `/api/crm/mail/threads/${id}`)).body;
    const texts = (JSON.parse(detail) as { messages: { body_text: string }[] }).messages.map((m) => m.body_text);
    // The program takes the spaces around a mail away before it is sent.
    expect(texts).toEqual([first.trim(), second]);
  });
});

scenario("assistant-proposal", async ({ as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const { page } = erik;
  const subject = `Call the harbour master ${tag}`;
  const tasks = async () => (await erik.send("GET", "/api/crm")).body;
  let assistant = await erik.assistant();
  let proposal = "";
  await given(1, async () => {
    assistant = await erik.assistant();
  });
  await when(1, async () => {
    await assistant.call("assistant_propose_create_task", { input: { subject }, reason: "Nobody has called for a month." });
    const { proposals } = await erik.ask<{ proposals: { id: string; summary: string }[] }>("GET", "/api/assistant/proposals");
    proposal = proposals.find((p) => p.summary.includes(subject))?.id ?? "";
  });
  const card = page.getByRole("article", { name: subject });
  await then(1, async () => {
    await page.reload();
    await page.getByRole("button", { name: /^Assistant/ }).click();
    await expect(card).toContainText("Nobody has called for a month.");
    expect(await tasks()).not.toContain(subject);
  });
  await when(2, async () => {
    expect((await assistant.send("POST", `/api/assistant/proposals/${proposal}/apply`, {})).status).toBe(403);
  });
  await then(2, async () => {
    expect(await tasks()).not.toContain(subject);
  });
  await when(3, async () => {
    await card.getByRole("button", { name: "Apply" }).click();
    await expect(card.getByText("Applied")).toBeVisible();
  });
  await then(3, async () => {
    await erik.open("/crm/tasks");
    await expect(page.getByText(subject).first()).toBeVisible();
  });
});

scenario("import-and-undo", async ({ as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const { page } = erik;
  const old = `Old Mill ${tag}`;
  const fresh = `New Mill ${tag}`;
  const names = async () => (await erik.send("GET", "/api/state")).body;
  await given(1, async () => {
    await makeCompany(erik, old);
  });
  await when(1, async () => {
    await erik.open("/import");
    await page.getByLabel("Legal basis to mail them").selectOption({ label: "None: keep them on record, never mail them" });
    await page.getByLabel(/CSV file/).setInputFiles({
      name: "booth.csv", mimeType: "text/csv",
      buffer: Buffer.from(`Name,Company,Email,Title\nIda Stone ${tag},${old},ida-${tag}@oldmill.test,Miller\nJon Wheel ${tag},${fresh},jon-${tag}@newmill.test,Buyer\n`),
    });
    await page.getByRole("button", { name: "Preview" }).click();
  });
  await then(1, async () => {
    const preview = page.getByRole("region", { name: "Preview" });
    await expect(preview).toContainText("New: 1 companies, 2 people");
    expect(await names()).not.toContain(fresh);
  });
  await when(2, () => page.getByRole("button", { name: "Import", exact: true }).click());
  await then(2, async () => {
    await expect(page.getByRole("region", { name: "Imported" })).toContainText("New: 1 companies, 2 people");
    const all = await names();
    expect(all).toContain(`Ida Stone ${tag}`);
    expect(all).toContain(`Jon Wheel ${tag}`);
  });
  await when(3, async () => {
    await page.getByRole("button", { name: "Undo this import" }).click();
    await expect(page.getByText(/^Undid the change on 3 records/)).toBeVisible();
  });
  await then(3, async () => {
    const all = await names();
    expect(all).not.toContain(fresh);
    expect(all).not.toContain(`Ida Stone ${tag}`);
    expect(all).toContain(old);
  });
});

scenario("store-survives", async ({ world, as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const olga = await as(PEOPLE.olga);
  let deal = { id: "" };
  let article = { id: "" };
  await given(1, async () => {
    const company = await makeCompany(erik, `Notebook Co ${tag}`);
    deal = await makeDeal(erik, `Notebooks ${tag}`, company.id, await makePipeline(olga, `Sales ${tag}`));
    for (const body of HARD_TEXTS) {
      await erik.ask("POST", "/api/crm/notes", { body, deal_id: deal.id });
    }
    article = await erik.ask("POST", "/api/content/articles", { title: `Notebooks ${tag}`, lang: "en", text: HARD_TEXTS.join("\n\n") });
    for (const before of HARD_TEXTS) {
      await erik.ask("POST", `/api/content/articles/${article.id}/comments`, { lang: "en", quote: "shorter", before, text: "Say it shorter." });
    }
  });
  const notes = async () =>
    (await erik.ask<{ note?: { body: string } }[]>("GET", `/api/crm/timeline?deal_id=${deal.id}`)).flatMap((i) => (i.note ? [i.note.body] : [])).sort();
  const before = await notes();
  await when(1, () => world.restart(true));
  await then(1, async () => {
    world.checkStore();
  });
  await then(2, async () => {
    expect((await olga.send("GET", "/api/status")).body).not.toMatch(/do(es)? not read|damaged|broken/i);
    await olga.open("/");
    await expect(olga.page.getByText(/files? (do|does) not read/i)).toHaveCount(0);
  });
  await then(3, async () => {
    expect(before.length).toBe(HARD_TEXTS.length);
    expect(await notes()).toEqual(before);
    const { comments } = await erik.ask<{ comments: { before: string }[] }>("GET", `/api/content/articles/${article.id}`);
    expect(comments.map((c) => c.before)).toEqual(HARD_TEXTS);
    await erik.open(`/crm/deals/${deal.id}`);
    await expect(erik.page.getByText("Let us talk.").first()).toBeVisible();
  });
});
