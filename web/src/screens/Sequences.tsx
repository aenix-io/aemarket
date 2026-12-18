// Sequences: the account sequences, their playbooks and templates, and the
// week ahead. Playbooks are edited as YAML (the file the data repository
// keeps) with the server checking each change as it is typed and a preview
// of the steps; templates are a subject and a body with placeholders, and
// an approved template may go without the queue on an auto step.

import { useEffect, useMemo, useRef, useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, ConfirmButton, Empty, Field, Segmented } from "../components";
import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { segmentLabel } from "../kinds";
import { EnrolPanel, RepliesPart, StepTable } from "./OutreachParts";
import { CompanySequence, SequenceButtons, SequenceHistory, SequencePositions } from "../SequenceParts";
import { Select } from "../ui";
import { conditionWords, isGraph, startChoices, templateOptOutMissing, planKindLabel, sequenceStatusLabel, stepKind, stepWords, targetWords } from "../sequence";
import type { PlanItem, Playbook, PlaybookCheck, SequenceView, Step, Template, VariantStat } from "../types";

type Part = "sequences" | "replies" | "playbooks" | "templates" | "plan";

const PARTS: readonly { value: Part; label: string }[] = [
  { value: "sequences", label: "Sequences" },
  { value: "replies", label: "Replies" },
  { value: "playbooks", label: "Playbooks" },
  { value: "templates", label: "Templates" },
  { value: "plan", label: "The week ahead" },
];

function SequenceRow({ seq }: { seq: SequenceView }) {
  const { companies, openPanel } = useSales();
  const [open, setOpen] = useState(false);
  const company = companies.get(seq.company_id);
  return (
    <>
      <tr data-status={seq.status}>
        <th scope="row">
          <button type="button" className="sales-linklike sales-strong" onClick={() => openPanel("company", seq.company_id)}>
            {company?.name ?? seq.company_id}
          </button>
        </th>
        <td>{seq.playbook_name}</td>
        <td>{seq.graph ? <span className="sales-muted">{peopleWords(seq)}</span> : seq.person_id ? <button type="button" className="sales-linklike" onClick={() => openPanel("person", seq.person_id!)}>{seq.person_name}</button> : "—"}</td>
        <td>{seq.step_label ?? "—"}</td>
        <td>
          <span className="sales-seq-status" data-status={seq.status}>
            {sequenceStatusLabel(seq.status)}
          </span>
        </td>
        <td className="sales-seq-waiting">{seq.status_reason && seq.status !== "active" ? seq.status_reason : seq.waiting}</td>
        <td className="sales-seq-actions">
          <SequenceButtons seq={seq} />
          <button type="button" className="btn sales-btn-sm" aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? "Hide history" : "History"}
          </button>
        </td>
      </tr>
      {seq.graph && (seq.positions?.length ?? 0) > 0 && (
        <tr className="sales-seq-people-row">
          <td colSpan={7}>
            <SequencePositions seq={seq} />
          </td>
        </tr>
      )}
      {open && (
        <tr className="sales-seq-history-row">
          <td colSpan={7}>
            <SequenceHistory seq={seq} />
          </td>
        </tr>
      )}
    </>
  );
}

/** peopleWords: how many people a graph sequence works on now. */
function peopleWords(seq: SequenceView): string {
  const pos = seq.positions ?? [];
  const active = pos.filter((p) => p.status === "active").length;
  const later = pos.filter((p) => p.status === "scheduled").length;
  const parts = [`${active} in the work`];
  if (later) {
    parts.push(`${later} starting later`);
  }
  return parts.join(", ");
}

