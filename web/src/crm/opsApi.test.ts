import { describe, expect, it } from "vitest";

import { bannerText, daysLeft, revertText } from "./opsApi";

describe("ops", () => {
  it("names the red items in the banner", () => {
    expect(bannerText({ red: false, items: [] })).toBe("");
    expect(
      bannerText({
        red: true,
        items: [
          { key: "push", title: "Data pushed", state: "ok", detail: "" },
          { key: "backup", title: "Backup failed", state: "red", detail: "" },
          { key: "sending", title: "Campaign sending paused", state: "red", detail: "" },
        ],
      }),
    ).toBe("Needs attention: Backup failed; Campaign sending paused.");
  });

  it("says what a restore did", () => {
    expect(revertText({ restored: 1, skipped: [] }, "Restored")).toBe("Restored 1 record.");
    expect(revertText({ restored: 2, skipped: ["activity Mail was edited since"] }, "Undone")).toBe(
      "Undid the change on 2 records. Left as they are, because they changed since: activity Mail was edited since.",
    );
  });

  it("counts the days left", () => {
    expect(daysLeft("2026-12-31T10:00:00Z", new Date("2026-12-01T10:00:00Z"))).toBe(30);
    expect(daysLeft("2026-11-30T10:00:00Z", new Date("2026-12-01T10:00:00Z"))).toBe(0);
  });
});
