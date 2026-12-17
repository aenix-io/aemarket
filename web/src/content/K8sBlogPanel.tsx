// The Kubernetes blog panel of the composer (docs/design/content.md,
// "Kubernetes blog"): the checks, the bundle as it goes to the owner's fork
// (file tree, front matter, body), the owner's commit message, the PR text
// and the Slack pitch, with copy buttons, and the steps the owner takes
// himself. The composer embeds it for a k8s_blog variant and passes the
// backend's preview; the panel never publishes anything itself.

import { useId, useState, type ReactNode } from "react";

import { Badge, Icon, useToast, type IconName } from "../ui";
import { countLevels, fileTree, sortFindings, summary, type K8sFinding, type K8sPreview, type TreeNode } from "./k8sblog";
import "./k8sblog.css";

export interface K8sBlogPanelProps {
  preview: K8sPreview;
  /** commitMessage: the owner's own message; the Kubernetes AI policy does
   *  not allow a generated one, so the panel never fills it in. */
  commitMessage: string;
  onCommitMessageChange: (message: string) => void;
  /** onPRChange: when given, the PR title and body are editable. */
  onPRChange?: (title: string, body: string) => void;
  /** onPitchURLChange: when given, the owner pastes the pitch thread's link
   *  here, and the PR body cites it. */
  pitchThreadURL?: string;
  onPitchURLChange?: (url: string) => void;
}

const LEVEL_ICON: Record<K8sFinding["level"], IconName> = { error: "alert", warning: "flag", info: "info" };
const LEVEL_LABEL: Record<K8sFinding["level"], string> = { error: "Blocks", warning: "Warning", info: "Note" };

export function FindingList({ findings, empty }: { findings: K8sFinding[]; empty?: string }) {
  if (findings.length === 0) {
    return empty ? <p className="k8s-ok"><Icon name="check" size={14} /> {empty}</p> : null;
  }
  return (
    <ul className="k8s-findings">
      {sortFindings(findings).map((f, i) => (
        <li key={`${f.code}-${f.line ?? 0}-${i}`} className={`k8s-finding k8s-${f.level}`}>
          <Icon name={LEVEL_ICON[f.level]} size={14} />
          <span className="k8s-finding-level">{LEVEL_LABEL[f.level]}</span>
          <span className="k8s-finding-text">
            {f.message}
            {f.line ? <span className="k8s-finding-where"> Line {f.line}.</span> : null}
          </span>
          <span className="k8s-finding-rule" title="The rule's number in the Kubernetes blog research">§7.{f.rule}</span>
        </li>
      ))}
    </ul>
  );
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const { toast } = useToast();
  return (
    <button
      type="button"
      className="ui-btn ui-btn-small"
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(
          () => toast({ text: `${label} copied` }),
          () => toast({ text: `Could not copy the ${label.toLowerCase()}`, tone: "error" }),
        );
      }}
    >
      <Icon name="copy" size={14} /> Copy
    </button>
  );
}

function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <section className="k8s-section" aria-labelledby={id}>
      <header className="k8s-section-head">
        <h3 id={id}>{title}</h3>
        {aside}
      </header>
      {children}
    </section>
  );
}

function Tree({ nodes, index }: { nodes: TreeNode[]; index: string }) {
  return (
    <ul className="k8s-tree">
      {nodes.map((n) => (
        <li key={n.path}>
          <span className={n.path === index ? "k8s-tree-index" : undefined}>
            <Icon name={n.children.length > 0 ? "file" : n.name.endsWith(".md") ? "text" : "attach"} size={14} /> {n.name}
          </span>
          {n.children.length > 0 && <Tree nodes={n.children} index={index} />}
        </li>
      ))}
    </ul>
  );
}

