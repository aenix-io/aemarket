// The Monthly facts tab: the form of a month. Every metric entered by hand
// and every milestone of the plan has its row; the top of the form lists
// what the month still lacks. Saving sends only what changed, and the
// server's objections show next to their field.

import { useEffect, useMemo, useState } from "react";

import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { SalesError } from "../api";
import { ErrorState, Select, Skeleton, useToast } from "../ui";
import { formatMonth } from "../ui/format";
import { errorText, useLoad } from "../crm/useLoad";
import { strategyApi, type FactMetric, type FactMilestone, type FactsView, type Problem } from "./api";
import { changesOf, formatValue, formOf, type FormState } from "./logic";
import type { TabProps } from "./Strategy";

export default function FactsTab({ year, route }: TabProps) {
  const { setQuery } = useSales();
  const month = route.query.month;
  const facts = useLoad(() => strategyApi.facts(year, month), [year, month]);
  if (facts.error && !facts.data) {
    return <ErrorState text={`The month's facts could not be loaded. ${facts.error.detail}`} code={facts.error.code} onRetry={() => void facts.reload()} />;
  }
  if (!facts.data) {
    return <Skeleton shape="row" count={10} />;
  }
  return <FactsForm key={`${year}-${facts.data.month}`} view={facts.data} onMonth={(m) => setQuery({ month: m })} onSaved={(v) => facts.set(() => v)} />;
}

/** groupBy keeps the order of first appearance. */
function groupBy<T>(xs: readonly T[], key: (x: T) => string): [string, T[]][] {
  const out = new Map<string, T[]>();
  for (const x of xs) {
    const k = key(x);
    const g = out.get(k);
    if (g) g.push(x);
    else out.set(k, [x]);
  }
  return [...out];
}

export function FactsForm({ view, onMonth, onSaved }: { view: FactsView; onMonth: (m: string) => void; onSaved: (v: FactsView) => void }) {
  const toast = useToast();
  const [form, setForm] = useState<FormState>(() => formOf(view));
  const [problems, setProblems] = useState<Problem[]>([]);
  const [bad, setBad] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  useEffect(() => setForm(formOf(view)), [view]);

  const { input } = useMemo(() => changesOf(view, form), [view, form]);
  const dirty = !!(input.metrics || input.milestones);
  const under = (path: string, at: string) => path === at || path.startsWith(`${at}.`);
  const problemOf = (id: string) => problems.filter((p) => under(p.path, `metrics.${id}`) || under(p.path, `milestones.${id}`)).map((p) => p.detail);
  const placed = (p: Problem) => [...view.metrics, ...view.milestones].some((m) => under(p.path, `metrics.${m.id}`) || under(p.path, `milestones.${m.id}`));
  const loose = problems.filter((p) => !placed(p));
  const missing = new Set([...view.missing.metrics, ...view.missing.milestones]);

  const save = async () => {
    const { input: next, bad: wrong } = changesOf(view, form);
    setBad(wrong);
    if (wrong.length) {
      return;
    }
    setSaving(true);
    try {
      const v = await strategyApi.setFacts(view.year, view.month, next);
      setProblems([]);
      onSaved(v);
      toast.toast({ tone: "success", text: `The facts for ${formatMonth(view.month, true)} are saved.` });
    } catch (e) {
      const list = e instanceof SalesError && Array.isArray(e.body?.problems) ? (e.body?.problems as Problem[]) : [];
      setProblems(list);
      toast.toast({ tone: "error", text: list.length ? "The facts were not saved: some values are wrong, see the marked fields." : `The facts were not saved. ${errorText(e)}` });
    } finally {
      setSaving(false);
    }
  };

  const setMetric = (id: string, patch: Partial<FormState["metrics"][string]>) => setForm((f) => ({ ...f, metrics: { ...f.metrics, [id]: { ...f.metrics[id], ...patch } } }));
  const setMs = (id: string, patch: Partial<FormState["milestones"][string]>) => setForm((f) => ({ ...f, milestones: { ...f.milestones, [id]: { ...f.milestones[id], ...patch } } }));
  const titleOf = (id: string) => view.metrics.find((m) => m.id === id)?.title ?? view.milestones.find((m) => m.id === id)?.title ?? id;

  return (
    <form
      className="st-facts"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="st-facts-bar">
        <Select label="Month" value={view.month} onChange={(m) => m && onMonth(m)} options={view.months.map((m) => ({ value: m, label: `${formatMonth(m, true)}${view.fact_months.includes(m) ? "" : " · nothing entered"}` }))} />
        <HelpTip id="strategy.facts" />
        <span className="ui-toolbar-gap" />
        {view.facts.updated_by && <span className="sales-muted st-small">Last saved by {view.facts.updated_by}</span>}
        <button type="submit" className="ui-btn ui-btn-primary" disabled={!dirty || saving}>
          Save the month
        </button>
      </div>
      {missing.size > 0 ? (
        <section className="st-missing" aria-label="What the month lacks">
          <h2 className="st-h4">
            Not entered for {formatMonth(view.month, true)} <span className="ui-tnum sales-muted">{missing.size}</span>
          </h2>
          <ul>
            {[...missing].map((id) => (
              <li key={id}>
                <a href={`#st-f-${id}`} className="ui-link">
                  {titleOf(id)}
                </a>
              </li>
            ))}
          </ul>
        </section>
      ) : (
        <p className="sales-muted">Everything the plan asks for {formatMonth(view.month, true)} is entered.</p>
      )}
      {loose.length > 0 && (
        <ul className="st-problems" role="alert">
          {loose.map((p, i) => (
            <li key={i}>{p.detail}</li>
          ))}
        </ul>
      )}
      <h2 className="st-h2">Metrics</h2>
      {groupBy(view.metrics, (m) => m.where ?? m.section).map(([where, ms]) => (
        <fieldset className="st-fieldset" key={`m-${where}`}>
          <legend>{where}</legend>
          {ms.map((m) => (
            <MetricField key={m.id} m={m} value={form.metrics[m.id]} missing={missing.has(m.id)} errors={[...problemOf(m.id), ...(bad.includes(m.id) ? ["This is not a number."] : [])]} onChange={(p) => setMetric(m.id, p)} />
          ))}
        </fieldset>
      ))}
      <h2 className="st-h2">Milestones and readiness</h2>
      {groupBy(view.milestones, (m) => m.where ?? m.section).map(([where, ms]) => (
        <fieldset className="st-fieldset" key={`s-${where}`}>
          <legend>{where}</legend>
          {ms.map((m) => (
            <MilestoneField key={m.id} m={m} value={form.milestones[m.id]} missing={missing.has(m.id)} errors={problemOf(m.id)} onChange={(p) => setMs(m.id, p)} />
          ))}
        </fieldset>
      ))}
      <div className="st-actions">
        <button type="submit" className="ui-btn ui-btn-primary" disabled={!dirty || saving}>
          Save the month
        </button>
      </div>
    </form>
  );
}

