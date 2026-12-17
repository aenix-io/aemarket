import { describe, expect, it } from "vitest";

import { fold, foldIncludes } from "./fold";

describe("accent-insensitive search (R9-12)", () => {
  it("finds names whatever accents the query leaves out", () => {
    expect(foldIncludes("Forschungszentrum Jülich", "Julich")).toBe(true);
    expect(foldIncludes("TU München", "munchen")).toBe(true);
    expect(foldIncludes("Baden-Württemberg", "Wurttemberg")).toBe(true);
    expect(foldIncludes("Försäkringskassan", "Forsakringskassan")).toBe(true);
    expect(foldIncludes("İnan Yazılı", "yazili")).toBe(true);
    expect(foldIncludes("İnan Yazılı", "inan")).toBe(true);
    expect(foldIncludes("Dieter Kranzlmüller", "Kranzlmuller")).toBe(true);
    expect(foldIncludes("Straße", "strasse")).toBe(true);
    expect(foldIncludes("Łódź", "lodz")).toBe(true);
    expect(foldIncludes("Søren", "soren")).toBe(true);
  });

  it("keeps Cyrillic letters and only folds their case", () => {
    expect(foldIncludes("АльфаБанк", "альфа")).toBe(true);
    expect(fold("Йошкар-Ола")).toBe("йошкар-ола");
    expect(foldIncludes("Йошкар", "иошкар")).toBe(false);
  });

  it("finds an accented query in an accented text", () => {
    expect(foldIncludes("Jülich", "Jülich")).toBe(true);
    expect(fold("")).toBe("");
  });
});
