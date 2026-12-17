// Tests of the Kubernetes blog panel: the pure helpers, and the panel drawn
// on the server from a preview shaped like the backend's.

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { AppProviders } from "../ui";
import { K8sBlogPanel } from "./K8sBlogPanel";
import { countLevels, fileTree, sortFindings, summary, type K8sPreview } from "./k8sblog";

const DIR = "content/en/blog/_posts/2026/stateful-surprises";

const PREVIEW: K8sPreview = {
  blog: "main",
  repository: "kubernetes/website",
  branch: "blog-stateful-surprises",
  index_path: `${DIR}/index.md`,
  tree: [`${DIR}/index.md`, `${DIR}/zones.png`],
  front_matter: 'layout: blog\ntitle: "Stateful Surprises"\ndraft: true\nslug: stateful-surprises\nauthor: >\n  [Timur Tukaev](https://github.com/tym83) (Ænix)\n',
  body: "Stateful applications fail.\n",
  findings: [
    { code: "no_docs_link", rule: 6, level: "warning", message: "The post has no link to the Kubernetes documentation." },
    { code: "heading_h1", rule: 8, level: "error", message: "The body has a # heading.", line: 12 },
    { code: "title_cased", rule: 18, level: "info", message: "The title is written in title case." },
  ],
  blocked: true,
  pr_title: "Add blog post on Stateful Surprises",
  pr_body: "### Description\n\nThis PR adds a new blog post.\n\n### Issue\n",
  pr_findings: [],
  commit_message: "",
  commit_findings: [{ code: "commit_empty", rule: 31, level: "error", message: "Write the commit message yourself." }],
  pitch_channel: "#sig-docs-blog",
  pitch_url: "https://kubernetes.slack.com/archives/CJDHVD54J",
  pitch: "Hi #sig-docs-blog team! I would like to pitch a post.",
  checklist: [{ rule: 37, text: "Sign the CNCF CLA through EasyCLA." }],
};

describe("k8sblog helpers", () => {
  it("builds the file tree with the folder chain joined", () => {
    const t = fileTree(PREVIEW.tree);
    expect(t).toHaveLength(1);
    expect(t[0].name).toBe(DIR);
    expect(t[0].children.map((c) => c.name)).toEqual(["index.md", "zones.png"]);
    const two = fileTree(["a/b/x.md", "a/c/y.png", "a/b/z.md"]);
    expect(two[0].name).toBe("a");
    expect(two[0].children.map((c) => c.name)).toEqual(["b", "c"]);
  });

  it("orders and counts findings", () => {
    expect(sortFindings(PREVIEW.findings).map((f) => f.level)).toEqual(["error", "warning", "info"]);
    expect(countLevels(PREVIEW.findings)).toEqual({ error: 1, warning: 1, info: 1 });
  });

  it("sums up the state", () => {
    expect(summary(PREVIEW)).toBe("2 problems block the submission");
    const ok = { ...PREVIEW, findings: [PREVIEW.findings[0]], commit_findings: [] };
    expect(summary(ok)).toBe("Ready to submit; 1 warning to review");
    expect(summary({ ...ok, findings: [] })).toBe("Ready to submit");
  });
});

describe("K8sBlogPanel", () => {
  it("shows the checks, the bundle, the commit message, the PR and the pitch", () => {
    const html = renderToStaticMarkup(
      <AppProviders>
        <K8sBlogPanel preview={PREVIEW} commitMessage="" onCommitMessageChange={() => undefined} onPitchURLChange={() => undefined} />
      </AppProviders>,
    );
    for (const want of [
      "Kubernetes blog (kubernetes.io)",
      "blog-stateful-surprises",
      "2 problems block the submission",
      "The body has a # heading.",
      "Line 12.",
      "§7.8",
      DIR,
      "zones.png",
      "draft: true",
      "Write the commit message yourself.",
      "Add blog post on Stateful Surprises",
      "Pitch for #sig-docs-blog",
      "Hi #sig-docs-blog team!",
      "Link to the pitch thread",
      "Sign the CNCF CLA",
    ]) {
      expect(html).toContain(want);
    }
    // The commit message is never filled in for the owner.
    expect(html).toMatch(/<textarea[^>]*placeholder="Add blog post on &lt;topic&gt;"[^>]*><\/textarea>/);
    // Without onPRChange the PR text is read-only.
    expect(html).toMatch(/<input[^>]*readOnly=""[^>]*value="Add blog post on Stateful Surprises"/);
  });
});
