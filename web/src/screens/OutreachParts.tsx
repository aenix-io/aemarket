// The Outreach section's daily views next to the sequences: the replies
// inbox, how each playbook step did, and enrolling a CRM list in a
// playbook. The rules are the server's (pkg/sales/sequence_report.go,
// internal/service/sequence_enrol.go); these only draw them.

import { useMemo, useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Empty, Field, Segmented } from "../components";
import { useSales } from "../context";
import { SEGMENTS, segmentLabel } from "../kinds";
import { crmHref } from "../routes";
import type { Answer, EnrolResult, Playbook, StepStat } from "../types";
import { Select } from "../ui";

export const ANSWER_LABELS: Record<Answer["kind"], string> = {
  reply: "Replied",
  negative: "Not interested",
  out_of_office: "Out of office",
  bounce: "Bounced",
  logged: "Replied (logged by hand)",
};

/** answerNeedsUs: the answers a person waits on us for. */
export function answerNeedsUs(a: Answer): boolean {
  return a.kind === "reply" || a.kind === "logged";
}

/** filterAnswers: the inbox's filter, "answer" keeps those to answer. */
export function filterAnswers(answers: readonly Answer[], which: "answer" | "all"): Answer[] {
  return answers.filter((a) => which === "all" || answerNeedsUs(a));
}