function SequencesPart() {
  const { state, canWrite, run, toast } = useSales();
  const [status, setStatus] = useState<"open" | "all">("open");
  const shown = state.sequences.filter((q) => status === "all" || q.status === "active" || q.status === "paused");
  const [starting, setStarting] = useState("");
  const free = state.companies.filter((c) => !c.parked && !c.pipedrive && !state.sequences.some((q) => q.company_id === c.id && (q.status === "active" || q.status === "paused")));
  const choices = useMemo(() => startChoices(free), [state.companies, state.sequences]);
  return (
    <section className="sales-section" data-fb="sequences.list">
      <div className="sales-filters">
        <Segmented
          label="Which sequences"
          value={status}
          options={[
            { value: "open", label: "Running and paused" },
            { value: "all", label: "All" },
          ]}
          onChange={setStatus}
        />
        <HelpTip id="sequences.which" />
        {canWrite && (
          <AsyncButton
            className="btn sales-btn-sm"
            title="The sequences also run on their own every few minutes"
            onClick={async () => {
              const r = await run(() => salesApi.tick());
              if (r.ok) {
                toast({ text: "The sequences ran" });
              }
            }}
          >
            Run the sequences now
          </AsyncButton>
        )}
        {canWrite && <HelpTip id="sequences.run_now" />}
        {canWrite && state.playbooks.length > 0 && (
          <Select label="Start a sequence at" placeholder="Start a sequence at…" options={choices} value={starting || null} onChange={(v) => setStarting(v ?? "")} clearable />
        )}
        {canWrite && state.playbooks.length > 0 && <HelpTip id="sequences.start" />}
      </div>
      {starting && state.companies.find((c) => c.id === starting) && (
        <div className="sales-seq-start">
          <CompanySequence company={state.companies.find((c) => c.id === starting)!} />
        </div>
      )}
      {shown.length === 0 ? (
        <Empty>No sequence is running. A playbook enrols the companies of its category on the next run, or start one here.</Empty>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-seq-table">
            <thead>
              <tr>
                <th scope="col">Company</th>
                <th scope="col">
                  Playbook
                  <HelpTip id="sequences.col.playbook" />
                </th>
                <th scope="col">
                  Person
                  <HelpTip id="sequences.col.person" />
                </th>
                <th scope="col">
                  Step
                  <HelpTip id="sequences.col.step" />
                </th>
                <th scope="col">
                  State
                  <HelpTip id="sequences.col.state" />
                </th>
                <th scope="col">
                  Waits for
                  <HelpTip id="sequences.col.waits" />
                </th>
                <th scope="col" aria-label="Actions">
                  <HelpTip id="sequences.col.actions" />
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((q) => (
                <SequenceRow key={q.company_id} seq={q} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

const NEW_GRAPH = `name: New multithread playbook
version: 2
applies_to: {segment: dream100, tier: 1}
people:
  roles: [decision_maker, champion, technical]
  max_parallel: 3
  stagger: 2d
  min_seniority: manager
schedule:
  days: [mon, tue, wed, thu]
  window: "09:00-17:00"
steps:
  - id: view
    linkedin: view_profile
  - id: connect
    linkedin: connect
    after: 2d
  - id: branch_connect
    branch:
      - when: {connected: true}
        goto: email1
      - when: {no_change_after: 5d}
        goto: email1
  - id: email1
    email: intro
  - id: branch_email
    branch:
      - when: {replied: true}
        goto: end
      - when: {bounced: true}
        goto: switch
      - when: {no_reply_after: 4d}
        goto: call
  - id: call
    task: call
on_account:
  replied: {stop_all: true}
  meeting: {stop_all: true, create_deal: true}
`;

const NEW_PLAYBOOK = `name: New playbook
applies_to: {segment: dream100}
roles: [champion, technical, decision_maker]
steps:
  - id: intro
    send: email
    template: intro
    when: {stage_at_least: connected}
  - id: wait1
    wait: 5d
  - id: switch
    switch: next_role
    when: {any: [{no_reply_after: 10d}, {bounced: true}, {person_left: true}]}
on:
  replied: {stop: true}
  meeting: {stop: true}
`;

/** whereNext: where a graph step leads when it is done. */
function whereNext(pb: Playbook, s: Step, i: number): string {
  if (s.next) {
    return targetWords(s.next);
  }
  return i + 1 < pb.steps.length ? `then “${pb.steps[i + 1].id}”` : targetWords("end");
}

/** GraphFlow: a graph playbook as a vertical flow, the branches as their arms. */
export function GraphFlow({ pb }: { pb: Playbook }) {
  const people = pb.people;
  const sched = pb.schedule;
  const on = pb.on_account;
  return (
    <div className="sales-pb-preview sales-pb-graph" data-fb="playbooks.preview">
      <HelpTip id="sequences.playbook.graph" />
      <p className="sales-muted">
        {pb.applies_to.manual ? "Started by hand only" : `Enrols every ${pb.applies_to.segment ? `${segmentLabel(pb.applies_to.segment)} ` : ""}company${pb.applies_to.tier ? ` of tier ${pb.applies_to.tier}` : ""} on its own`}
        {" · "}
        {people?.max_parallel ?? 1} {(people?.max_parallel ?? 1) === 1 ? "person" : "people"} at once
        {people?.stagger ? `, each next one ${people.stagger} later` : ""}
        {(people?.roles ?? pb.roles).length > 0 && <>, by {(people?.roles ?? pb.roles).map((r) => r.replace("_", " ")).join(", then ")}</>}
        {people?.min_seniority ? `, ${people.min_seniority.replace("_", " ")} or more senior` : ""}
      </p>
      {sched && (
        <p className="sales-muted">
          Acts {sched.days?.length ? `on ${sched.days.join(", ")}` : "every day"}
          {sched.window ? `, sends between ${sched.window} in each person's time` : ""}
          {sched.mailbox_cap ? `, at most ${sched.mailbox_cap} emails a mailbox a day` : ""}
        </p>
      )}
      <ol className="sales-pb-flow">
        {pb.steps.map((s, i) => {
          const kind = stepKind(s);
          return (
            <li key={s.id} data-kind={kind} id={`pb-step-${s.id}`}>
              <div className="sales-pb-node">
                <span className="sales-pb-id">{s.id}</span>
                <span>{stepWords(s)}</span>
                {s.after && <span className="sales-muted"> · {s.after} after the step before</span>}
              </div>
              {s.when && <div className="sales-muted">when {conditionWords(s.when)}</div>}
              {s.unless && <div className="sales-muted">skipped when {conditionWords(s.unless)}</div>}
              {kind === "branch" ? (
                <ul className="sales-pb-arms">
                  {(s.branch ?? []).map((a, k) => (
                    <li key={k}>
                      <span className="sales-pb-arm-when">if {conditionWords(a.when)}</span> → {targetWords(a.goto)}
                    </li>
                  ))}
                  <li className="sales-muted">while none holds, the person waits here</li>
                </ul>
              ) : kind === "goto" || kind === "switch" ? null : (
                <div className="sales-pb-next">↓ {whereNext(pb, s, i)}</div>
              )}
            </li>
          );
        })}
      </ol>
      <ul className="sales-pb-on">
        {(on?.replied?.stop_all ?? pb.on.replied?.stop ?? true) ? <li>A reply of anyone at the company stops everyone.</li> : <li>A reply goes to that person's branches; the others go on.</li>}
        {(on?.meeting?.stop_all ?? pb.on.meeting?.stop ?? true) && <li>A meeting stops everyone{on?.meeting?.create_deal ? " and creates the deal in the CRM" : ""}.</li>}
        {(on?.signal?.restart_at ?? pb.on.signal?.restart_at) && (
          <li>
            News of relevance {on?.signal?.relevance_at_least ?? pb.on.signal?.relevance_at_least ?? 1} or more brings the people back to “{on?.signal?.restart_at ?? pb.on.signal?.restart_at}”.
          </li>
        )}
      </ul>
    </div>
  );
}

/** VariantTable: the replies per A/B variant of a playbook's email steps. */
export function VariantTable({ stats }: { stats: readonly VariantStat[] }) {
  if (stats.length === 0) {
    return null;
  }
  return (
    <table className="sales-table sales-pb-variants" data-fb="playbooks.variants">
      <caption>
        Replies per variant
        <HelpTip id="sequences.playbook.variants" />
      </caption>
      <thead>
        <tr>
          <th scope="col">Step</th>
          <th scope="col">Variant</th>
          <th scope="col">Sent</th>
          <th scope="col">Replied</th>
          <th scope="col">Reply rate</th>
        </tr>
      </thead>
      <tbody>
        {stats.map((v) => (
          <tr key={`${v.step}-${v.variant}`}>
            <td>{v.step}</td>
            <td>{v.variant}</td>
            <td>{v.sent}</td>
            <td>{v.replied}</td>
            <td>{Math.round(v.rate * 100)}%</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** PlaybookPreview: the steps the server read, as a numbered flow. */
export function PlaybookPreview({ pb }: { pb: Playbook }) {
  if (isGraph(pb)) {
    return <GraphFlow pb={pb} />;
  }
  return (
    <div className="sales-pb-preview" data-fb="playbooks.preview">
      <HelpTip id="sequences.playbook.preview" />
      <p className="sales-muted">
        {pb.applies_to.manual ? "Started by hand only" : `Enrols every ${pb.applies_to.segment ? `${segmentLabel(pb.applies_to.segment)} ` : ""}company${pb.applies_to.tier ? ` of tier ${pb.applies_to.tier}` : ""} on its own`}
        {pb.roles.length > 0 && <> · works through {pb.roles.map((r) => r.replace("_", " ")).join(", then ")}, then the rest by seniority</>}
      </p>
      <ol className="sales-pb-steps">
        {pb.steps.map((s) => (
          <li key={s.id} data-kind={stepKind(s)}>
            <span className="sales-pb-id">{s.id}</span>
            <span>{stepWords(s)}</span>
            {s.when && <div className="sales-muted">when {conditionWords(s.when)}</div>}
            {s.unless && <div className="sales-muted">skipped when {conditionWords(s.unless)}</div>}
          </li>
        ))}
      </ol>
      <ul className="sales-pb-on">
        {pb.on.replied && <li>A reply {pb.on.replied.stop === false ? "is logged and the steps go on" : "stops the sequence"}.</li>}
        {pb.on.meeting && <li>A meeting {pb.on.meeting.stop === false ? "is logged" : "stops it and offers the hand-over"}.</li>}
        {pb.on.signal?.restart_at && (
          <li>
            News of relevance {pb.on.signal.relevance_at_least ?? 1} or more restarts it at “{pb.on.signal.restart_at}”.
          </li>
        )}
      </ul>
    </div>
  );
}

function PlaybookEditor({ id, isNew, graph, onSaved }: { id: string; isNew: boolean; graph?: boolean; onSaved: (id: string) => void }) {
  const { state, canWrite, run, toast } = useSales();
  const [newId, setNewId] = useState("");
  const [yaml, setYaml] = useState(isNew ? (graph ? NEW_GRAPH : NEW_PLAYBOOK) : "");
  const [check, setCheck] = useState<PlaybookCheck | null>(null);
  const loaded = useRef("");
  useEffect(() => {
    if (isNew || loaded.current === id) {
      return;
    }
    loaded.current = id;
    void salesApi.playbook(id).then((p) => {
      setYaml(p.yaml);
      setCheck(p);
    });
  }, [id, isNew]);
  useEffect(() => {
    if (!yaml) {
      return;
    }
    const t = window.setTimeout(() => {
      void salesApi
        .checkPlaybook(isNew ? newId || "new" : id, yaml)
        .then(setCheck)
        .catch(() => undefined);
    }, 350);
    return () => window.clearTimeout(t);
  }, [yaml, id, isNew, newId]);
  const target = isNew ? newId.trim() : id;
  const save = async () => {
    const r = await run(() => salesApi.savePlaybook(target, yaml));
    if (r.ok) {
      toast({ text: `Playbook saved · ${r.value.name}` });
      onSaved(target);
    }
  };
  return (
    <div className="sales-pb-editor">
      <div className="sales-pb-source">
        {isNew && (
          <Field label="Id (letters, digits, dashes)" wide>
            <input value={newId} onChange={(e) => setNewId(e.target.value.toLowerCase())} placeholder="integrators-demo" data-autofocus />
          </Field>
        )}
        <label className="sales-field sales-field-wide">
          <span className="sales-field-label">
            playbooks/{target || "…"}.yaml
            <HelpTip id="sequences.playbook.yaml" />
          </span>
          <textarea
            className="sales-mono sales-pb-yaml"
            spellCheck={false}
            rows={24}
            value={yaml}
            readOnly={!canWrite}
            onChange={(e) => setYaml(e.target.value)}
            data-fb="playbooks.yaml"
          />
        </label>
        {check?.problems && check.problems.length > 1 ? (
          <ul className="sales-pb-problem" role="alert">
            {check.problems.map((p, i) => (
              <li key={i}>{p.line ? `line ${p.line}: ${p.message}` : p.message}</li>
            ))}
          </ul>
        ) : check?.problem ? (
          <p className="sales-pb-problem" role="alert">
            {check.problem}
          </p>
        ) : (
          check && <p className="sales-pb-ok">The playbook is sound.</p>
        )}
        {canWrite && (
          <div className="sales-form-actions">
            <AsyncButton className="btn btn-primary" onClick={save} disabled={!!check?.problem || !target}>
              Save playbook
            </AsyncButton>
          </div>
        )}
      </div>
      {check?.playbook && (
        <div>
          <PlaybookPreview pb={check.playbook} />
          <VariantTable stats={(state.variants ?? []).filter((v) => v.playbook === target)} />
          {!isNew && <StepTable stats={(state.step_stats ?? []).filter((v) => v.playbook === target)} />}
          {!isNew && state.playbooks.some((p) => p.id === target) && <EnrolPanel pb={state.playbooks.find((p) => p.id === target)!} />}
        </div>
      )}
    </div>
  );
}

function PlaybooksPart() {
  const { state, route, setQuery, canWrite, run } = useSales();
  const sel = route.query.pb ?? state.playbooks[0]?.id ?? "";
  const isNew = sel === "+new" || sel === "+graph";
  return (
    <section className="sales-section sales-split" data-fb="playbooks">
      <nav className="sales-split-list" aria-label="Playbooks">
        <HelpTip id="sequences.playbooks" />
        <ul>
          {state.playbooks.map((p) => (
            <li key={p.id}>
              <button type="button" className={p.id === sel ? "sales-split-on" : undefined} aria-current={p.id === sel || undefined} onClick={() => setQuery({ pb: p.id })}>
                <span className="sales-strong">{p.name}</span>
                <span className="sales-muted">
                  {p.steps.length} steps · {state.sequences.filter((q) => q.playbook === p.id && q.status === "active").length} running
                </span>
              </button>
            </li>
          ))}
        </ul>
        {canWrite && (
          <button type="button" className="btn sales-btn-sm" onClick={() => setQuery({ pb: "+new" })}>
            New playbook
          </button>
        )}
        {canWrite && (
          <button type="button" className="btn sales-btn-sm" onClick={() => setQuery({ pb: "+graph" })}>
            New multithread playbook
          </button>
        )}
        {canWrite && sel && !isNew && (
          <ConfirmButton className="btn sales-btn-sm" label="Delete this playbook" confirmLabel="Delete?" onConfirm={() => run(() => salesApi.deletePlaybook(sel)).then(() => setQuery({ pb: "" }))} />
        )}
      </nav>
      {sel ? <PlaybookEditor key={sel} id={sel} isNew={isNew} graph={sel === "+graph"} onSaved={(id) => setQuery({ pb: id })} /> : <Empty>No playbook yet.</Empty>}
    </section>
  );
}

const PLACEHOLDERS = ["first_name", "name", "title", "company", "domain", "sender_name", "personal"];

function TemplateEditor({ tpl, isNew, onSaved }: { tpl?: Template; isNew: boolean; onSaved: (id: string) => void }) {
  const { canWrite, run, toast, state } = useSales();
  const [id, setId] = useState(tpl?.id ?? "");
  const [subject, setSubject] = useState(tpl?.subject ?? "");
  const [body, setBody] = useState(tpl?.body ?? "Hi {{first_name}},\n\n{{personal}}\n\nBest,\n{{sender_name}}\n");
  const changed = !tpl || subject !== tpl.subject || body.trim() !== tpl.body.trim();
  const save = async () => {
    const r = await run(() => salesApi.saveTemplate(id.trim(), { subject, body }));
    if (r.ok) {
      toast({ text: r.value.approved_by ? "Template saved" : "Template saved; it needs approval before an auto step uses it" });
      onSaved(id.trim());
    }
  };
  return (
    <div className="sales-form sales-tpl-editor" data-fb="templates.editor">
      {isNew && (
        <Field label="Id (letters, digits, dashes)" wide>
          <input value={id} onChange={(e) => setId(e.target.value.toLowerCase())} placeholder="intro" />
        </Field>
      )}
      <Field label="Subject" wide>
        <input value={subject} readOnly={!canWrite} onChange={(e) => setSubject(e.target.value)} />
      </Field>
      <Field label="Body" wide>
        <textarea rows={12} value={body} readOnly={!canWrite} onChange={(e) => setBody(e.target.value)} />
      </Field>
      {templateOptOutMissing(body, state.settings.campaigns?.sequence_footer) && (
        <p className="sales-field-wide ui-warning-text" role="status">
          The sequence footer is off in the sending settings, so this email goes without a way to stop it. Add a line such as “Reply ‘unsubscribe’ and we will not write again”, or {"{{unsubscribe_url}}"}.
        </p>
      )}
      <p className="sales-muted sales-field-wide">
        Placeholders: {PLACEHOLDERS.map((p) => `{{${p}}}`).join(", ")}. The {"{{personal}}"} line holds the paragraph written for each person, and is dropped when there is none.
        <HelpTip id="sequences.template.placeholders" />
      </p>
      <div className="sales-form-actions sales-field-wide">
        <HelpTip id="sequences.template.approval" />
        {tpl?.approved_by && !changed ? (
          <span className="sales-tpl-approved">
            Approved by {tpl.approved_by} on {tpl.approved_at}
          </span>
        ) : (
          tpl && <span className="sales-muted">Not approved{changed ? " (changes not saved)" : ""}</span>
        )}
        {canWrite && (
          <AsyncButton className="btn" onClick={save} disabled={!changed || !id.trim()}>
            Save template
          </AsyncButton>
        )}
        {canWrite && tpl && !tpl.approved_by && !changed && (
          <AsyncButton className="btn btn-primary" onClick={() => run(() => salesApi.approveTemplate(tpl.id))}>
            Approve this text
          </AsyncButton>
        )}
      </div>
    </div>
  );
}

function TemplatesPart() {
  const { state, route, setQuery, canWrite } = useSales();
  const sel = route.query.tpl ?? state.templates[0]?.id ?? "";
  const isNew = sel === "+new";
  const tpl = state.templates.find((t) => t.id === sel);
  return (
    <section className="sales-section sales-split" data-fb="templates">
      <nav className="sales-split-list" aria-label="Templates">
        <HelpTip id="sequences.templates" />
        <ul>
          {state.templates.map((t) => (
            <li key={t.id}>
              <button type="button" className={t.id === sel ? "sales-split-on" : undefined} aria-current={t.id === sel || undefined} onClick={() => setQuery({ tpl: t.id })}>
                <span className="sales-strong">{t.id}</span>
                <span className="sales-muted">{t.approved_by ? "approved" : "not approved"}</span>
              </button>
            </li>
          ))}
        </ul>
        {canWrite && (
          <button type="button" className="btn sales-btn-sm" onClick={() => setQuery({ tpl: "+new" })}>
            New template
          </button>
        )}
      </nav>
      {isNew || tpl ? (
        <TemplateEditor key={sel + (tpl?.approved_at ?? "")} tpl={tpl} isNew={isNew} onSaved={(id) => setQuery({ tpl: id })} />
      ) : (
        <Empty>No template yet.</Empty>
      )}
    </section>
  );
}

function PlanPart() {
  const { companies, people } = useSales();
  const [plan, setPlan] = useState<PlanItem[] | null>(null);
  useEffect(() => {
    void salesApi.plan(7).then(setPlan).catch(() => setPlan([]));
  }, []);
  const days = useMemo(() => {
    const m = new Map<string, PlanItem[]>();
    for (const p of plan ?? []) {
      m.set(p.date, [...(m.get(p.date) ?? []), p]);
    }
    return [...m.entries()];
  }, [plan]);
  if (!plan) {
    return <p className="sales-muted">Reading the plan…</p>;
  }
  return (
    <section className="sales-section" data-fb="sequences.plan">
      <p className="sales-muted">
        If nobody answers and every draft is approved the day it is made, the sequences will do this in the next seven days.
        <HelpTip id="sequences.plan" />
      </p>
      {days.length === 0 && <Empty>Nothing is planned.</Empty>}
      {days.map(([day, items]) => (
        <div key={day} className="sales-plan-day">
          <h3 className="sales-h3">{day}</h3>
          <ul>
            {items.map((it, i) => (
              <li key={i} data-kind={it.kind}>
                <span className="sales-plan-kind">{planKindLabel(it.kind)}</span>
                <span className="sales-strong">{companies.get(it.company_id)?.name}</span>
                {it.person_id && people.get(it.person_id) && it.kind !== "email" && <span className="sales-muted"> · {people.get(it.person_id)?.name}</span>}
                <span> — {it.text}</span>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}

export function SequencesScreen() {
  const { route, setQuery } = useSales();
  const part = (PARTS.find((p) => p.value === route.query.part)?.value ?? "sequences") as Part;
  return (
    <div className="sales-page sales-sequences">
      <div className="sales-filters" data-fb="sequences.parts">
        <HelpTip id="nav.sequences" className="help-screen" />
        <Segmented label="Part" value={part} options={PARTS} onChange={(v) => setQuery({ part: v === "sequences" ? "" : v, pb: "", tpl: "" })} />
      </div>
      {part === "sequences" && <SequencesPart />}
      {part === "replies" && <RepliesPart />}
      {part === "playbooks" && <PlaybooksPart />}
      {part === "templates" && <TemplatesPart />}
      {part === "plan" && <PlanPart />}
    </div>
  );
}
