// The small dialogs of the Deals screens, each asked for with a promise:
// the lost reason (from the managed list, with a note), the final amount on
// a win, the pipeline and stage of a converted lead or a bulk move, the
// owner, and a new deal. useDialogs renders the one that is open.

import { useCallback, useMemo, useRef, useState, type ReactNode } from "react";

import { Modal } from "../ui/Overlay";
import { MoneyInput } from "../ui/MoneyInput";
import { Select } from "../ui/Select";
import type { Money, Option } from "../ui/types";
import type { CrmPipeline } from "./api";
import { isOpenStage, livePipelines } from "./deals";

export interface LostAnswer {
  reason: string;
  note: string;
}

export interface PlaceAnswer {
  pipelineId: string;
  stageId: string;
}

export interface NewDealAnswer {
  title: string;
  companyId: string | null;
  lead: boolean;
  pipelineId: string;
  stageId: string;
  amount: Money;
}

type Ask =
  | {
      kind: "lost";
      title: string;
      reasons: string[];
      resolve: (a: LostAnswer | null) => void;
    }
  | {
      kind: "won";
      title: string;
      currency: string;
      resolve: (a: Money | null) => void;
    }
  | {
      kind: "place";
      title: string;
      action: string;
      pipelines: CrmPipeline[];
      initial?: string;
      allStages: boolean;
      resolve: (a: PlaceAnswer | null) => void;
    }
  | {
      kind: "owner";
      title: string;
      owners: string[];
      resolve: (a: string | null) => void;
    }
  | {
      kind: "new";
      pipelines: CrmPipeline[];
      companies: Option[];
      pipelineId?: string;
      currency: string;
      resolve: (a: NewDealAnswer | null) => void;
    };

type Spec<K extends Ask["kind"]> = Omit<Extract<Ask, { kind: K }>, "resolve" | "kind">;

export interface Dialogs {
  lost: (s: Spec<"lost">) => Promise<LostAnswer | null>;
  won: (s: Spec<"won">) => Promise<Money | null>;
  place: (s: Spec<"place">) => Promise<PlaceAnswer | null>;
  owner: (s: Spec<"owner">) => Promise<string | null>;
  newDeal: (s: Spec<"new">) => Promise<NewDealAnswer | null>;
  node: ReactNode;
}

export function useDialogs(): Dialogs {
  const [ask, setAsk] = useState<Ask | null>(null);
  const done = useCallback(<T,>(resolve: (a: T | null) => void, a: T | null) => {
    setAsk(null);
    resolve(a);
  }, []);
  const api = useMemo(
    () => ({
      lost: (s: Spec<"lost">) => new Promise<LostAnswer | null>((resolve) => setAsk({ kind: "lost", ...s, resolve })),
      won: (s: Spec<"won">) => new Promise<Money | null>((resolve) => setAsk({ kind: "won", ...s, resolve })),
      place: (s: Spec<"place">) => new Promise<PlaceAnswer | null>((resolve) => setAsk({ kind: "place", ...s, resolve })),
      owner: (s: Spec<"owner">) => new Promise<string | null>((resolve) => setAsk({ kind: "owner", ...s, resolve })),
      newDeal: (s: Spec<"new">) => new Promise<NewDealAnswer | null>((resolve) => setAsk({ kind: "new", ...s, resolve })),
    }),
    [],
  );
  let node: ReactNode = null;
  if (ask?.kind === "lost") {
    node = <LostDialog title={ask.title} reasons={ask.reasons} onDone={(a) => done(ask.resolve, a)} />;
  } else if (ask?.kind === "won") {
    node = <WonDialog title={ask.title} currency={ask.currency} onDone={(a) => done(ask.resolve, a)} />;
  } else if (ask?.kind === "place") {
    node = <PlaceDialog {...ask} onDone={(a) => done(ask.resolve, a)} />;
  } else if (ask?.kind === "owner") {
    node = <OwnerDialog title={ask.title} owners={ask.owners} onDone={(a) => done(ask.resolve, a)} />;
  } else if (ask?.kind === "new") {
    node = <NewDealDialog {...ask} onDone={(a) => done(ask.resolve, a)} />;
  }
  return { ...api, node };
}

