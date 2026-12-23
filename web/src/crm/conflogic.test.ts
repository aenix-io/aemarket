import { describe, expect, it } from "vitest";

import type { Session, Speaker } from "./conferencesApi";
import { conferenceDays, decidable, endOf, freshId, nextStart, receiptable, receiptLine, speakerConfirmed, talkState, talkTable, trackColumns } from "./conflogic";
import { formBody, type FormView, type Submission } from "./formsApi";
import { notifyProblem, sameForm, talkFacet, talkMinutes } from "./formlogic";
import { listedDeals, livePipelines } from "./deals";

const form = {
  id: "f1",
  slug: "cfp",
  title: "CFP",
  active: true,
  review: true,
  target: { kind: "none" },
  fields: [
    { key: "name", label: "Name", type: "text", maps_to: "person.name" },
    { key: "talk", label: "Title", type: "text", maps_to: "deal.title" },
    { key: "lane", label: "Track", type: "select", maps_to: "deal.track" },
    { key: "format", label: "Format", type: "select", maps_to: "deal.session_format" },
  ],
} as unknown as FormView;

const talk = (id: string, x: Partial<Submission> = {}): Submission =>
  ({ id, form_id: "f1", at: `2026-11-0${id.slice(1)}T10:00:00Z`, status: "new", answers: { talk: `Talk ${id}`, lane: "Tech", format: "Lightning talk (~10 min)" }, my_review: null, reviewing: true,
    stats: { count: 2, average: 4, stdev: 0.5, median: 4, split: false, abstained: 0 }, blind: false, speakers_hidden: true, ...x }) as Submission;

describe("the talks of a conference", () => {
  it("names the state: held, in review, undecided, or the decision", () => {
    expect(talkState(talk("s1"))).toBe("review");
    expect(talkState(talk("s1", { review_closed: true }))).toBe("undecided");
    expect(talkState(talk("s1", { review_closed: true, decision: "accepted" }))).toBe("accepted");
    expect(talkState(talk("s1", { status: "held", decision: "accepted" }))).toBe("held");
  });

  it("makes a row a talk, blind: a numbered speaker and no average before one's own score", () => {
    const { rows, columns } = talkTable([talk("s1", { blind: true }), talk("s2", { speakers_hidden: false, answers: { talk: "B", name: "Ann" } })], [form], (_f, s) => String(s.answers.name));
    expect(rows[0].values).toMatchObject({ title: "Talk s1", speaker: "Speaker 1", track: "Tech", average: null, spread: null, scores: 2 });
    expect(rows[1].values).toMatchObject({ speaker: "Ann", average: 4 });
    expect(columns.map((c) => c.key)).not.toContain("receipt");
    expect(talkTable([talk("s1", { receipt: "sent" })], [form], () => "").columns.map((c) => c.key)).toContain("receipt");
  });

  it("decides only on talks whose review is closed, and sends a receipt only where none went", () => {
    const xs = [talk("s1"), talk("s2", { review_closed: true, receipt: "none" }), talk("s3", { review_closed: true, status: "held", receipt: "none" }), talk("s4", { review_closed: true, receipt: "sent" })];
    const { yes, no } = decidable(xs, ["s1", "s2", "s3"]);
    expect(yes.map((s) => s.id)).toEqual(["s2"]);
    expect(no.map((s) => s.id)).toEqual(["s1", "s3"]);
    expect(receiptable(xs).map((s) => s.id)).toEqual(["s2"]);
    expect(receiptable(xs, ["s4"])).toEqual([]);
  });

  it("says who recorded a receipt by hand, and keeps the error of one that failed", () => {
    const when = (at: string) => `on ${at}`;
    expect(receiptLine({ receipt: "sent", mailed_at: "2026-12-23" }, when)).toBe("Sent on 2026-12-23");
    expect(receiptLine({ receipt: "sent", mailed_at: "2026-12-23", mail_marked_by: "tim", mail_error: "no mailbox" }, when)).toBe("Sent on 2026-12-23, not by aemarket: recorded by hand by tim");
    expect(receiptLine({ receipt: "failed", mail_error: "no mailbox" }, when)).toBe("Failed: no mailbox");
  });

  it("reads the track by its CRM field and the length by the format", () => {
    expect(talkFacet(form, talk("s1"), "track")).toBe("Tech");
    expect(talkFacet(form, talk("s1"), "topics")).toBe("");
    expect(talkMinutes("Lightning talk (~10 min)")).toBe(10);
    expect(talkMinutes("Panel / fireside (30–40 min)")).toBe(40);
    expect(talkMinutes("Talk")).toBe(30);
  });

  it("says whether a speaker confirmed over their accepted talks", () => {
    const sp = (...talks: Partial<Speaker["talks"][number]>[]) => ({ name: "Ann", talks: talks.map((t) => ({ submission_id: "x", title: "T", ...t })) }) as Speaker;
    expect(speakerConfirmed(sp({ decision: "rejected" }))).toBe("");
    expect(speakerConfirmed(sp({ decision: "accepted" }))).toBe("waiting");
    expect(speakerConfirmed(sp({ decision: "accepted", confirmation: "confirmed" }, { decision: "waitlisted" }))).toBe("yes");
    expect(speakerConfirmed(sp({ decision: "accepted", confirmation: "confirmed" }, { decision: "accepted", confirmation: "declined" }))).toBe("no");
  });
});

