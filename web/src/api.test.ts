import { describe, expect, it, vi } from "vitest";

import { REFOCUS_MIN_MS, SalesError, isNoAccess, isPipedriveOff, normalizeProgress, normalizeState, problemOf, refetchOnFocus, request } from "./api";
import { salesState } from "./fixture";
import type { Progress, SalesState } from "./types";

function respond(status: number, body: string, statusText = ""): typeof fetch {
  return vi.fn(async () => new Response(body, { status, statusText })) as unknown as typeof fetch;
}

// Errors are problem+json ({title, detail, code}); the toast shows `detail`,
// and two codes change what a screen draws instead of a toast.
describe("problemOf", () => {
  it("reads title, detail and code from a problem body", () => {
    const e = problemOf(422, "Unprocessable", JSON.stringify({ title: "Invalid", detail: "name is required", code: "invalid" }));
    expect(e).toMatchObject({ status: 422, title: "Invalid", detail: "Name is required.", code: "invalid", raw: "name is required" });
    expect(e.message).toBe("Name is required.");
  });

  it("says what happened in words when the problem has no detail", () => {
    expect(problemOf(409, "Conflict", JSON.stringify({ title: "Already pushed" })).detail).toBe("Someone changed this at the same time. Reload the page and try again.");
  });

  it("keeps a non-JSON body for the technical details and says it in words", () => {
    const e = problemOf(502, "Bad Gateway", "upstream down");
    expect(e.detail).toBe("Something went wrong on the server. Try again; if it keeps happening, tell an administrator.");
    expect(e.debug).toBe("upstream down");
    expect(problemOf(500, "Internal Server Error", "").detail).toBe("Something went wrong on the server. Try again; if it keeps happening, tell an administrator.");
  });

  it("never shows Go errors or environment variables (R9-9)", () => {
    const bad = problemOf(400, "Bad Request", JSON.stringify({ code: "badJSON", detail: "the body is not the JSON this route takes: json: cannot unmarshal string into Go struct field DealInput.amount of type float64" }));
    expect(bad.detail).toBe("Some of the values are not in the form this screen expects. Reload the page and try again.");
    const env = problemOf(412, "Precondition Failed", JSON.stringify({ code: "invalid", detail: "set AEMARKET_PUBLIC_URL on the server", debug: "AEMARKET_PUBLIC_URL" }));
    expect(env.detail).not.toContain("AEMARKET_");
    expect(env.debug).toBe("AEMARKET_PUBLIC_URL");
    expect(problemOf(412, "x", JSON.stringify({ code: "smtpNotConfigured", detail: "No SMTP relay: set AEMARKET_SMTP_HOST" })).detail).toMatch(/^Campaign mail cannot be sent yet/);
  });
});

