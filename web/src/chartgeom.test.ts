import { describe, expect, it } from "vitest";

import { bandLayout, columnPath, hbarPath, labelEvery, linePath, shortLabel, sparkPoints, ticks } from "./chartgeom";

// The chart marks: bars grow from one baseline, square there and rounded
// (4px) at the data end; a bar never exceeds 24px across, the rest of the band
// is air; touching bars in a group are 2px apart.
describe("columnPath", () => {
  it("rounds the top corners and keeps the baseline square", () => {
    expect(columnPath(10, 20, 16, 80)).toBe("M10,100V24Q10,20 14,20H22Q26,20 26,24V100Z");
  });

  it("shrinks the rounding for a bar shorter than the radius", () => {
    expect(columnPath(0, 98, 10, 2)).toBe("M0,100V100Q0,98 2,98H8Q10,98 10,100V100Z");
  });

  it("draws nothing for a zero value", () => {
    expect(columnPath(0, 100, 10, 0)).toBe("");
  });
});

describe("hbarPath", () => {
  it("rounds the right end and keeps the left (baseline) end square", () => {
    expect(hbarPath(100, 10, 50, 16)).toBe("M100,10H146Q150,10 150,14V22Q150,26 146,26H100Z");
  });

  it("draws nothing for a zero value", () => {
    expect(hbarPath(100, 10, 0, 16)).toBe("");
  });
});

describe("bandLayout", () => {
  it("caps each bar at 24px and centres the group in its band", () => {
    const l = bandLayout(600, 6, 1);
    expect(l.band).toBe(100);
    expect(l.bar).toBe(24);
    expect(l.offset(0, 0)).toBe(38);
  });

  it("puts a 2px gap between the bars of one group", () => {
    const l = bandLayout(600, 6, 2);
    expect(l.offset(0, 1) - l.offset(0, 0)).toBe(l.bar + 2);
  });

  it("narrows the bars to fit a crowded band, leaving air", () => {
    const l = bandLayout(120, 12, 2);
    expect(l.band).toBe(10);
    expect(l.bar * 2 + 2).toBeLessThan(l.band);
    expect(l.bar).toBeGreaterThan(0);
  });
});

describe("ticks", () => {
  it("splits a nice axis top into even steps from zero", () => {
    expect(ticks(240_000, 4)).toEqual([0, 62_500, 125_000, 187_500, 250_000]);
    expect(ticks(7, 2)).toEqual([0, 5, 10]);
  });

  it("gives a flat axis a top of one rather than a zero-height chart", () => {
    expect(ticks(0, 2)).toEqual([0, 0.5, 1]);
  });
});

describe("labelEvery", () => {
  it("labels every category when the band is wide enough, else every second or third", () => {
    expect(labelEvery(60, 44)).toBe(1);
    expect(labelEvery(30, 44)).toBe(2);
    expect(labelEvery(15, 44)).toBe(3);
  });
});

// A line breaks where a month has no value, rather than drawing through it.
describe("linePath", () => {
  it("moves the pen after a gap", () => {
    expect(linePath([{ x: 0, y: 10 }, { x: 5, y: 4 }, null, { x: 15, y: 2.5 }, { x: 20, y: 1 }])).toBe("M0,10L5,4M15,2.5L20,1");
  });

  it("draws nothing for no points", () => {
    expect(linePath([null, null])).toBe("");
  });
});

describe("sparkPoints", () => {
  it("puts the lowest value at the bottom and the highest at the top, inside the padding", () => {
    expect(sparkPoints([0, 5, 10], 104, 24)).toEqual([
      { x: 2, y: 22 },
      { x: 52, y: 12 },
      { x: 102, y: 2 },
    ]);
  });

  it("lays a flat series in the middle", () => {
    expect(sparkPoints([3, 3], 40, 20).map((p) => p.y)).toEqual([10, 10]);
  });
});

describe("shortLabel (R9-21)", () => {
  it("keeps two long names that start alike apart", () => {
    const a = shortLabel("Договор направлен клиенту", 14);
    const b = shortLabel("Договор подписан клиентом", 14);
    expect(a).not.toBe(b);
    expect(a.length).toBeLessThanOrEqual(14);
    expect(shortLabel("Short", 14)).toBe("Short");
  });
});