describe("the schedule", () => {
  const s = (id: string, start: string, track_id?: string, day = "2027-05-20"): Session => ({ id, day, start, minutes: 30, track_id, end: "", starts_at: "", ends_at: "" });

  it("lists the conference's days, and those of slots without dates", () => {
    expect(conferenceDays({ starts: "2027-05-30", ends: "2027-06-01" }, [])).toEqual(["2027-05-30", "2027-05-31", "2027-06-01"]);
    expect(conferenceDays({ starts: "2027-05-30" }, [])).toEqual(["2027-05-30"]);
    expect(conferenceDays({}, [{ day: "2027-01-02" }])).toEqual(["2027-01-02"]);
  });

  it("proposes the end of the track's last slot", () => {
    expect(endOf("09:45", 30)).toBe("10:15");
    const xs = [s("1", "09:00", "a"), s("2", "11:00", "b"), s("3", "09:30")];
    expect(nextStart(xs, "2027-05-20", "a")).toBe("10:00");
    expect(nextStart(xs, "2027-05-21", "a")).toBe("09:00");
    expect(freshId([{ id: "s1" }, { id: "s3" }], "s")).toBe("s4");
  });

  it("puts what is for everybody into every track, in order", () => {
    const cols = trackColumns([s("2", "11:00", "a"), s("1", "09:00"), s("3", "10:00", "b")], [{ id: "a", name: "A" }, { id: "b", name: "B" }], "2027-05-20");
    expect(cols.map((c) => c.sessions.map((x) => x.id))).toEqual([["1", "2"], ["1", "3"]]);
  });
});

describe("the form's settings", () => {
  it("takes logins and addresses in the notify list", () => {
    for (const ok of ["tym83", "github:tim", "cfp@aenix.io", "oidc:tim@aenix.io"]) {
      expect(notifyProblem(ok)).toBe("");
    }
    for (const bad of ["cfp@", "a b", "a@b@c.io", "cfp@aenix", ""]) {
      expect(notifyProblem(bad)).not.toBe("");
    }
  });

  it("sends the definition without the count of proposals and compares without it", () => {
    expect(formBody({ ...form, proposals: 3 })).not.toHaveProperty("proposals");
    expect(sameForm(form, { ...form, proposals: 3 } as FormView)).toBe(true);
  });
});

describe("talk proposals and the sales board", () => {
  it("leaves them out unless their pipeline is named, and lists it last", () => {
    const deals = [{ id: "1", pipeline_id: "s" }, { id: "2", pipeline_id: "c", proposal: true }, { id: "3" }];
    expect(listedDeals(deals, undefined).map((d) => d.id)).toEqual(["1", "3"]);
    expect(listedDeals(deals, { id: "s" }).map((d) => d.id)).toEqual(["1", "3"]);
    expect(listedDeals(deals, { id: "c", kind: "cfp" }).map((d) => d.id)).toEqual(["2"]);
    expect(livePipelines([{ id: "c", name: "CFP", kind: "cfp", order: 0, stages: [] }, { id: "s", name: "Sales", order: 5, stages: [] }]).map((p) => p.id)).toEqual(["s", "c"]);
  });
});
