// Types and pure helpers of the Kubernetes blog panel. The types mirror the
// JSON of pkg/content/k8sblog.Preview, which the backend returns for a
// k8s_blog variant.

export type K8sLevel = "error" | "warning" | "info";

export interface K8sFinding {
  code: string;
  /** rule: the item of section 7 of docs/research/k8s-blog.md. */
  rule: number;
  level: K8sLevel;
  message: string;
  /** line: the line of the post's body, when the finding points at one. */
  line?: number;
}

export interface K8sChecklistItem {
  rule: number;
  text: string;
}

export interface K8sPreview {
  blog: "main" | "contributor";
  repository: string;
  branch: string;
  index_path: string;
  tree: string[];
  front_matter: string;
  body: string;
  findings: K8sFinding[];
  blocked: boolean;
  pr_title: string;
  pr_body: string;
  pr_findings: K8sFinding[];
  commit_message: string;
  commit_findings: K8sFinding[];
  pitch_channel: string;
  pitch_url: string;
  pitch: string;
  checklist: K8sChecklistItem[];
}

export interface TreeNode {
  name: string;
  path: string;
  children: TreeNode[];
}

/** fileTree turns file paths into a folder tree, folders first, each level
 *  sorted by name; a chain of single folders is joined into one node
 *  ("content/en/blog/_posts/2026"). */
export function fileTree(paths: string[]): TreeNode[] {
  const root: TreeNode = { name: "", path: "", children: [] };
  for (const p of paths) {
    let node = root;
    const parts = p.split("/").filter(Boolean);
    parts.forEach((part, i) => {
      const path = parts.slice(0, i + 1).join("/");
      let next = node.children.find((c) => c.name === part);
      if (!next) {
        next = { name: part, path, children: [] };
        node.children.push(next);
      }
      node = next;
    });
  }
  const tidy = (n: TreeNode): TreeNode => {
    let cur = { ...n, children: n.children.map(tidy) };
    while (cur.children.length === 1 && cur.children[0].children.length > 0 && cur.name !== "") {
      const only = cur.children[0];
      cur = { name: `${cur.name}/${only.name}`, path: only.path, children: only.children };
    }
    cur.children.sort((a, b) => Number(b.children.length > 0) - Number(a.children.length > 0) || a.name.localeCompare(b.name));
    return cur;
  };
  return tidy(root).children;
}

const LEVEL_ORDER: Record<K8sLevel, number> = { error: 0, warning: 1, info: 2 };

/** sortFindings orders findings as the backend does: errors, warnings,
 *  then notes; by line within a level. */
export function sortFindings(fs: K8sFinding[]): K8sFinding[] {
  return [...fs].sort((a, b) => LEVEL_ORDER[a.level] - LEVEL_ORDER[b.level] || (a.line ?? 0) - (b.line ?? 0) || a.code.localeCompare(b.code));
}

/** countLevels counts the findings of each level. */
export function countLevels(fs: K8sFinding[]): Record<K8sLevel, number> {
  const out: Record<K8sLevel, number> = { error: 0, warning: 0, info: 0 };
  for (const f of fs) out[f.level]++;
  return out;
}

/** summary is the one-line state of the submission for the panel header. */
export function summary(p: K8sPreview): string {
  const all = [...p.findings, ...p.commit_findings, ...p.pr_findings];
  const c = countLevels(all);
  if (c.error > 0) return `${c.error} ${c.error === 1 ? "problem blocks" : "problems block"} the submission`;
  if (c.warning > 0) return `Ready to submit; ${c.warning} ${c.warning === 1 ? "warning" : "warnings"} to review`;
  return "Ready to submit";
}
