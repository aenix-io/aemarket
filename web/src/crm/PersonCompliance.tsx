// The person's compliance parts (R7-8, R7-11): the legal basis to mail
// them, with its source and date, and the data subject request: an export
// of everything held about them, and erasure.

import { useEffect, useState } from "react";

import { useSales } from "../context";
import { crmHref } from "../routes";
import { formatDate } from "../ui/dates";
import { count } from "../ui/format";
import { Modal } from "../ui/Overlay";
import { Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import { crmApi, type ErasureResult } from "./accountsApi";
import { errorText } from "./hooks";
import type { LegalBasisKind, PersonRecord } from "./types";

export const LEGAL_BASIS_LABEL: Record<LegalBasisKind, string> = {
  consent: "Consent",
  legitimate_interest: "Legitimate interest",
  contract: "Contract",
  none: "None: never mailed",
};

const BASIS_OPTIONS = (Object.keys(LEGAL_BASIS_LABEL) as LegalBasisKind[]).map((k) => ({ value: k, label: LEGAL_BASIS_LABEL[k] }));

/** erasureSummary: the toast after an erasure, from the server's counts. */
export function erasureSummary(name: string, r: ErasureResult): string {
  const words: [string, string, string][] = [
    ["submissions", "form submission", "form submissions"],
    ["recipients", "campaign recipient entry", "campaign recipient entries"],
    ["notes", "note", "notes"],
    ["activities", "activity", "activities"],
    ["deals", "deal link", "deal links"],
    ["threads", "mail thread", "mail threads"],
    ["drafts", "sequence draft", "sequence drafts"],
    ["files", "file", "files"],
    ["undo", "entry in the Trash and undo list", "entries in the Trash and undo list"],
  ];
  const parts = words.filter(([k]) => Number(r[k]) > 0).map(([k, one, many]) => count(Number(r[k]), one, many));
  return `${name} is erased${parts.length ? ` with ${parts.join(", ")}` : ""}. The address stays only as a hash on the suppression list, so it is never mailed again.`;
}

/** LegalBasisBlock: why the person may be mailed; writers change it. */
export function LegalBasisBlock({ p, onSaved }: { p: PersonRecord; onSaved: () => void }) {
  const { state, today } = useSales();
  const toast = useToast();
  const canWrite = state.can_write;
  const lb = p.legal_basis;
  const [basis, setBasis] = useState<LegalBasisKind | null>(lb?.basis ?? null);
  const [note, setNote] = useState(lb?.note ?? "");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setBasis(lb?.basis ?? null);
    setNote(lb?.note ?? "");
  }, [lb?.basis, lb?.note]);
  const changed = basis !== (lb?.basis ?? null) || note.trim() !== (lb?.note ?? "");
  const save = async () => {
    if (!basis) {
      return;
    }
    setBusy(true);
    try {
      await crmApi.updatePerson(p.id, { legal_basis: { basis, note: note.trim() || undefined } });
      toast.toast({ tone: "success", text: `The legal basis is now ${LEGAL_BASIS_LABEL[basis].toLowerCase()}.` });
      onSaved();
    } catch (e) {
      toast.toast({ tone: "error", text: `The legal basis was not saved: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const c = p.consent;
  const pending = p.pending_consent;
  return (
    <div className="crm-consent">
      <div className="fm-row">
        <Select label="Legal basis" value={basis} disabled={!canWrite} placeholder="Not recorded" options={BASIS_OPTIONS} onChange={(v) => setBasis((v as LegalBasisKind) ?? null)} />
      </div>
      {canWrite && basis && (
        <input className="ui-input" aria-label="Note on the legal basis" value={note} onChange={(e) => setNote(e.target.value)} placeholder="Where it comes from: the contract, the deal, the event" />
      )}
      {canWrite && changed && basis && (
        <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void save()}>
          Save the legal basis
        </button>
      )}
      {lb && (
        <p className="ui-faint">
          Recorded {lb.source ? `from ${lb.source} ` : ""}
          {lb.at ? `on ${formatDate(lb.at.slice(0, 10), today)}` : ""}.
        </p>
      )}
      {!lb && !c && <p className="ui-faint">Without a legal basis or consent the person gets no campaign.</p>}
      {c && (c.form_id || c.form_version || c.confirmed_at) && (
        <p className="ui-faint">
          Consent from {c.source}
          {c.form_version ? `, form version ${c.form_version}` : ""}
          {c.confirmed_at ? `, confirmed by email on ${formatDate(c.confirmed_at.slice(0, 10), today)}` : ""}.
        </p>
      )}
      {pending && (
        <p className="ui-faint">
          Asked for marketing mail through {pending.source} on {formatDate(pending.at.slice(0, 10), today)}; the consent counts once they open the confirmation email.
        </p>
      )}
    </div>
  );
}

/** DataRequestActions: the admin's answer to a data subject request. */
export function DataRequestActions({ p }: { p: PersonRecord }) {
  const { state } = useSales();
  const [erasing, setErasing] = useState(false);
  if (!state.can_admin) {
    return null;
  }
  return (
    <div className="cm-dsr">
      <a className="ui-btn ui-btn-small" href={crmApi.personExportUrl(p.id)} download>
        Export data
      </a>
      <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setErasing(true)}>
        Erase person
      </button>
      {erasing && <EraseDialog p={p} onClose={() => setErasing(false)} />}
    </div>
  );
}

function EraseDialog({ p, onClose }: { p: PersonRecord; onClose: () => void }) {
  const { navigate } = useSales();
  const toast = useToast();
  const [reason, setReason] = useState("");
  const [sure, setSure] = useState(false);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const erase = async () => {
    if (!reason.trim() || !sure) {
      setErr("Write the request this answers, and confirm.");
      return;
    }
    setBusy(true);
    try {
      const r = await crmApi.erasePerson(p.id, reason.trim());
      toast.toast({ tone: "success", text: erasureSummary(p.name, r) });
      onClose();
      navigate(crmHref("contacts"));
    } catch (e) {
      setErr(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Erase ${p.name}`}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-danger" disabled={busy || !reason.trim() || !sure} onClick={() => void erase()}>
            Erase
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void erase();
        }}
      >
        <p>
          The person, their touches, form submissions and campaign entries are deleted, and they are taken off notes, activities, deals and mail threads. Export the data first if they asked for a copy. Older versions stay in the history of
          the data repository until an admin runs the history purge on the server.
        </p>
        <label className="fm-field">
          <span className="fm-label">The request this answers</span>
          <textarea className="ui-input fm-textarea" rows={3} data-autofocus value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Erasure request by email on 17 December" />
        </label>
        <label className="fm-check">
          <input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} />
          <span>I understand that the erasure cannot be undone</span>
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
