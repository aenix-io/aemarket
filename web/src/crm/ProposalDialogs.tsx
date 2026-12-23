// The two dialogs of talk proposals: bringing deals into a call for papers
// (a dry run first, the tests and duplicates left unticked), and sending
// the form's receipt to the talks that have had none, after a preview.

import { useEffect, useState } from "react";

import { Badge, EmptyState, ErrorState, Icon, Modal, Select, Skeleton, useToast } from "../ui";
import { count, formatDay } from "../ui/format";
import { HelpTip } from "../HelpTip";
import { crmApi } from "./accountsApi";
import { formsApi, type FormView, type ProposalItem, type ReceiptView } from "./formsApi";
import type { Pipeline } from "./types";
import { errorText, useLoad } from "./useLoad";

import "./conferences.css";

export function ImportProposals({ forms, pipelines, onClose, onDone, onPipelines }: { forms: FormView[]; pipelines: Pipeline[]; onClose: () => void; onDone: () => void; onPipelines?: () => void }) {
  const toast = useToast();
  const [formId, setFormId] = useState(forms.find((f) => f.source_pipeline_id)?.id ?? forms[0]?.id ?? "");
  const form = forms.find((f) => f.id === formId);
  const [pipelineId, setPipelineId] = useState(form?.source_pipeline_id ?? pipelines.find((p) => p.kind === "cfp")?.id ?? "");
  const [marked, setMarked] = useState(false);
  const pipeline = pipelines.find((p) => p.id === pipelineId);
  const plan = useLoad(() => (formId && pipelineId ? formsApi.importProposals(formId, { pipeline_id: pipelineId, dry_run: true }) : Promise.resolve(undefined)), [formId, pipelineId]);
  const items = (plan.data?.items ?? []).filter((x) => x.action !== "skip");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  useEffect(() => setPicked(new Set((plan.data?.items ?? []).filter((x) => x.action === "create").map((x) => x.deal_id))), [plan.data]);

  const run = async () => {
    setBusy(true);
    try {
      const r = await formsApi.importProposals(formId, { deal_ids: [...picked] });
      toast.toast({ tone: "success", text: `${count(r.created + r.held, "proposal")} brought in${r.held ? `, ${r.held} of them held for review` : ""}. Nobody was notified.` });
      onDone();
    } catch (e) {
      toast.toast({ tone: "error", text: `The proposals were not brought in: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const mark = async () => {
    try {
      await crmApi.updatePipeline(pipelineId, { kind: "cfp" });
      setMarked(true);
      onPipelines?.();
      toast.toast({ text: `${pipeline?.name} is a call for papers now: its deals no longer count as sales.` });
    } catch (e) {
      toast.toast({ tone: "error", text: `The pipeline was not changed: ${errorText(e)}` });
    }
  };
  const toggle = (id: string) =>
    setPicked((p) => {
      const n = new Set(p);
      if (!n.delete(id)) {
        n.add(id);
      }
      return n;
    });

  return (
    <Modal
      open
      onClose={onClose}
      width={720}
      title="Bring in proposals"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || picked.size === 0} onClick={() => void run()}>
            Bring in {count(picked.size, "proposal")}
          </button>
        </>
      }
    >
      <div className="cf-dialog">
        <p>Each deal becomes a submission of the call for papers, with the answers its fields hold and the day it was created. The deals stay as they are, nothing is changed in Pipedrive, and nobody gets a notification or a mail.</p>
        <div className="fm-row">
          <span className="fm-label">Deals of</span>
          <Select label="Pipeline" value={pipelineId || null} placeholder="Choose the pipeline" options={pipelines.map((p) => ({ value: p.id, label: p.name }))} onChange={(v) => setPipelineId(v ?? "")} />
        </div>
        {forms.length > 1 && (
          <div className="fm-row">
            <span className="fm-label">Into</span>
            <Select label="Call for papers" value={formId || null} options={forms.map((f) => ({ value: f.id, label: f.title }))} onChange={(v) => v && setFormId(v)} />
          </div>
        )}
        {pipeline && pipeline.kind !== "cfp" && !marked && (
          <p className="cf-note" role="status">
            <Icon name="info" size={14} />
            <span>
              The deals of {pipeline.name} still count as sales on the board, in the forecast and in the reports.{" "}
              <button type="button" className="ui-link-btn" onClick={() => void mark()}>
                Mark the pipeline as a call for papers
              </button>
            </span>
          </p>
        )}
        {plan.error && <ErrorState text={`The deals could not be read: ${plan.error.detail}`} code={plan.error.code} onRetry={() => void plan.reload()} />}
        {pipelineId && plan.loading && !plan.error && <Skeleton shape="text" count={5} />}
        {plan.data && !plan.loading && items.length === 0 && (
          <EmptyState icon="check" text={plan.data.skipped ? `All ${count(plan.data.skipped, "deal")} of this pipeline are submissions already.` : "This pipeline holds no deals."} />
        )}
        {plan.data && !plan.loading && items.length > 0 && (
          <>
            <p className="fm-hint">
              {count(items.length, "deal")} to bring in{plan.data.skipped ? `; ${plan.data.skipped} already are submissions` : ""}. What looks like a test or a duplicate is not ticked; when you bring it in, it waits under Forms, Submissions, For review.
            </p>
            <ul className="cf-import" aria-label="The deals">
              {items.map((x) => (
                <ProposalRow key={x.deal_id} x={x} on={picked.has(x.deal_id)} onToggle={() => toggle(x.deal_id)} />
              ))}
            </ul>
          </>
        )}
      </div>
    </Modal>
  );
}

function ProposalRow({ x, on, onToggle }: { x: ProposalItem; on: boolean; onToggle: () => void }) {
  return (
    <li>
      <label>
        <input type="checkbox" checked={on} onChange={onToggle} />
        <span className="cf-import-title">{x.title || "Without a title"}</span>
        {x.at && <span className="fm-muted ui-tnum">{formatDay(x.at.slice(0, 10))}</span>}
        {(x.suspect ?? []).map((s) => (
          <Badge key={s} tone="warning">
            {s}
          </Badge>
        ))}
      </label>
      {(x.missing ?? []).length > 0 && <p className="fm-hint">No answer to: {(x.missing ?? []).join(", ")}.</p>}
      {(x.warnings ?? []).map((w) => (
        <p key={w} className="fm-hint">
          {w}.
        </p>
      ))}
    </li>
  );
}

/** ReceiptDialog previews the forms' mail for the talks chosen and sends it,
 *  or records that it went some other way. A talk whose receipt is in the
 *  CRM's mail already is not ticked for sending. */
export function ReceiptDialog({ talks, onClose, onSent, onUndone }: { talks: { id: string; form_id: string }[]; onClose: () => void; onSent: () => void; onUndone: () => void }) {
  const toast = useToast();
  const ids = new Set(talks.map((t) => t.id));
  const formIds = [...new Set(talks.map((t) => t.form_id))];
  const mails = useLoad<{ form: string; mail: ReceiptView }[]>(
    async () => (await Promise.all(formIds.map(async (form) => (await formsApi.receipts(form)).map((mail) => ({ form, mail }))))).flat().filter((x) => ids.has(x.mail.submission_id)),
    [formIds.join(",")],
  );
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [date, setDate] = useState("");
  const list = mails.data ?? [];
  useEffect(() => setPicked(new Set((mails.data ?? []).filter((x) => !x.mail.already_sent_at).map((x) => x.mail.submission_id))), [mails.data]);
  const chosen = list.filter((x) => picked.has(x.mail.submission_id));
  const ready = chosen.filter((x) => !x.mail.problem);
  const already = list.filter((x) => x.mail.already_sent_at);
  // each runs an operation form by form over a list of mails.
  const each = async (xs: typeof list, fn: (form: string, subs: string[]) => Promise<number>) => {
    let n = 0;
    for (const form of formIds) {
      const subs = xs.filter((x) => x.form === form).map((x) => x.mail.submission_id);
      if (subs.length) {
        n += await fn(form, subs);
      }
    }
    return n;
  };
  const send = async () => {
    setBusy(true);
    try {
      const queued = await each(ready, async (form, subs) => (await formsApi.sendReceipts(form, subs)).queued);
      toast.toast({ tone: "success", text: `${count(queued, "receipt")} on ${queued === 1 ? "its" : "their"} way. The Receipt column shows when each is sent.` });
      onSent();
    } catch (e) {
      toast.toast({ tone: "error", text: `The receipts were not sent: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const mark = async (xs: typeof list, day?: string) => {
    setBusy(true);
    try {
      const n = await each(xs, async (form, subs) => (await formsApi.markReceipts(form, { ids: subs, date: day || undefined })).marked);
      onSent();
      toast.change(`${count(n, "receipt")} recorded as sent; no mail went`, async () => {
        await each(xs, async (form, subs) => (await formsApi.markReceipts(form, { ids: subs, undo: true })).marked);
        onUndone();
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The receipts were not recorded: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const toggle = (id: string) =>
    setPicked((p) => {
      const n = new Set(p);
      if (!n.delete(id)) {
        n.add(id);
      }
      return n;
    });
  return (
    <Modal
      open
      onClose={onClose}
      width={680}
      title="Send receipts"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || ready.length === 0} onClick={() => void send()}>
            Send {count(ready.length, "receipt")}
          </button>
        </>
      }
    >
      <div className="cf-dialog">
        {mails.error && <ErrorState text={`The receipts could not be prepared: ${mails.error.detail}`} code={mails.error.code} onRetry={() => void mails.reload()} />}
        {!mails.data && !mails.error && <Skeleton shape="text" count={4} />}
        {mails.data && list.length === 0 && <p>Every one of these talks has had its receipt.</p>}
        {list.length > 0 && (
          <>
            <p>The speaker of each ticked talk gets the mail written in the Settings of the call for papers, once.{list.some((x) => x.mail.speakers_hidden) ? " While the review is open, the preview does not say who the speakers are." : ""}</p>
            {already.length > 0 && (
              <p className="cf-note" role="status">
                <Icon name="alert" size={14} />
                <span>
                  {count(already.length, "speaker")} already {already.length === 1 ? "has" : "have"} this mail, according to the CRM&apos;s mail, and {already.length === 1 ? "is" : "are"} not ticked.{" "}
                  <button type="button" className="ui-link-btn" disabled={busy} onClick={() => void mark(already)}>
                    Record {already.length === 1 ? "it" : "them"} as sent
                  </button>
                </span>
              </p>
            )}
            <ul className="cfp-mails">
              {list.map(({ mail: m }) => (
                <li key={m.submission_id}>
                  <input type="checkbox" checked={picked.has(m.submission_id)} aria-label={`Choose ${m.talk || "the talk without a title"}`} onChange={() => toggle(m.submission_id)} />{" "}
                  <button type="button" className="ui-link-btn" aria-expanded={open === m.submission_id} onClick={() => setOpen(open === m.submission_id ? null : m.submission_id)}>
                    {m.talk || "Without a title"}
                  </button>{" "}
                  {m.problem ? <span className="ui-faint">Cannot be sent: {m.problem}</span> : <span className="ui-faint">{m.speakers_hidden ? "to the speaker" : m.to}</span>}
                  {m.already_sent_at && (
                    <>
                      {" "}
                      <Badge tone="warning">Mailed on {formatDay(m.already_sent_at.slice(0, 10))}</Badge>
                    </>
                  )}
                  {m.last_error && !m.problem && <span className="ui-faint">{m.speakers_hidden ? "; the last try failed" : `. It failed before: ${m.last_error}`}</span>}
                  {open === m.submission_id && (
                    <div className="cfp-mail">
                      <p>
                        <strong>{m.subject}</strong>
                      </p>
                      <p className="ui-multiline">{m.body}</p>
                    </div>
                  )}
                </li>
              ))}
            </ul>
            <div className="cf-bar">
              <span className="fm-muted">Sent some other way?</span>
              <input className="ui-input ui-tnum cf-day" type="date" value={date} aria-label="The day the receipts were sent" onChange={(e) => setDate(e.target.value)} />
              <button type="button" className="ui-btn ui-btn-small" disabled={busy || !date || chosen.length === 0} onClick={() => void mark(chosen, date)}>
                Record {count(chosen.length, "receipt")} as sent
              </button>
              <HelpTip id="conferences.receipts" />
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
