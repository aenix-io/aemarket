import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import {
  AccessScreen,
  canWords,
  groupWords,
  identityWords,
  roleWords,
} from "./Access";

it("shows the access editor and the review only to administrators", () => {
  const draw = (admin: boolean) =>
    renderToStaticMarkup(
      <SalesProvider
        value={salesCtx(
          { ...salesState(), can_admin: admin },
          { view: "access", query: {} },
        )}
      >
        <AccessScreen />
      </SalesProvider>,
    );
  const admin = draw(true);
  expect(admin).toContain("Save access settings");
  expect(admin).toContain("Who can do what");
  expect(admin).toContain("Sign-in name");
  for (const word of ["User ID", "Principal", "Verbs", "No permissions"])
    expect(admin).not.toContain(word);
  expect(draw(false)).toContain("Only an administrator can manage access.");
  expect(draw(false)).not.toContain("textarea");
});

describe("access in words", () => {
  it("writes sign-ins without their prefixes", () => {
    expect(identityWords("github:tym83")).toBe("GitHub: tym83");
    expect(identityWords("oidc:leonella@aemarket.local")).toBe(
      "leonella@aemarket.local",
    );
    expect(groupWords("domain:aenix.io")).toBe("Email domain: aenix.io");
    expect(groupWords("github-org:cozystack")).toBe(
      "GitHub organization: cozystack",
    );
  });
  it("writes roles and rights as words", () => {
    expect(roleWords("viewer")).toBe("Viewer");
    expect(roleWords("admin")).toBe("Administrator");
    expect(roleWords("auditor")).toBe("auditor");
    expect(canWords([])).toBe("No access");
    expect(canWords(["view"])).toBe("View");
    expect(canWords(["view", "edit"])).toBe("View and edit");
    expect(canWords(["view", "edit", "admin"])).toBe(
      "View, edit and administer",
    );
  });
});
