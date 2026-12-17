// "Create deal" on a Dream 100 company's dossier: the hand-over into the
// CRM (POST /api/companies/{id}/deal). It opens once someone at the
// company gave a commercial answer; then the dossier links the deal.

import { useState } from "react";

import { useSales } from "../context";
import { crmHref } from "../routes";
import "./deals.css";
import type { Company } from "../types";
import { Icon } from "../ui/icons";
import { Modal } from "../ui/Overlay";
import { crmApi } from "./dealsApi";

export function CompanyDealButton({ company }: { company: Company }) {
  const { state, canWrite, navigate, run } = useSales();
  const [open, setOpen] = useState(false);
  const dealId = company.pipedrive?.crm_deal_id;
  if (dealId) {
    return (
      <a
        href={crmHref("deals", dealId)}
        className="btn"
        onClick={(e) => {
          e.preventDefault();
          navigate(crmHref("deals", dealId));
        }}
      >
        <Icon name="deal" size={14} /> Open deal
      </a>
    );
  }
  if (!canWrite || company.pipedrive?.deal_id) {
    return null;
  }
  const people = state.people.filter((p) => p.company_id === company.id && !p.alumni);
  return (
    <>
      <button type="button" className="btn btn-primary" disabled={!company.can_push} title={company.can_push ? "Open a deal in the CRM" : company.push_blocker} onClick={() => setOpen(true)}>
        Create deal
      </button>
      {open && (
        <CompanyDealForm
          companyName={company.name}
          people={people.map((p) => ({
            id: p.id,
            name: p.name,
            title: p.title,
            commercial: p.stage === "commercial",
          }))}
          onClose={() => setOpen(false)}
          onCreate={async (body) => {
            const d = await crmApi.companyDeal(company.id, body);
            setOpen(false);
            await run(() => Promise.resolve(null));
            navigate(crmHref("deals", d.id));
          }}
        />
      )}
    </>
  );
}

export interface DealPerson {
  id: string;
  name: string;
  title?: string;
  commercial: boolean;
}

export function CompanyDealForm({
  companyName,
  people,
  onClose,
  onCreate,
}: {
  companyName: string;
  people: DealPerson[];
  onClose: () => void;
  onCreate: (b: { title?: string; person_ids?: string[] }) => Promise<void>;
}) {
  const [title, setTitle] = useState("");
  const [picked, setPicked] = useState<Set<string>>(() => new Set(people.filter((p) => p.commercial).map((p) => p.id)));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      await onCreate({
        title: title.trim() || undefined,
        person_ids: picked.size ? [...picked] : undefined,
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Create a deal with ${companyName}`}
      width={460}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void submit()}>
            {busy ? "Creating…" : "Create deal"}
          </button>
        </>
      }
    >
      <form
        className="dl-form"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <p className="ui-faint">The deal opens in the pipeline of the company's category, with the notes and touches so far pinned to it. The company leaves the outreach rotation.</p>
        <label className="dl-field">
          <span>Title</span>
          <input className="ui-input" data-autofocus="" value={title} onChange={(e) => setTitle(e.target.value)} placeholder={`${companyName} — Cozystack`} />
        </label>
        {people.length > 0 && (
          <fieldset className="dl-radios">
            <legend>People on the deal</legend>
            {people.map((p) => (
              <label key={p.id} className="dl-check">
                <input
                  type="checkbox"
                  checked={picked.has(p.id)}
                  onChange={() =>
                    setPicked((s) => {
                      const n = new Set(s);
                      if (n.has(p.id)) n.delete(p.id);
                      else n.add(p.id);
                      return n;
                    })
                  }
                />
                {p.name}
                {p.title && <span className="ui-faint"> · {p.title}</span>}
              </label>
            ))}
          </fieldset>
        )}
        {error && (
          <span className="ui-field-error" role="alert">
            The deal was not created: {error}
          </span>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
