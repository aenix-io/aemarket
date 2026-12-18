import { describe, expect, it } from "vitest";

import { KIND_ICON } from "./CommandPalette";
import { ICON_NAMES } from "./icons";
import { KIND_WORD, RECORD_KINDS } from "./palette";

describe("the palette's record kinds", () => {
  it("each has an icon that exists and a word", () => {
    for (const k of RECORD_KINDS) {
      expect(ICON_NAMES).toContain(KIND_ICON[k]);
      expect(KIND_WORD[k]).toBeTruthy();
    }
  });
});