function Foot({ onCancel, onOk, ok, disabled }: { onCancel: () => void; onOk: () => void; ok: string; disabled?: boolean }) {
  return (
    <>
      <button type="button" className="ui-btn ui-btn-ghost" onClick={onCancel}>
        Cancel
      </button>
      <button type="button" className="ui-btn ui-btn-primary" disabled={disabled} onClick={onOk}>
        {ok}
      </button>
    </>
  );
}

/** LostDialog: the reason from the managed list (a list of radio buttons,
 *  typed into to filter) and an optional note. */
export function LostDialog({ title, reasons, onDone }: { title: string; reasons: string[]; onDone: (a: LostAnswer | null) => void }) {
  const [reason, setReason] = useState("");
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const submit = () => {
    if (!reason) {
      setError("Choose why the deal was lost.");
      return;
    }
    onDone({ reason, note: note.trim() });
  };
  return (
    <Modal open onClose={() => onDone(null)} title={`Mark lost: ${title}`} width={440} footer={<Foot onCancel={() => onDone(null)} onOk={submit} ok="Mark lost" />}>
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <fieldset className={`crm-radios${reasons.length > 6 ? " crm-radios-grid" : ""}`}>
          <legend>Reason</legend>
          {reasons.length === 0 && <p className="ui-faint">The list of lost reasons is empty. An admin fills it in Settings.</p>}
          {reasons.map((r, i) => (
            <label key={r} className="crm-radio">
              <input type="radio" name="lost-reason" value={r} checked={reason === r} data-autofocus={i === 0 ? "" : undefined} onChange={() => setReason(r)} />
              {r}
            </label>
          ))}
        </fieldset>
        <label className="crm-field">
          <span>Note</span>
          <textarea className="ui-input" rows={3} value={note} onChange={(e) => setNote(e.target.value)} placeholder="What happened, in a sentence" />
        </label>
        {error && (
          <span className="ui-field-error" role="alert">
            {error}
          </span>
        )}
      </form>
    </Modal>
  );
}

/** WonDialog: a deal won without an amount asks for the final amount. */
export function WonDialog({ title, currency, onDone }: { title: string; currency: string; onDone: (a: Money | null) => void }) {
  const [m, setM] = useState<Money>({ amount: null, currency });
  return (
    <Modal open onClose={() => onDone(null)} title={`Won: ${title}`} width={400} footer={<Foot onCancel={() => onDone(null)} onOk={() => onDone(m)} ok="Mark won" />}>
      <p>The deal has no amount yet. Enter the final amount, or leave it empty to keep none.</p>
      <MoneyInput label="Final amount" value={m} onChange={setM} autoFocus />
    </Modal>
  );
}

function stageOptionsOf(p: CrmPipeline | undefined, all: boolean): Option[] {
  return (p?.stages ?? [])
    .filter((s) => all || isOpenStage(s))
    .map((s) => ({
      value: s.id,
      label: s.name,
      color: s.kind === "won" ? "green" : s.kind === "lost" ? "red" : "blue",
    }));
}

/** PlaceDialog: a pipeline and one of its stages. */
export function PlaceDialog({
  title,
  action,
  pipelines,
  initial,
  allStages,
  onDone,
}: {
  title: string;
  action: string;
  pipelines: CrmPipeline[];
  initial?: string;
  allStages: boolean;
  onDone: (a: PlaceAnswer | null) => void;
}) {
  const ps = livePipelines(pipelines);
  const [pid, setPid] = useState(initial && ps.some((p) => p.id === initial) ? initial : (ps[0]?.id ?? ""));
  const p = ps.find((x) => x.id === pid);
  const first = stageOptionsOf(p, false)[0]?.value ?? "";
  const [sid, setSid] = useState(first);
  const stage = stageOptionsOf(p, allStages).some((o) => o.value === sid) ? sid : first;
  return (
    <Modal
      open
      onClose={() => onDone(null)}
      title={title}
      width={420}
      footer={<Foot onCancel={() => onDone(null)} onOk={() => onDone({ pipelineId: pid, stageId: stage })} ok={action} disabled={!pid || !stage} />}
    >
      <div className="crm-form">
        <div className="crm-field">
          <span>Pipeline</span>
          <Select
            label="Pipeline"
            options={ps.map((x) => ({
              value: x.id,
              label: x.name,
              color: "blue",
            }))}
            value={pid}
            onChange={(v) => v && setPid(v)}
          />
        </div>
        <div className="crm-field">
          <span>Stage</span>
          <Select label="Stage" options={stageOptionsOf(p, allStages)} value={stage} onChange={(v) => v && setSid(v)} />
        </div>
      </div>
    </Modal>
  );
}

