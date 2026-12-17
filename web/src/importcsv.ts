// The Import screen's column mapping: the header of a CSV is read here,
// each column is matched to the field the server would read it as (the
// keys of pkg/sales/importer.go ParseCSV), and the chosen mapping is sent
// by rewriting the header row with those keys. Pure; tested in
// importcsv.test.ts.

/** ImportField: a field the import reads, under the column key the server
 *  recognises. */
export interface ImportField {
  key: string;
  label: string;
  /** aliases: the column titles (as headerKey reduces them) read as it. */
  aliases: string[];
}

export const IMPORT_FIELDS: readonly ImportField[] = [
  { key: "fullname", label: "Person: full name", aliases: ["fullname", "personname"] },
  { key: "firstname", label: "Person: first name", aliases: ["firstname"] },
  { key: "lastname", label: "Person: last name", aliases: ["lastname"] },
  { key: "title", label: "Person: job title", aliases: ["title", "jobtitle", "position"] },
  { key: "email", label: "Person: email", aliases: ["email", "workemail", "emailaddress"] },
  { key: "personlinkedinurl", label: "Person: LinkedIn", aliases: ["personlinkedinurl", "linkedin", "linkedinurl", "linkedinprofile", "linkedinprofileurl"] },
  { key: "city", label: "Person: city", aliases: ["city"] },
  { key: "state", label: "Person: state or region", aliases: ["state"] },
  { key: "country", label: "Country", aliases: ["country"] },
  { key: "seniority", label: "Person: seniority", aliases: ["seniority"] },
  { key: "role", label: "Person: role in the deal", aliases: ["role"] },
  { key: "apollocontactid", label: "Person: Apollo id", aliases: ["apollocontactid", "contactid"] },
  { key: "company", label: "Company: name", aliases: ["company", "companyname", "organization", "organizationname", "account", "accountname"] },
  { key: "website", label: "Company: website", aliases: ["website", "domain", "companydomain", "companywebsite", "companyurl"] },
  { key: "companylinkedinurl", label: "Company: LinkedIn", aliases: ["companylinkedinurl", "companylinkedin"] },
  { key: "companycountry", label: "Company: country", aliases: ["companycountry"] },
  { key: "employees", label: "Company: employees", aliases: ["employees", "numberofemployees", "employeecount", "companyemployees"] },
  { key: "annualrevenue", label: "Company: annual revenue", aliases: ["annualrevenue", "revenue", "companyannualrevenue"] },
  { key: "industry", label: "Company: industry", aliases: ["industry", "companyindustry"] },
  { key: "apolloaccountid", label: "Company: Apollo id", aliases: ["apolloaccountid", "accountid"] },
  { key: "segment", label: "Segment", aliases: ["segment"] },
  { key: "tier", label: "Tier", aliases: ["tier"] },
  { key: "tags", label: "Tags", aliases: ["tags", "labels"] },
  { key: "notes", label: "Notes", aliases: ["notes", "note"] },
  { key: "source", label: "Source", aliases: ["source"] },
];

/** SKIP: a column the import leaves out. */
export const SKIP = "";

/** The keys that make a file a list of people, as the server decides. */
const PERSON_KEYS = new Set(["firstname", "lastname", "fullname", "personlinkedinurl", "title", "apollocontactid"]);

/** headerKey reduces a column title to its letters and digits, lower-cased
 *  (importer.go headerKey). */
export function headerKey(s: string): string {
  return [...s.toLowerCase()].filter((c) => /[\p{L}\p{N}]/u.test(c)).join("");
}

/** sniffDelimiter: the separator of the header line, as the server picks
 *  it: the most frequent of , ; tab | outside quotes, a comma when none. */
export function sniffDelimiter(csv: string): string {
  const end = csv.search(/[\r\n]/);
  const header = end >= 0 ? csv.slice(0, end) : csv;
  const counts: Record<string, number> = {};
  let quoted = false;
  for (const c of header) {
    if (c === '"') {
      quoted = !quoted;
    } else if (!quoted && (c === "," || c === ";" || c === "\t" || c === "|")) {
      counts[c] = (counts[c] ?? 0) + 1;
    }
  }
  let best = ",";
  let n = 0;
  for (const c of [",", ";", "\t", "|"]) {
    if ((counts[c] ?? 0) > n) {
      best = c;
      n = counts[c];
    }
  }
  return best;
}

/** parseRows reads up to limit rows of a CSV (quotes, doubled quotes and
 *  line breaks inside quotes), and where the header row ends. */
export function parseRows(csv: string, delimiter: string, limit: number): { rows: string[][]; headerEnd: number } {
  const text = csv.replace(/^\ufeff/, "");
  const offset = csv.length - text.length;
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  let headerEnd = csv.length;
  const endRow = (at: number) => {
    row.push(cell);
    if (rows.length === 0) {
      headerEnd = at + offset;
    }
    if (row.length > 1 || row[0].trim() !== "") {
      rows.push(row);
    }
    row = [];
    cell = "";
  };
  for (let i = 0; i < text.length && rows.length < limit; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        cell += '"';
        i++;
      } else if (c === '"') {
        quoted = false;
      } else {
        cell += c;
      }
    } else if (c === '"') {
      quoted = true;
    } else if (c === delimiter) {
      row.push(cell);
      cell = "";
    } else if (c === "\n" || c === "\r") {
      endRow(i);
      if (c === "\r" && text[i + 1] === "\n") {
        i++;
      }
    } else {
      cell += c;
    }
  }
  if (rows.length < limit && (cell !== "" || row.length > 0)) {
    endRow(text.length);
  }
  return { rows, headerEnd };
}

/** autoMapping: the field each column is read as, the way the server
 *  reads the header: the first column of a key wins, and "name" is the
 *  person's name in a list of people and the company's otherwise. */
export function autoMapping(headers: string[]): string[] {
  const byAlias = new Map<string, string>();
  for (const f of IMPORT_FIELDS) {
    for (const a of f.aliases) {
      byAlias.set(a, f.key);
    }
  }
  const keys = headers.map(headerKey);
  const people = keys.some((k) => PERSON_KEYS.has(byAlias.get(k) ?? "") );
  const taken = new Set<string>();
  return keys.map((k) => {
    let field = byAlias.get(k) ?? SKIP;
    if (k === "name") {
      field = people ? "fullname" : "company";
    }
    if (!field || taken.has(field)) {
      return SKIP;
    }
    taken.add(field);
    return field;
  });
}

/** mappingProblem: why a mapping cannot be imported, or "" when it can. */
export function mappingProblem(mapping: string[]): string {
  const has = (k: string) => mapping.includes(k);
  if (!has("fullname") && !has("firstname") && !has("lastname") && !has("company")) {
    return "Choose which column holds the person's name or the company's name.";
  }
  const dup = mapping.find((k, i) => k && mapping.indexOf(k) !== i);
  if (dup) {
    return `Two columns are imported as ${IMPORT_FIELDS.find((f) => f.key === dup)?.label ?? dup}; keep one.`;
  }
  return "";
}

/** applyMapping rewrites the header row with the chosen fields' keys, so
 *  the server reads each column as mapped; a skipped column gets a title
 *  the server does not know. */
export function applyMapping(csv: string, mapping: string[]): string {
  const delimiter = sniffDelimiter(csv);
  const { headerEnd } = parseRows(csv, delimiter, 1);
  const header = mapping.map((k, i) => k || `skipped column ${i + 1}`).join(delimiter);
  return header + csv.slice(headerEnd);
}
