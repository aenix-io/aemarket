// A sign-in provider for the scenarios: a real OpenID Connect provider as
// far as the server can tell (discovery, PKCE, a signed ID token), whose
// sign-in page is a list of fictional people.
import { createHash, createSign, generateKeyPairSync, randomUUID } from "node:crypto";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

import type { Person } from "./people.ts";

const b64 = (v: Buffer | string) => Buffer.from(v).toString("base64url");

interface Login {
  email: string;
  nonce: string;
  challenge: string;
  client: string;
}

export interface Provider {
  issuer: string;
  close: () => void;
}

export async function startProvider(people: readonly Person[]): Promise<Provider> {
  const { publicKey, privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
  const jwk = { ...publicKey.export({ format: "jwk" }), kid: "scenario", alg: "RS256", use: "sig" };
  const codes = new Map<string, Login>();
  let issuer = "";

  const server: Server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", issuer);
    const json = (status: number, body: unknown) => {
      res.writeHead(status, { "content-type": "application/json" });
      res.end(JSON.stringify(body));
    };
    if (url.pathname === "/.well-known/openid-configuration") {
      return json(200, {
        issuer,
        authorization_endpoint: `${issuer}/authorize`,
        token_endpoint: `${issuer}/token`,
        jwks_uri: `${issuer}/jwks`,
        response_types_supported: ["code"],
        subject_types_supported: ["public"],
        id_token_signing_alg_values_supported: ["RS256"],
      });
    }
    if (url.pathname === "/jwks") {
      return json(200, { keys: [jwk] });
    }
    if (url.pathname === "/authorize") {
      const links = people.map((p) => {
        const to = new URL(url);
        to.pathname = "/choose";
        to.searchParams.set("email", p.email);
        return `<li><a href="${to.pathname}${to.search.replaceAll("&", "&amp;")}">${p.name}</a></li>`;
      });
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      return res.end(`<!doctype html><html lang="en"><title>Who are you?</title><h1>Who are you?</h1><ul>${links.join("")}</ul></html>`);
    }
    if (url.pathname === "/choose") {
      const q = url.searchParams;
      const code = randomUUID();
      codes.set(code, { email: q.get("email") ?? "", nonce: q.get("nonce") ?? "", challenge: q.get("code_challenge") ?? "", client: q.get("client_id") ?? "" });
      const back = new URL(q.get("redirect_uri") ?? issuer);
      back.searchParams.set("code", code);
      back.searchParams.set("state", q.get("state") ?? "");
      res.writeHead(302, { location: back.href });
      return res.end();
    }
    if (url.pathname === "/token" && req.method === "POST") {
      let raw = "";
      req.on("data", (d: Buffer) => (raw += d.toString()));
      req.on("end", () => {
        const form = new URLSearchParams(raw);
        const login = codes.get(form.get("code") ?? "");
        codes.delete(form.get("code") ?? "");
        const proof = b64(createHash("sha256").update(form.get("code_verifier") ?? "").digest());
        if (!login || proof !== login.challenge) {
          return json(400, { error: "invalid_grant" });
        }
        const now = Math.floor(Date.now() / 1000);
        const claims = { iss: issuer, sub: login.email, aud: login.client, exp: now + 3600, iat: now, nonce: login.nonce, email: login.email, email_verified: true };
        const head = `${b64(JSON.stringify({ alg: "RS256", kid: "scenario", typ: "JWT" }))}.${b64(JSON.stringify(claims))}`;
        const sig = createSign("RSA-SHA256").update(head).sign(privateKey);
        return json(200, { access_token: randomUUID(), token_type: "Bearer", expires_in: 3600, id_token: `${head}.${b64(sig)}` });
      });
      return undefined;
    }
    return json(404, { error: "not found" });
  });
  await new Promise<void>((ok) => server.listen(0, "127.0.0.1", ok));
  issuer = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return { issuer, close: () => server.close() };
}