export function RepliesPart() {
  const { state, companies, people, openPanel, navigate } = useSales();
  const [which, setWhich] = useState<"answer" | "all">("answer");
  const all = state.answers ?? [];
  const shown = useMemo(() => filterAnswers(all, which), [all, which]);
  const names = useMemo(() => new Map(state.playbooks.map((p) => [p.id, p.name])), [state.playbooks]);
  return (
    <section className="sales-section" data-fb="sequences.replies">
      <div className="sales-filters">
        <Segmented
          label="Which answers"
          value={which}
          options={[
            { value: "answer", label: `To answer · ${filterAnswers(all, "answer").length}` },
            { value: "all", label: `All · ${all.length}` },
          ]}
          onChange={setWhich}
        />
        <span className="sales-muted">
          Each reply stops the company&apos;s sequence and puts a task to answer it into the CRM. The last 90 days are shown.
        </span>
      </div>
      {shown.length === 0 ? (
        <Empty>{all.length === 0 ? "No answers to the sequences yet." : "Nobody waits for an answer."}</Empty>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-answers">
            <thead>
              <tr>
                <th scope="col">Day</th>
                <th scope="col">Person</th>
                <th scope="col">Company</th>
                <th scope="col">Answer</th>
                <th scope="col">Sequence</th>
                <th scope="col">
                  <span className="ui-visually-hidden">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((a) => {
                const company = companies.get(a.company_id);
                const handed = !!company?.pipedrive;
                return (
                  <tr key={a.draft_id ?? a.touch_id ?? `${a.at}-${a.person_id}`} data-kind={a.kind}>
                    <td style={{ whiteSpace: "nowrap" }}>{a.at}</td>
                    <th scope="row">
                      <button type="button" className="sales-linklike sales-strong" onClick={() => openPanel("person", a.person_id)}>
                        {people.get(a.person_id)?.name ?? a.person_id}
                      </button>
                    </th>
                    <td>
                      <button type="button" className="sales-linklike" onClick={() => openPanel("company", a.company_id)}>
                        {company?.name ?? a.company_id}
                      </button>
                    </td>
                    <td>
                      <span className="sales-answer-kind" data-kind={a.kind}>
                        {ANSWER_LABELS[a.kind] ?? a.kind}
                      </span>
                      {a.text && <div className="sales-muted">{a.text}</div>}
                    </td>
                    <td>
                      {names.get(a.playbook) ?? a.playbook}
                      {a.step && <span className="sales-muted"> · {a.step}</span>}
                    </td>
                    <td className="sales-seq-actions">
                      {answerNeedsUs(a) && (
                        <button type="button" className="btn sales-btn-sm" onClick={() => navigate(`${crmHref("tasks")}?q=${encodeURIComponent(people.get(a.person_id)?.name ?? "")}`)}>
                          The task in CRM
                        </button>
                      )}
                      {answerNeedsUs(a) && !handed && (
                        <button type="button" className="btn sales-btn-sm" onClick={() => openPanel("company", a.company_id)}>
                          Create deal…
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

const pct = (n: number, of: number) => (of > 0 ? `${Math.round((n / of) * 100)}%` : "—");

/** StepTable: how each step of a playbook did, in the playbook's order. */
export function StepTable({ stats }: { stats: readonly StepStat[] }) {
  if (stats.length === 0 || stats.every((s) => s.reached === 0 && s.sent === 0)) {
    return <p className="sales-muted">No company has run this playbook yet, so there is nothing to count per step.</p>;
  }
  return (
    <div className="sales-table-wrap">
      <table className="sales-table sales-pb-steps-stats" data-fb="playbooks.steps">
        <caption>How each step did</caption>
        <thead>
          <tr>
            <th scope="col">Step</th>
            <th scope="col">People reached</th>
            <th scope="col">Emails sent</th>
            <th scope="col">Replied</th>
            <th scope="col">Not interested</th>
            <th scope="col">Bounced</th>
            <th scope="col">Reply rate</th>
          </tr>
        </thead>
        <tbody>
          {stats.map((s) => (
            <tr key={s.step}>
              <th scope="row">{s.step}</th>
              <td>{s.reached}</td>
              <td>{s.sent || "—"}</td>
              <td>{s.sent ? s.replied : "—"}</td>
              <td>{s.sent ? s.negative : "—"}</td>
              <td>{s.sent ? s.bounced : "—"}</td>
              <td>{pct(s.replied, s.sent)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** enrolFilter: the CRM list's query for the chosen segment, tier, tag and
 *  words; empty values are left out. */
export function enrolFilter(segment: string, tier: string, tag: string, q: string): Record<string, string> {
  const f: Record<string, string> = {};
  if (segment) f.segment = segment;
  if (tier) f.tier = tier;
  if (tag.trim()) f.tag = tag.trim();
  if (q.trim()) f.q = q.trim();
  return f;
}

/** EnrolPanel: start a playbook at a CRM list of companies at once: the
 *  list is chosen by segment, tier, tag and words, checked first. */
export function EnrolPanel({ pb }: { pb: Playbook }) {
  const { canWrite, run, toast } = useSales();
  const [segment, setSegment] = useState<string>(pb.applies_to.segment ?? "dream100");
  const [tier, setTier] = useState(pb.applies_to.tier ? String(pb.applies_to.tier) : "");
  const [tag, setTag] = useState("");
  const [q, setQ] = useState("");
  const [check, setCheck] = useState<EnrolResult | null>(null);
  if (!canWrite) {
    return null;
  }
  const filter = enrolFilter(segment, tier, tag, q);
  const reset = () => setCheck(null);
  return (
    <div className="sales-enrol" data-fb="playbooks.enrol">
      <h3 className="sales-h3">Enrol a list of companies</h3>
      <div className="sales-enrol-grid">
        <Field label="Segment">
          <Select
            label="Segment"
            options={[{ value: "", label: "Every segment" }, ...SEGMENTS.map((s) => ({ value: s, label: segmentLabel(s) }))]}
            value={segment}
            onChange={(v) => (setSegment(v ?? ""), reset())}
          />
        </Field>
        <Field label="Tier">
          <Select
            label="Tier"
            options={[
              { value: "", label: "Any tier" },
              { value: "1", label: "Tier 1" },
              { value: "2", label: "Tier 2" },
              { value: "3", label: "Tier 3" },
            ]}
            value={tier}
            onChange={(v) => (setTier(v ?? ""), reset())}
          />
        </Field>
        <Field label="Tag">
          <input className="ui-input" value={tag} onChange={(e) => (setTag(e.target.value), reset())} placeholder="any tag" />
        </Field>
        <Field label="Name or domain contains">
          <input className="ui-input" value={q} onChange={(e) => (setQ(e.target.value), reset())} placeholder="any" />
        </Field>
      </div>
      <div className="sales-form-actions">
        <AsyncButton
          className="btn"
          onClick={async () => {
            const r = await run(() => salesApi.enrol(pb.id, filter, true));
            if (r.ok) {
              setCheck(r.value);
            }
          }}
        >
          Check the list
        </AsyncButton>
        {check && check.started.length > 0 && (
          <AsyncButton
            className="btn btn-primary"
            onClick={async () => {
              const r = await run(() => salesApi.enrol(pb.id, {}, false, check.started.map((c) => c.company_id)));
              if (r.ok) {
                toast({ text: `${r.value.started.length} ${r.value.started.length === 1 ? "company" : "companies"} started on ${pb.name}` });
                setCheck(null);
              }
            }}
          >
            Start {check.started.length} {check.started.length === 1 ? "company" : "companies"}
          </AsyncButton>
        )}
      </div>
      {check && (
        <div className="sales-enrol-check" role="status">
          <p>
            {check.started.length === 0 ? "No company of this list can start now." : `${check.started.length} will start: ${check.started.slice(0, 8).map((c) => c.name).join(", ")}${check.started.length > 8 ? ` and ${check.started.length - 8} more` : ""}.`}
          </p>
          {Object.keys(check.counts).length > 0 && (
            <p className="sales-muted">
              Left out: {Object.entries(check.counts).map(([why, n]) => `${n} ${why}`).join(", ")}.
            </p>
          )}
        </div>
      )}
    </div>
  );
}
