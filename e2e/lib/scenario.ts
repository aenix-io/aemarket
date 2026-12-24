// scenario() plays one file of spec/scenarios: a world per worker, a browser
// per person, and a step for every line of the text.
import { createHash, randomBytes } from "node:crypto";

import { test as base, expect, type Browser, type Page } from "@playwright/test";

import { json, send, type Reply } from "./http.ts";
import { PEOPLE, type Person } from "./people.ts";
import { PARTS, readSpec, type Part } from "./spec.ts";
import { World } from "./world.ts";

export { expect, PEOPLE };

export type Json = Record<string, unknown>;

type Send = (method: string, path: string, body?: unknown) => Promise<Reply>;

const requester = (world: World, headers: () => Promise<Record<string, string>>): Send => async (method, path, body) =>
  send(world.crm + path, {
    method,
    headers: { origin: world.crm, "content-type": "application/json", ...(await headers()) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });

/** Seat is a person at a browser. */
export class Seat {
  readonly page: Page;
  /** send is a request of the person's own browser. */
  readonly send: Send;
  private readonly world: World;

  constructor(world: World, page: Page) {
    this.world = world;
    this.page = page;
    this.send = requester(world, async () => {
      const cookies = await page.context().cookies(world.crm);
      return { cookie: cookies.map((c) => `${c.name}=${c.value}`).join("; ") };
    });
  }

  async open(path: string) {
    await this.page.goto(this.world.crm + path);
  }

  /** ask is send for what must succeed. */
  async ask<T = Json>(method: string, path: string, body?: unknown): Promise<T> {
    return json(`${method} ${path}`, await this.send(method, path, body)) as T;
  }

  /** assistant connects the person's assistant over OAuth, as an MCP client
   *  on their computer does, and returns what it can send. */
  async assistant(): Promise<Assistant> {
    const redirect = "http://127.0.0.1:1/callback";
    const client = await this.ask<{ client_id: string }>("POST", "/oauth/register", { redirect_uris: [redirect] });
    const verifier = randomBytes(32).toString("base64url");
    const q = new URLSearchParams({
      response_type: "code", client_id: client.client_id, redirect_uri: redirect, state: "s",
      code_challenge: createHash("sha256").update(verifier).digest("base64url"), code_challenge_method: "S256",
    });
    const sent = await this.send("GET", `/oauth/authorize?${q}`);
    const code = new URL(sent.headers.location ?? "").searchParams.get("code") ?? "";
    const form = new URLSearchParams({ grant_type: "authorization_code", client_id: client.client_id, redirect_uri: redirect, code, code_verifier: verifier });
    const token = json("POST /oauth/token", await send(`${this.world.crm}/oauth/token`, {
      method: "POST", headers: { "content-type": "application/x-www-form-urlencoded" }, body: form.toString(),
    })) as { access_token: string };
    return new Assistant(this.world, token.access_token);
  }
}

export class Assistant {
  /** send is a plain request with the assistant's token; it carries the
   *  page's origin too, because an assistant can forge it. */
  readonly send: Send;
  private readonly rpc: Send;
  private seq = 0;

  constructor(world: World, token: string) {
    this.send = requester(world, async () => ({ authorization: `Bearer ${token}` }));
    this.rpc = requester(world, async () => ({ authorization: `Bearer ${token}`, accept: "application/json, text/event-stream" }));
  }

  /** call uses a tool of the program over MCP. */
  async call(tool: string, args: Json): Promise<Json> {
    const r = await this.rpc("POST", "/mcp", { jsonrpc: "2.0", id: ++this.seq, method: "tools/call", params: { name: tool, arguments: args } });
    const line = r.body.split("\n").find((l) => l.startsWith("data:"))?.slice("data:".length) ?? r.body;
    const out = json(`mcp ${tool}`, { ...r, body: line }) as { result?: Json & { isError?: boolean } };
    if (!out.result || out.result.isError) {
      throw new Error(`mcp ${tool}: ${line}`);
    }
    return out.result;
  }
}

export interface Play {
  world: World;
  /** as signs a person in through the provider and gives them a browser. */
  as: (p: Person) => Promise<Seat>;
  /** visitor is a browser of somebody without an account. */
  visitor: () => Promise<Page>;
  given: (line: number, body: () => Promise<void>) => Promise<void>;
  when: (line: number, body: () => Promise<void>) => Promise<void>;
  then: (line: number, body: () => Promise<void>) => Promise<void>;
  /** tag makes a name unique among the scenarios that share the world. */
  tag: string;
}

export const test = base.extend<object, { world: World }>({
  world: [
    async ({}, use) => {
      const w = await World.start();
      await use(w);
      await w.stop();
    },
    { scope: "worker", timeout: 60_000 },
  ],
});

export async function signIn(world: World, browser: Browser, options: object, p: Person): Promise<Seat> {
  const context = await browser.newContext(options);
  const page = await context.newPage();
  await page.goto(world.crm);
  await page.getByRole("link", { name: p.name }).click();
  await page.waitForURL((u) => u.origin === world.crm);
  // The start page loads the rest of itself after it opens. A scenario that
  // restarts the program must not take that away from it.
  await page.getByRole("button", { name: "Account and settings" }).waitFor();
  await page.waitForLoadState("networkidle");
  return new Seat(world, page);
}

export function scenario(id: string, play: (p: Play) => Promise<void>) {
  const spec = readSpec(id);
  test(`${id}: ${spec.title.en}`, async ({ world, browser, contextOptions, viewport, isMobile }, info) => {
    const options = { ...contextOptions, viewport, isMobile, hasTouch: isMobile };
    const played = new Set<string>();
    const step = (part: Part) => async (line: number, body: () => Promise<void>) => {
      const t = spec[part][line - 1];
      if (!t) {
        throw new Error(`spec/scenarios/${id}.yaml has no line ${line} in ${part}`);
      }
      played.add(`${part} ${line}`);
      await test.step(`${part}: ${t.en}`, body);
    };
    // A script the page's own policy stops, or one that throws, is a defect
    // even when the person can go on.
    const broken: string[] = [];
    const watch = (page: Page) => page.on("pageerror", (e) => broken.push(String(e)));
    try {
      await play({
        world,
        as: async (p) => {
          const seat = await signIn(world, browser, options, p);
          watch(seat.page);
          return seat;
        },
        visitor: async () => {
          const page = await (await browser.newContext(options)).newPage();
          watch(page);
          return page;
        },
        given: step("given"),
        when: step("when"),
        then: step("then"),
        tag: `${info.project.name}-${randomBytes(2).toString("hex")}`,
      });
      const lines = PARTS.flatMap((part) => spec[part].map((_, i) => `${part} ${i + 1}`));
      expect(lines.filter((l) => !played.has(l)), "lines of the text no step plays").toEqual([]);
      expect(broken, "errors thrown by the pages").toEqual([]);
      expect(world.running(), "the program is still running").toBe(true);
    } finally {
      if (info.errors.length > 0 || !world.running()) {
        await info.attach("server.log", { body: world.serverLog(), contentType: "text/plain" });
      }
      await Promise.all(browser.contexts().map((c) => c.close()));
    }
  });
}
