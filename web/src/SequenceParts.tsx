// The sequence of a company as the side panel and the dossier show it:
// where it stands, what it waits for, the decisions with their reasons,
// and the buttons to start, pause, resume or switch it. And the
// enrichment of a company from the connected enrichers.

import { useState } from "react";

import { salesApi } from "./api";
import { AsyncButton, Dialog, Field } from "./components";
import { useSales } from "./context";
import { HelpTip } from "./HelpTip";
import { eventLabel, personStatusLabel, sequenceStatusLabel, stopWords } from "./sequence";
import type { Company, SequenceView } from "./types";

/** SequencePositions: where each person of a graph sequence stands, what they wait for, and their task's text. */
export function SequencePositions({ seq }: { seq: SequenceView }) {
  const { openPanel } = useSales();
  const pos = seq.positions ?? [];
  if (pos.length === 0) {
    return null;
  }
  return (
    <div className="sales-seq-positions-wrap">
    <HelpTip id="sequences.positions" />
    <ol className="sales-seq-positions" data-fb="sequences.positions">
      {pos.map((p) => (
        <li key={p.person_id} data-status={p.status}>
          <button type="button" className="sales-linklike sales-strong" onClick={() => openPanel("person", p.person_id)}>
            {p.name}
          </button>
          {p.role && <span className="sales-muted"> · {p.role.replace("_", " ")}</span>}
          <span className="sales-seq-pstatus" data-status={p.status}>
            {personStatusLabel(p.status)}
          </span>
          {p.status === "active" && p.step_label && <span className="sales-seq-pstep">{p.step_label}</span>}
          {(p.waiting || p.reason) && <div className="sales-seq-reason">{p.waiting || p.reason}</div>}
          {p.task?.text && <blockquote className="sales-seq-task-text">{p.task.text}</blockquote>}
        </li>
      ))}
    </ol>
    </div>
  );
}

export function SequenceHistory({ seq, limit }: { seq: SequenceView; limit?: number }) {
  const { people } = useSales();
  const items = [...seq.history].reverse().slice(0, limit ?? seq.history.length);
  if (items.length === 0) {
    return <p className="sales-muted">No decisions yet.</p>;
  }
  return (
    <ol className="sales-seq-history">
      {items.map((e, i) => (
        <li key={i} data-kind={e.kind}>
          <span className="sales-seq-at">{e.at}</span>
          <span className="sales-strong">{eventLabel(e.kind)}</span>
          {e.person_id && people.get(e.person_id) && <span className="sales-muted"> · {people.get(e.person_id)?.name}</span>}
          {e.reason && <div className="sales-seq-reason">{e.reason}</div>}
        </li>
      ))}
    </ol>
  );
}