describe("request", () => {
  it("sends JSON and returns the parsed answer", async () => {
    const f = vi.fn(async () => new Response(JSON.stringify({ id: "t1" }), { status: 201 }));
    const out = await request<{ id: string }>("POST", "/api/touches", { kind: "like" }, f as unknown as typeof fetch);
    expect(out).toEqual({ id: "t1" });
    const [path, init] = f.mock.calls[0] as unknown as [string, RequestInit];
    expect(path).toBe("/api/touches");
    expect(init.method).toBe("POST");
    expect(init.body).toBe('{"kind":"like"}');
    expect((init.headers as Record<string, string>)["Content-Type"]).toBe("application/json");
  });

  it("accepts an empty success body (a delete)", async () => {
    await expect(request("DELETE", "/x", undefined, respond(200, ""))).resolves.toBeUndefined();
  });

  it("throws a SalesError for a failed answer", async () => {
    await expect(request("GET", "/x", undefined, respond(403, '{"title":"Forbidden","detail":"no seat"}'))).rejects.toMatchObject({
      status: 403,
      detail: "No seat.",
    });
  });

  it("gives up after its timeout with a timeout SalesError", async () => {
    vi.useFakeTimers();
    try {
      const f = vi.fn(
        (_path: string, init: RequestInit) =>
          new Promise<Response>((_resolve, reject) => {
            init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
          }),
      ) as unknown as typeof fetch;
      const out = request("GET", "/api/state", undefined, f, 30_000);
      const seen = expect(out).rejects.toMatchObject({ status: 0, code: "timeout", detail: "The server did not answer within 30 seconds." });
      await vi.advanceTimersByTimeAsync(30_000);
      await seen;
    } finally {
      vi.useRealTimers();
    }
  });

  it("lets a slow body finish once the answer has started", async () => {
    vi.useFakeTimers();
    try {
      const f = vi.fn(async (_path: string, init: RequestInit) => {
        const body = new ReadableStream<Uint8Array>({
          start(c) {
            init.signal?.addEventListener("abort", () => c.error(new DOMException("aborted", "AbortError")));
            setTimeout(() => {
              c.enqueue(new TextEncoder().encode('{"a":1}'));
              c.close();
            }, 45_000);
          },
        });
        return new Response(body, { status: 200 });
      }) as unknown as typeof fetch;
      const out = request("GET", "/api/state", undefined, f, 30_000);
      await vi.advanceTimersByTimeAsync(45_000);
      await expect(out).resolves.toEqual({ a: 1 });
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not time out an answer that came in time", async () => {
    await expect(request("GET", "/x", undefined, respond(200, '{"a":1}'), 30_000)).resolves.toEqual({ a: 1 });
  });

  it("turns a network failure into a SalesError too", async () => {
    const f = vi.fn(async () => {
      throw new TypeError("Failed to fetch");
    }) as unknown as typeof fetch;
    await expect(request("GET", "/x", undefined, f)).rejects.toMatchObject({ status: 0, code: "network" });
  });
});

describe("the answers that change a screen", () => {
  it("403 and 404 on the state mean no sales seat", () => {
    expect(isNoAccess(new SalesError(403, "", "", ""))).toBe(true);
    expect(isNoAccess(new SalesError(404, "", "", ""))).toBe(true);
    expect(isNoAccess(new SalesError(500, "", "", ""))).toBe(false);
  });

  it("409/412 with pipedriveNotConfigured mean Pipedrive is not connected; the code is required", () => {
    expect(isPipedriveOff(new SalesError(412, "", "", "pipedriveNotConfigured"))).toBe(true);
    expect(isPipedriveOff(new SalesError(409, "", "", "pipedriveNotConfigured"))).toBe(true);
    expect(isPipedriveOff(new SalesError(409, "", "", "conflict"))).toBe(false);
    expect(isPipedriveOff(new SalesError(500, "", "", "pipedriveNotConfigured"))).toBe(false);
  });
});

// A list the server leaves out or sends as null must not crash a screen.
describe("normalizeState", () => {
  it("turns missing and null lists into empty ones", () => {
    const base = salesState();
    const raw = {
      ...base,
      signals: null,
      events: undefined,
      companies: [{ ...base.companies[0], attention: null }],
      people: [{ ...base.people[0], attention: undefined, offer_reasons: null }],
      today: { ...base.today, quiet: null, offers: [{ person_id: "p3", reasons: null }] },
      settings: { ...base.settings, weekly_targets: undefined },
    } as unknown as SalesState;
    const s = normalizeState(raw);
    expect(s.signals).toEqual([]);
    expect(s.events).toEqual([]);
    expect(s.companies[0].attention).toEqual([]);
    expect(s.people[0].attention).toEqual([]);
    expect(s.people[0].offer_reasons).toEqual([]);
    expect(s.today.quiet).toEqual([]);
    expect(s.today.offers[0].reasons).toEqual([]);
    expect(s.settings.weekly_targets.touches).toBe(0);
  });

  it("reads an older server's state without excluded people, and fills an excluded person's lists", () => {
    const base = salesState();
    const { excluded_people: _, ...old } = base;
    expect(normalizeState(old as SalesState).excluded_people).toEqual([]);
    const s = normalizeState({ ...base, excluded_people: [{ ...base.excluded_people[0], attention: null }] } as unknown as SalesState);
    expect(s.excluded_people[0].attention).toEqual([]);
  });

  it("keeps what the server sent", () => {
    const s = normalizeState(salesState());
    expect(s.companies.map((c) => c.attention)).toEqual(salesState().companies.map((c) => c.attention));
  });
});

describe("normalizeProgress", () => {
  it("fills missing lists and a week's missing activity", () => {
    const p = normalizeProgress({ segment: "", weeks: [{ week_start: "2026-11-30", people: {}, companies: null, activity: { offers: 2 }, advanced: 1 }], now: { by_stage: null }, pace: null, movers: undefined } as unknown as Progress);
    expect(p.pace).toEqual([]);
    expect(p.movers).toEqual([]);
    expect(p.weeks[0].activity.offers).toBe(2);
    expect(p.weeks[0].activity.meetings).toBe(0);
    expect(p.weeks[0].companies).toEqual({});
  });
});

// Coming back to the window refetches only a state at least a minute old, and never twice at once.
describe("refetchOnFocus", () => {
  it("fetches when nothing was fetched yet", () => {
    expect(refetchOnFocus(null, false, 1_000)).toBe(true);
  });

  it("skips a state fetched less than a minute ago", () => {
    expect(refetchOnFocus(100_000, false, 100_000 + REFOCUS_MIN_MS - 1)).toBe(false);
    expect(refetchOnFocus(100_000, false, 100_000 + REFOCUS_MIN_MS)).toBe(true);
  });

  it("skips while a fetch is running", () => {
    expect(refetchOnFocus(null, true, 1_000)).toBe(false);
    expect(refetchOnFocus(0, true, 10 * REFOCUS_MIN_MS)).toBe(false);
  });
});