export function OwnerDialog({ title, owners, onDone }: { title: string; owners: string[]; onDone: (a: string | null) => void }) {
  const [o, setO] = useState(owners[0] ?? "");
  const [typed, setTyped] = useState("");
  const value = typed.trim() || o;
  return (
    <Modal open onClose={() => onDone(null)} title={title} width={400} footer={<Foot onCancel={() => onDone(null)} onOk={() => onDone(value)} ok="Change owner" disabled={!value} />}>
      <div className="crm-form">
        <div className="crm-field">
          <span>Owner</span>
          <Select label="Owner" options={owners.map((x) => ({ value: x, label: x, color: "gray" }))} value={typed ? null : o} onChange={(v) => v && (setO(v), setTyped(""))} />
        </div>
        <label className="crm-field">
          <span>Or another login</span>
          <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} placeholder="login" />
        </label>
      </div>
    </Modal>
  );
}

/** NewDealDialog: a deal with its title, company, place (or a lead) and
 *  amount; the record opens after it is created. */
export function NewDealDialog({
  pipelines,
  companies,
  pipelineId,
  currency,
  onDone,
}: {
  pipelines: CrmPipeline[];
  companies: Option[];
  pipelineId?: string;
  currency: string;
  onDone: (a: NewDealAnswer | null) => void;
}) {
  const ps = livePipelines(pipelines);
  const [title, setTitle] = useState("");
  const [companyId, setCompanyId] = useState<string | null>(null);
  const [lead, setLead] = useState(false);
  const [pid, setPid] = useState(pipelineId && ps.some((p) => p.id === pipelineId) ? pipelineId : (ps[0]?.id ?? ""));
  const p = ps.find((x) => x.id === pid);
  const [sid, setSid] = useState("");
  const stages = stageOptionsOf(p, false);
  const stage = stages.some((o) => o.value === sid) ? sid : (stages[0]?.value ?? "");
  const [amount, setAmount] = useState<Money>({ amount: null, currency });
  const [error, setError] = useState<string | null>(null);
  const titleRef = useRef<HTMLInputElement>(null);
  const submit = () => {
    if (!title.trim()) {
      setError("A deal needs a title.");
      titleRef.current?.focus();
      return;
    }
    if (!companyId) {
      setError("Choose the company the deal is with.");
      return;
    }
    onDone({
      title: title.trim(),
      companyId,
      lead,
      pipelineId: pid,
      stageId: stage,
      amount,
    });
  };
  return (
    <Modal open onClose={() => onDone(null)} title="New deal" width={480} footer={<Foot onCancel={() => onDone(null)} onOk={submit} ok="Create deal" />}>
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <label className="crm-field">
          <span>Title</span>
          <input ref={titleRef} className="ui-input" data-autofocus="" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Acme — Cozystack PoC" />
        </label>
        <div className="crm-field">
          <span>Company</span>
          <Select label="Company" options={companies} value={companyId} onChange={setCompanyId} placeholder="Search companies…" />
        </div>
        <label className="crm-check">
          <input type="checkbox" checked={lead} onChange={(e) => setLead(e.target.checked)} />A lead, not qualified yet (outside the pipelines)
        </label>
        {!lead && (
          <>
            <div className="crm-field">
              <span>Pipeline</span>
              <Select
                label="Pipeline"
                options={ps.map((x) => ({
                  value: x.id,
                  label: x.name,
                  color: "blue",
                }))}
                value={pid}
                onChange={(v) => v && setPid(v)}
              />
            </div>
            <div className="crm-field">
              <span>Stage</span>
              <Select label="Stage" options={stages} value={stage} onChange={(v) => v && setSid(v)} />
            </div>
          </>
        )}
        <div className="crm-field">
          <span>Amount</span>
          <MoneyInput label="Amount" value={amount} onChange={setAmount} />
        </div>
        {error && (
          <span className="ui-field-error" role="alert">
            {error}
          </span>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