export function SwitchDialog({ seq, onClose }: { seq: SequenceView; onClose: () => void }) {
  const { state, run, toast } = useSales();
  const [personId, setPersonId] = useState("");
  const [reason, setReason] = useState("");
  const live = new Set((seq.positions ?? []).filter((p) => p.status === "active" || p.status === "scheduled").map((p) => p.person_id));
  const people = state.people.filter((p) => p.company_id === seq.company_id && !p.alumni && (seq.graph || p.id !== seq.person_id));
  const save = async () => {
    const r = await run(() => salesApi.sequence(seq.company_id, "switch", { person_id: personId || undefined, reason }));
    if (r.ok) {
      toast({ text: "Switched" });
      onClose();
    }
  };
  return (
    <Dialog
      title="Switch to another person"
      onClose={onClose}
      footer={
        <AsyncButton className="btn btn-primary" onClick={save} disabled={!reason.trim()}>
          Switch
        </AsyncButton>
      }
    >
      <div className="sales-form">
        <Field label="Person" wide>
          <select value={personId} onChange={(e) => setPersonId(e.target.value)} data-autofocus>
            <option value="">{seq.graph ? "The first person in the work, replaced by the next" : "The next by the playbook's roles and seniority"}</option>
            {people.map((p) => (
              <option key={p.id} value={p.id}>
                {seq.graph ? (live.has(p.id) ? "Take out: " : "Bring in: ") : ""}
                {p.name}
                {p.role ? ` · ${p.role.replace("_", " ")}` : ""}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Why (goes on the company's timeline)" wide>
          <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="On leave until January" />
        </Field>
      </div>
    </Dialog>
  );
}

/** The buttons of a sequence: pause or resume, switch. */
export function SequenceButtons({ seq }: { seq: SequenceView }) {
  const { canWrite, run } = useSales();
  const [switching, setSwitching] = useState(false);
  if (!canWrite) {
    return null;
  }
  return (
    <>
      {seq.status === "active" && (
        <AsyncButton className="btn sales-btn-sm" onClick={() => run(() => salesApi.sequence(seq.company_id, "pause", { reason: "paused by hand" }))}>
          Pause
        </AsyncButton>
      )}
      {seq.status === "paused" && (
        <AsyncButton className="btn sales-btn-sm" onClick={() => run(() => salesApi.sequence(seq.company_id, "resume"))}>
          Resume
        </AsyncButton>
      )}
      {(seq.status === "active" || seq.status === "paused") && (
        <button type="button" className="btn sales-btn-sm" onClick={() => setSwitching(true)}>
          Switch person…
        </button>
      )}
      {switching && <SwitchDialog seq={seq} onClose={() => setSwitching(false)} />}
    </>
  );
}

export function StartSequence({ company }: { company: Company }) {
  const { state, canWrite, run, toast } = useSales();
  const [playbook, setPlaybook] = useState(state.playbooks[0]?.id ?? "");
  const chosen = state.playbooks.find((p) => p.id === playbook);
  if (!canWrite || state.playbooks.length === 0) {
    return <p className="sales-muted">Not in a sequence.</p>;
  }
  return (
    <div className="sales-drawer-row">
      <select aria-label="Playbook" value={playbook} onChange={(e) => setPlaybook(e.target.value)}>
        {state.playbooks.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
      <AsyncButton
        className="btn sales-btn-sm"
        onClick={async () => {
          const r = await run(() => salesApi.sequence(company.id, "start", { playbook }));
          if (r.ok) {
            toast({ text: `Sequence started · ${company.name}` });
          }
        }}
      >
        Start a sequence
      </AsyncButton>
      {chosen && (
        <p className="sales-muted sales-seq-stops" id={`seq-stops-${company.id}`}>
          {stopWords(chosen)}
        </p>
      )}
    </div>
  );
}

/** CompanySequence: the panel's section on the company's sequence. */
export function CompanySequence({ company }: { company: Company }) {
  const { state } = useSales();
  const seq = state.sequences.find((q) => q.company_id === company.id);
  if (!seq || seq.status === "done" || seq.status === "stopped") {
    return (
      <>
        {seq && (
          <p className="sales-muted">
            {sequenceStatusLabel(seq.status)}: {seq.status_reason}
          </p>
        )}
        <StartSequence company={company} />
      </>
    );
  }
  return (
    <div className="sales-seq-panel">
      <div className="sales-drawer-row">
        <span className="sales-seq-status" data-status={seq.status}>
          {sequenceStatusLabel(seq.status)}
        </span>
        <span className="sales-strong">{seq.playbook_name}</span>
      </div>
      {!seq.graph && (
        <p>
          {seq.step_label}
          {seq.person_name && <span className="sales-muted"> · with {seq.person_name}</span>}
        </p>
      )}
      {seq.graph ? <SequencePositions seq={seq} /> : seq.waiting && <p className="sales-muted">{seq.waiting}</p>}
      <div className="sales-drawer-row">
        <SequenceButtons seq={seq} />
      </div>
      <SequenceHistory seq={seq} limit={4} />
    </div>
  );
}

/** EnrichButtons: fill the company from each connected enricher. */
export function EnrichButtons({ company }: { company: Company }) {
  const { state, canWrite, run, toast } = useSales();
  if (!canWrite || state.connectors.enrichers.length === 0 || !company.domain) {
    return null;
  }
  return (
    <>
      {state.connectors.enrichers.map((src) => (
        <AsyncButton
          key={src}
          className="btn sales-btn-sm"
          title={`Fills empty fields; ${state.credits.left} of ${state.credits.budget} credits left this month`}
          onClick={async () => {
            const r = await run(() => salesApi.enrichCompany(company.id, src));
            if (r.ok) {
              const filled = r.value.filled;
              toast({ text: filled.length ? `Filled from ${src}: ${filled.join(", ")}` : `Nothing new from ${src}` });
            }
          }}
        >
          Enrich from {src === "apollo" ? "Apollo" : src === "clay" ? "Clay" : src}
        </AsyncButton>
      ))}
    </>
  );
}
