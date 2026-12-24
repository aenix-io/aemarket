// The world of a scenario run: the program built from this tree, a bare git
// repository as its store, HTTPS in front of it, a sign-in provider and a
// site of another origin that embeds its forms. One world serves one
// Playwright worker and is thrown away with it.
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { request as httpRequest } from "node:http";
import { createServer, type Server } from "node:https";
import { createServer as createTcp, type AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { stringify } from "yaml";

import { startProvider, type Provider } from "./oidc.ts";
import { PEOPLE } from "./people.ts";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const BINARY = process.env.AEMARKET_BINARY ?? join(ROOT, "aemarket");

const git = (cwd: string, ...args: string[]) =>
  execFileSync("git", ["-c", "user.name=Seed", "-c", "user.email=seed@northwind.test", ...args], { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });

async function freePort(): Promise<number> {
  const s = createTcp();
  await new Promise<void>((ok) => s.listen(0, "127.0.0.1", ok));
  const { port } = s.address() as AddressInfo;
  await new Promise((ok) => s.close(ok));
  return port;
}

const listen = (s: Server) => new Promise<number>((ok) => s.listen(0, "127.0.0.1", () => ok((s.address() as AddressInfo).port)));

/** SitePage is a page of the site that embeds a form. */
export interface SitePage {
  html: string;
  /** csp: the page's Content-Security-Policy. */
  csp: string;
}

export class World {
  readonly dir = mkdtempSync(join(tmpdir(), "aemarket-e2e-"));
  /** store: the bare repository the server pushes to. */
  readonly store = join(this.dir, "store.git");
  crm = "";
  site = "";
  readonly pages = new Map<string, SitePage>();
  private readonly keys = { session: randomBytes(32).toString("hex"), secret: randomBytes(32).toString("hex") };
  private log = "";
  private app?: ChildProcess;
  private appPort = 0;
  private servers: Server[] = [];
  private provider?: Provider;

  static async start(): Promise<World> {
    const w = new World();
    w.seed();
    const tls = w.certificate();
    w.provider = await startProvider(Object.values(PEOPLE));
    w.appPort = await freePort();

    // TLS in front of the program, as the ingress of an installation.
    const front = createServer(tls, (req, res) => {
      const headers = { ...req.headers, "x-forwarded-proto": "https", "x-forwarded-for": req.socket.remoteAddress ?? "" };
      const up = httpRequest({ host: "127.0.0.1", port: w.appPort, method: req.method, path: req.url, headers }, (r) => {
        res.writeHead(r.statusCode ?? 502, r.headers);
        r.pipe(res);
      });
      up.on("error", () => {
        res.writeHead(502).end();
      });
      req.pipe(up);
    });
    const site = createServer(tls, (req, res) => {
      const page = w.pages.get(new URL(req.url ?? "/", "https://site").pathname);
      if (!page) {
        res.writeHead(404, { "content-type": "text/plain" }).end("no such page");
        return;
      }
      res.writeHead(200, { "content-type": "text/html; charset=utf-8", "content-security-policy": page.csp }).end(page.html);
    });
    w.servers = [front, site];
    w.crm = `https://crm.northwind.test:${await listen(front)}`;
    w.site = `https://www.contoso.test:${await listen(site)}`;
    await w.boot();
    return w;
  }

  private seed() {
    const work = join(this.dir, "seed");
    mkdirSync(join(work, "access"), { recursive: true });
    const users = Object.fromEntries(Object.values(PEOPLE).filter((p) => p.role !== "none").map((p) => [p.id, { name: p.name, emails: [p.email] }]));
    const bound = (role: string) => ({ role, users: Object.values(PEOPLE).filter((p) => p.role === role).map((p) => p.id) });
    writeFileSync(join(work, "access/policy.yaml"), stringify({ users, admins: [PEOPLE.olga.id], bindings: [bound("editor"), bound("viewer"), bound("reviewer")], roles: {} }));
    git(this.dir, "init", "-q", "--bare", "-b", "main", this.store);
    git(work, "init", "-q", "-b", "main");
    git(work, "add", ".");
    git(work, "commit", "-q", "-m", "seed the access policy");
    git(work, "push", "-q", this.store, "main");
  }

  private certificate() {
    const key = join(this.dir, "key.pem");
    const cert = join(this.dir, "cert.pem");
    execFileSync("openssl", ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "2", "-subj", "/CN=scenarios",
      "-addext", "subjectAltName=DNS:*.northwind.test,DNS:*.contoso.test", "-keyout", key, "-out", cert], { stdio: "ignore" });
    return { key: readFileSync(key), cert: readFileSync(cert) };
  }

  private async boot() {
    const env = {
      PATH: process.env.PATH ?? "",
      HOME: this.dir,
      AEMARKET_PUBLIC_URL: this.crm,
      AEMARKET_SESSION_KEY: this.keys.session,
      AEMARKET_SECRET_KEY: this.keys.secret,
      AEMARKET_OIDC_ISSUER: this.provider?.issuer ?? "",
      AEMARKET_OIDC_CLIENT_ID: "scenarios",
      AEMARKET_OIDC_CLIENT_SECRET: "not-a-secret",
      AEMARKET_OIDC_NAME: "Northwind",
      AEMARKET_TRUSTED_PROXIES: "127.0.0.1/32",
      AEMARKET_TZ: "UTC",
      TZ: "UTC",
    };
    this.app = spawn(BINARY, ["serve", "--listen", `127.0.0.1:${this.appPort}`, "--data-repo", this.store, "--data", join(this.dir, "data"),
      "--sync-interval", "2s", "--dev-fake-connectors"], { env, cwd: this.dir, stdio: ["ignore", "pipe", "pipe"] });
    const keep = (d: Buffer) => (this.log = (this.log + d.toString()).slice(-200_000));
    this.app.stdout?.on("data", keep);
    this.app.stderr?.on("data", keep);
    const app = this.app;
    for (const until = Date.now() + 30_000; Date.now() < until; ) {
      if (app.exitCode !== null) {
        break;
      }
      const ok = await fetch(`http://127.0.0.1:${this.appPort}/readyz`).then((r) => r.ok, () => false);
      if (ok) {
        return;
      }
      await new Promise((r) => setTimeout(r, 100));
    }
    throw new Error(`aemarket did not start:\n${this.log}`);
  }

  private async halt() {
    const app = this.app;
    if (!app || app.exitCode !== null) {
      return;
    }
    const gone = new Promise((ok) => app.once("exit", ok));
    app.kill("SIGTERM");
    await gone;
  }

  /** restart stops the program as a deployment does and starts it again. With
   *  fresh, its working copy is thrown away first, so everything it knows
   *  comes from the store. */
  async restart(fresh = false) {
    await this.halt();
    if (fresh) {
      rmSync(join(this.dir, "data/sales"), { recursive: true, force: true });
    }
    await this.boot();
  }

  /** stored reads every file of the store under a directory. */
  stored(prefix: string): { path: string; text: string }[] {
    const names = git(this.store, "ls-tree", "-r", "--name-only", "main", "--", ...(prefix ? [prefix] : [])).split("\n").filter(Boolean);
    return names.map((path) => ({ path, text: git(this.store, "show", `main:${path}`) }));
  }

  /** checkStore runs git's own check of the store. */
  checkStore() {
    git(this.store, "fsck", "--full", "--strict");
  }

  running(): boolean {
    return this.app?.exitCode === null;
  }

  serverLog(): string {
    return this.log;
  }

  async stop() {
    await this.halt();
    this.servers.forEach((s) => {
      s.closeAllConnections();
      s.close();
    });
    this.provider?.close();
    rmSync(this.dir, { recursive: true, force: true });
  }
}