export function K8sBlogPanel(p: K8sBlogPanelProps) {
  const pv = p.preview;
  const [showBody, setShowBody] = useState(false);
  const commitId = useId();
  const titleId = useId();
  const bodyId = useId();
  const pitchId = useId();
  const all = [...pv.findings, ...pv.commit_findings, ...pv.pr_findings];
  const c = countLevels(all);
  const site = pv.blog === "contributor" ? "kubernetes.dev" : "kubernetes.io";
  return (
    <div className="k8s-panel">
      <header className="k8s-head">
        <div>
          <h2>Kubernetes blog ({site})</h2>
          <p className="k8s-sub">
            {pv.repository}, branch <code>{pv.branch}</code> in your fork
          </p>
        </div>
        <Badge tone={c.error > 0 ? "danger" : c.warning > 0 ? "warning" : "success"}>{summary(pv)}</Badge>
      </header>

      <Section title="Checks" aside={<span className="k8s-count">{c.error} blocking · {c.warning} warnings · {c.info} notes</span>}>
        <FindingList findings={pv.findings} empty="The post passes every rule of the Kubernetes blog." />
      </Section>

      <Section title="Files">
        <Tree nodes={fileTree(pv.tree)} index={pv.index_path} />
        <h4 className="k8s-label">Front matter</h4>
        <pre className="k8s-code">{`---\n${pv.front_matter}---`}</pre>
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-expanded={showBody} onClick={() => setShowBody(!showBody)}>
          <Icon name={showBody ? "chevron-up" : "chevron-down"} size={14} /> {showBody ? "Hide the body" : "Show the body"}
        </button>
        {showBody && <pre className="k8s-code k8s-body">{pv.body}</pre>}
      </Section>

      <Section title="Commit message">
        <label htmlFor={commitId} className="k8s-hint">
          Write it yourself: the Kubernetes AI policy does not accept generated commit messages, and the commit carries no AI trailer.
        </label>
        <textarea
          id={commitId}
          className="k8s-input k8s-commit"
          rows={4}
          value={p.commitMessage}
          placeholder="Add blog post on <topic>"
          onChange={(e) => p.onCommitMessageChange(e.target.value)}
        />
        <FindingList findings={pv.commit_findings} />
      </Section>

      <Section title="Pull request" aside={<CopyButton text={`${pv.pr_title}\n\n${pv.pr_body}`} label="PR text" />}>
        <label htmlFor={titleId} className="k8s-label">Title</label>
        <input
          id={titleId}
          className="k8s-input"
          value={pv.pr_title}
          readOnly={!p.onPRChange}
          onChange={(e) => p.onPRChange?.(e.target.value, pv.pr_body)}
        />
        <label htmlFor={bodyId} className="k8s-label">Description</label>
        <textarea
          id={bodyId}
          className="k8s-input k8s-prbody"
          rows={12}
          value={pv.pr_body}
          readOnly={!p.onPRChange}
          onChange={(e) => p.onPRChange?.(pv.pr_title, e.target.value)}
        />
        <FindingList findings={pv.pr_findings} />
      </Section>

      <Section title={`Pitch for ${pv.pitch_channel}`} aside={<CopyButton text={pv.pitch} label="Pitch" />}>
        <p className="k8s-hint">
          Post it yourself in{" "}
          <a href={pv.pitch_url} target="_blank" rel="noreferrer">
            {pv.pitch_channel} <Icon name="external" size={12} />
          </a>
          , then paste the link to the thread here for the PR description.
        </p>
        <pre className="k8s-code k8s-pitch">{pv.pitch}</pre>
        {p.onPitchURLChange && (
          <>
            <label htmlFor={pitchId} className="k8s-label">Link to the pitch thread</label>
            <input
              id={pitchId}
              className="k8s-input"
              type="url"
              value={p.pitchThreadURL ?? ""}
              placeholder="https://kubernetes.slack.com/archives/…"
              onChange={(e) => p.onPitchURLChange?.(e.target.value)}
            />
          </>
        )}
      </Section>

      <Section title="Your steps">
        <ol className="k8s-steps">
          {pv.checklist.map((s) => (
            <li key={s.rule}>{s.text}</li>
          ))}
        </ol>
      </Section>
    </div>
  );
}
