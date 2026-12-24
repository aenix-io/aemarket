// Requests outside a page. The hosts of the scenarios end in .test and exist
// only for the browser, so a request goes to this machine by address and
// names the host in its header.
import type { IncomingHttpHeaders } from "node:http";
import { request } from "node:https";

export interface Reply {
  status: number;
  headers: IncomingHttpHeaders;
  body: string;
}

export function send(url: string, o: { method?: string; headers?: Record<string, string>; body?: string } = {}): Promise<Reply> {
  const u = new URL(url);
  return new Promise((ok, fail) => {
    const req = request(
      { host: "127.0.0.1", port: u.port, path: u.pathname + u.search, method: o.method ?? "GET", headers: { host: u.host, ...o.headers }, rejectUnauthorized: false },
      (res) => {
        let body = "";
        res.setEncoding("utf8");
        res.on("data", (d: string) => (body += d));
        res.on("end", () => ok({ status: res.statusCode ?? 0, headers: res.headers, body }));
        res.on("error", fail);
      },
    );
    req.on("error", fail);
    req.end(o.body);
  });
}

/** json is the answer of a request that must succeed. */
export function json(what: string, r: Reply): unknown {
  if (r.status < 200 || r.status > 299) {
    throw new Error(`${what}: ${r.status} ${r.body}`);
  }
  return r.body ? JSON.parse(r.body) : undefined;
}
