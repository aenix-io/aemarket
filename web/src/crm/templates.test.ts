import { describe, expect, it } from "vitest";

import { fillTemplate, unfilled, varsFor } from "./templates";

describe("mail templates", () => {
  const vars = varsFor({ person: "  Anna  Berg ", company: "Acme", deal: "Acme PoC", me: "Timur Tukaev" });
  it("takes the first word of the person's name", () => {
    expect(vars).toEqual({ first_name: "Anna", name: "Anna  Berg", company: "Acme", deal: "Acme PoC", my_name: "Timur Tukaev" });
    expect(varsFor({}).first_name).toBeUndefined();
  });
  it("fills the known fields and leaves the rest visible", () => {
    expect(fillTemplate("Hi {{first_name}}, about {{ deal }} at {{company}}. {{my_name}}", vars)).toBe("Hi Anna, about Acme PoC at Acme. Timur Tukaev");
    expect(fillTemplate("{{title}} {{first_name}}", vars)).toBe("{{title}} Anna");
    expect(fillTemplate("Hi {{first_name}}", {})).toBe("Hi {{first_name}}");
  });
  it("lists the fields still to fill once each", () => {
    expect(unfilled("{{a}} {{ b }} {{a}}")).toEqual(["a", "b"]);
    expect(unfilled("none")).toEqual([]);
  });
});
