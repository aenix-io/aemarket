// The fictional company the scenarios are played in. Every name, address
// and domain is made up; the domains end in .test, which never resolves.

export interface Person {
  /** id: the user of the access policy. */
  id: string;
  name: string;
  email: string;
  role: "admin" | "editor" | "viewer" | "reviewer" | "none";
}

export const PEOPLE = {
  olga: { id: "olga", name: "Olga Admin", email: "olga@northwind.test", role: "admin" },
  erik: { id: "erik", name: "Erik Seller", email: "erik@northwind.test", role: "editor" },
  vera: { id: "vera", name: "Vera Viewer", email: "vera@northwind.test", role: "viewer" },
  rita: { id: "rita", name: "Rita Reviewer", email: "rita@northwind.test", role: "reviewer" },
  sam: { id: "sam", name: "Sam Stranger", email: "sam@elsewhere.test", role: "none" },
} as const satisfies Record<string, Person>;
