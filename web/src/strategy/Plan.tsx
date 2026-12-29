// The Plan tab: the year's plan file as YAML. Those who may write the
// strategy paste or load a new file, check it, and save it; every problem
// shows with its line. The import takes the plan and the text together, for
// a year that has none yet.

import { useEffect, useState, type ChangeEvent } from "react";

import { SalesError } from "../api";
import { HelpTip } from "../HelpTip";
import { ErrorState, Skeleton, useToast } from "../ui";
import { errorText, useLoad } from "../crm/useLoad";
import { strategyApi, type Problem } from "./api";
import type { TabProps } from "./Strategy";

function problemsOf(e: unknown): Problem[] {
  return e instanceof SalesError && Array.isArray(e.body?.problems) ? (e.body?.problems as Problem[]) : [];
}

async function readFile(e: ChangeEvent<HTMLInputElement>): Promise<string | null> {
  const f = e.target.files?.[0];
  e.target.value = "";
  return f ? f.text() : null;
}

export default function PlanTab({ year, onChanged }: TabProps) {
  const plan = useLoad(() => strategyApi.plan(year).catch((e: unknown) => (e instanceof SalesError && e.status === 404 ? { year, yaml: "", problems: [], version: undefined } : Promise.reject(e))), [year]);
  const toast = useToast();
  const [draft, setDraft] = useState("");
  const [text, setText] = useState("");
  const [problems, setProblems] = useState<Problem[] | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (plan.data) {
      setDraft(plan.data.yaml);
      setProblems(plan.data.problems.length ? plan.data.problems : null);
    }
  }, [plan.data]);

  if (plan.error && !plan.data) {
    return <ErrorState text={`The plan could not be loaded. ${plan.error.detail}`} code={plan.error.code} onRetry={() => void plan.reload()} />;
  }
  if (!plan.data) {
    return <Skeleton shape="text" count={12} />;
  }
  const empty = plan.data.yaml === "";
  const changed = draft !== plan.data.yaml;

  const run = async (what: () => Promise<void>) => {
    setBusy(true);
    try {
      await what();
    } catch (e) {
      const list = problemsOf(e);
      setProblems(list);
      toast.toast({ tone: "error", text: list.length ? `The plan has ${list.length === 1 ? "a problem" : `${list.length} problems`}; nothing is saved.` : `Nothing is saved. ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const check = () =>
    run(async () => {
      const r = await strategyApi.checkPlan(year, draft);
      setProblems(r.problems);
      if (r.problems.length === 0) toast.toast({ tone: "success", text: "The plan reads without problems." });
    });
  const save = () =>
    run(async () => {
      if (empty) {
        await strategyApi.importStrategy(year, draft, text || undefined);
      } else {
        await strategyApi.setPlan(year, draft, plan.data?.version);
        if (text) await strategyApi.setDocument(year, text);
      }
      setProblems(null);
      setText("");
      toast.toast({ tone: "success", text: empty ? "The strategy is imported." : "The plan is saved." });
      await plan.reload();
      onChanged();
    });

  const lines = draft.split("\n").length;
  return (
    <div className="st-plan">
      <div className="st-actions st-actions-top">
        <label className="ui-btn st-file">
          Load a plan file…
          <input type="file" accept=".yaml,.yml,text/yaml,text/plain" className="ui-visually-hidden" onChange={(e) => void readFile(e).then((t) => t !== null && setDraft(t))} />
        </label>
        <label className="ui-btn st-file">
          {text ? "Text loaded, load another…" : "Load the text, Markdown…"}
          <input type="file" accept=".md,.markdown,text/markdown,text/plain" className="ui-visually-hidden" onChange={(e) => void readFile(e).then((t) => t !== null && setText(t))} />
        </label>
        <HelpTip id="strategy.plan" />
        <span className="ui-toolbar-gap" />
        <button type="button" className="ui-btn" disabled={busy || draft.trim() === ""} onClick={() => void check()}>
          Check
        </button>
        <button type="button" className="ui-btn ui-btn-primary" disabled={busy || draft.trim() === "" || (!changed && !text && !empty)} onClick={() => void save()}>
          {empty ? "Import" : "Save the plan"}
        </button>
      </div>
      {empty && <p className="sales-muted">The year has no plan yet. Load the plan file and, if there is one, the strategy's text, then import them together.</p>}
      {problems && problems.length > 0 && (
        <section className="st-problems" role="alert" aria-label="Problems of the plan">
          <h2 className="st-h4">The plan has {problems.length === 1 ? "a problem" : `${problems.length} problems`}</h2>
          <ul>
            {problems.map((p, i) => (
              <li key={i}>
                {p.line ? (
                  <button type="button" className="ui-link-btn" onClick={() => goLine(p.line as number)}>
                    Line {p.line}
                  </button>
                ) : null}
                {p.line ? " · " : ""}
                {p.path && <code>{p.path}</code>}
                {p.path ? ": " : ""}
                {p.detail}
              </li>
            ))}
          </ul>
        </section>
      )}
      {problems && problems.length === 0 && <p className="st-ok">The plan reads without problems.</p>}
      <div className="st-editor">
        <pre className="st-gutter" aria-hidden="true">
          {Array.from({ length: lines }, (_, i) => {
            const n = i + 1;
            const hit = problems?.some((p) => p.line === n);
            return (
              <span key={n} className={hit ? "st-gutter-bad" : undefined}>
                {n}
                {"\n"}
              </span>
            );
          })}
        </pre>
        <textarea
          id="st-plan-yaml"
          className="ui-input st-code"
          aria-label="The plan file, YAML"
          value={draft}
          spellCheck={false}
          wrap="off"
          rows={Math.min(40, Math.max(12, lines))}
          onChange={(e) => {
            setDraft(e.target.value);
            setProblems(null);
          }}
        />
      </div>
    </div>
  );
}

/** goLine moves the caret of the plan's editor to a line. */
function goLine(line: number) {
  const el = document.getElementById("st-plan-yaml") as HTMLTextAreaElement | null;
  if (!el) return;
  const at = el.value.split("\n").slice(0, line - 1).join("\n").length + (line > 1 ? 1 : 0);
  el.focus();
  el.setSelectionRange(at, at);
  const lh = parseFloat(getComputedStyle(el).lineHeight) || 18;
  el.scrollTop = Math.max(0, (line - 4) * lh);
}