function MetricField({ m, value, missing, errors, onChange }: { m: FactMetric; value?: { value: string; note: string }; missing: boolean; errors: string[]; onChange: (p: Partial<{ value: string; note: string }>) => void }) {
  const id = `st-f-${m.id}`;
  const err = errors.length ? `${id}-err` : undefined;
  const unit = m.unit === "percent" ? "%" : m.unit === "usd" ? "$" : m.unit === "days" ? "days" : "";
  return (
    <div className={`st-field${missing ? " st-field-missing" : ""}`}>
      <label htmlFor={id} className="st-label">
        {m.title ?? m.id}
        {m.per === "month" && <span className="sales-muted"> · for the month</span>}
      </label>
      <span className="st-field-input">
        <input id={id} className="ui-input ui-tnum" inputMode="decimal" value={value?.value ?? ""} aria-invalid={errors.length ? true : undefined} aria-describedby={err} onChange={(e) => onChange({ value: e.target.value })} />
        {unit && <span className="sales-muted">{unit}</span>}
      </span>
      <input className="ui-input st-note" aria-label={`Note: ${m.title ?? m.id}`} placeholder="Note" value={value?.note ?? ""} onChange={(e) => onChange({ note: e.target.value })} />
      <span className="st-small sales-muted st-field-hint">
        {m.previous !== undefined ? `${m.previous_month ? formatMonth(m.previous_month, true) : "Before"}: ${formatValue(m.previous, m.unit)}` : ""}
        {m.target !== undefined ? `${m.previous !== undefined ? " · " : ""}target ${formatValue(m.target, m.unit)}` : ""}
      </span>
      {err && (
        <span id={err} className="st-field-err">
          {errors.join(" ")}
        </span>
      )}
    </div>
  );
}

type MsForm = { done: boolean; date: string; evidence: string; note: string };

function MilestoneField({ m, value, missing, errors, onChange }: { m: FactMilestone; value?: MsForm; missing: boolean; errors: string[]; onChange: (p: Partial<MsForm>) => void }) {
  const id = `st-f-${m.id}`;
  const err = errors.length ? `${id}-err` : undefined;
  const v = value ?? { done: false, date: "", evidence: "", note: "" };
  return (
    <div className={`st-field st-field-ms${missing ? " st-field-missing" : ""}`}>
      <label className="st-label st-check">
        <input id={id} type="checkbox" checked={v.done} aria-describedby={err} onChange={(e) => onChange({ done: e.target.checked })} />
        {m.title}
        <span className="sales-muted st-small"> · due {m.by === "ongoing" ? "all year" : m.by}</span>
      </label>
      <input className="ui-input st-date" type="date" aria-label={`Day met: ${m.title}`} value={v.date} onChange={(e) => onChange({ date: e.target.value })} />
      <input className="ui-input st-evidence" type="url" aria-label={`Evidence link: ${m.title}`} placeholder="https://… evidence" value={v.evidence} onChange={(e) => onChange({ evidence: e.target.value })} />
      <input className="ui-input st-note" aria-label={`Note: ${m.title}`} placeholder="Note" value={v.note} onChange={(e) => onChange({ note: e.target.value })} />
      {m.before && !value?.done && m.before.done && <span className="st-small sales-muted st-field-hint">Done in an earlier month</span>}
      {err && (
        <span id={err} className="st-field-err">
          {errors.join(" ")}
        </span>
      )}
    </div>
  );
}
