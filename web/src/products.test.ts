import { describe, expect, it } from "vitest";
import { hasRole, isOtherOrigin, productIcon, visibleProducts, type Fetcher } from "./products";
import type { Product } from "./types";

const product = (id: string, access = `https://${id}.test/api/access`): Product => ({ id, label: id, icon: "finance", url: `https://${id}.test`, access });

/** answers is a fetcher over a table of access URLs; it records the calls. */
function answers(table: Record<string, { status: number; body?: unknown } | Error>) {
  const calls: { url: string; init: RequestInit }[] = [];
  const fetcher: Fetcher = async (url, init) => {
    calls.push({ url, init });
    const a = table[url];
    if (!a || a instanceof Error) {
      throw a ?? new Error("network");
    }
    return { ok: a.status >= 200 && a.status < 300, status: a.status, json: async () => a.body };
  };
  return { fetcher, calls };
}

describe("sibling products", () => {
  it("shows only the products whose access answers 200 with a role, in order", async () => {
    const list = [product("fin"), product("hr"), product("ops"), product("down"), product("empty"), product("odd")];
    const { fetcher, calls } = answers({
      "https://fin.test/api/access": { status: 200, body: { login: "tim", role: "viewer" } },
      "https://hr.test/api/access": { status: 401, body: { code: "notAuthenticated" } },
      "https://ops.test/api/access": { status: 200, body: { login: "tim", role: "admin" } },
      "https://down.test/api/access": new Error("offline"),
      "https://empty.test/api/access": { status: 200, body: { login: "tim", role: "" } },
      "https://odd.test/api/access": { status: 204, body: null },
    });
    const shown = await visibleProducts(list, fetcher);
    expect(shown.map((p) => p.id)).toEqual(["fin", "ops"]);
    expect(calls).toHaveLength(6);
    expect(calls.every((c) => c.init.credentials === "include")).toBe(true);
  });

  it("hides a product whose answer is not JSON", async () => {
    const fetcher: Fetcher = async () => ({ ok: true, status: 200, json: async () => Promise.reject(new SyntaxError("not JSON")) });
    expect(await hasRole(product("fin"), fetcher)).toBe(false);
  });

  it("falls back to a known icon and tells another origin", () => {
    expect(productIcon(product("fin"))).toBe("finance");
    expect(productIcon({ ...product("fin"), icon: "no-such-icon" })).toBe("external");
    expect(isOtherOrigin("https://aefin.workshop.aenix.io", "https://aemarket.test")).toBe(true);
    expect(isOtherOrigin("/crm/deals", "https://aemarket.test")).toBe(false);
    expect(isOtherOrigin("https://aemarket.test/crm", "https://aemarket.test")).toBe(false);
  });
});
