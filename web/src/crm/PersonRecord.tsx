// The person record (crm-ux.md 6): their fields in the shared layout, their
// company, their deals, their timeline, and their consent to mail with the
// campaign messages they got. Full page at /crm/contacts/<id>, one column
// in the side panel.

import { usePageTitle } from "../ui/AppShell";
import { SkipLink } from "../ui/primitives";
import { useCallback, useEffect, useMemo, useState } from "react";

import { Link, useSales } from "../context";
import { stageLabel } from "../kinds";
import { crmHref, personHref } from "../routes";
import { formatDate, relativeDate } from "../ui/dates";
import { Icon } from "../ui/icons";
import { formatMoney } from "../ui/money";
import { Modal } from "../ui/Overlay";
import { Chip, EmptyState, ErrorState, Skeleton, Tabs, tabPanelProps } from "../ui/primitives";
import { Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import { crmApi } from "./accountsApi";
import { DuplicatesHint, MergeWithDialog } from "./Merge";
import { errorText, useCompanyRefs, useCrmConfig } from "./hooks";
import { cardDefs, CONSENT_LABEL, CONSENT_OPTIONS, optionsOf, personValues, SEGMENT_OPTIONS, STAGE_OPTIONS, unprefix } from "./records";
import { DataRequestActions, LegalBasisBlock } from "./PersonCompliance";
import { ActivityPanel, Block, DealList, FieldsPanel, namesOf, recordEnv, type ActivityTarget } from "./RecordParts";
import type { CRMConfigView, ContactDetail } from "./types";
import { dayOf, formatDateTime } from "../ui/format";

const KEY_FACTS = ["company_id", "title", "role", "email"];

const SUPPRESSION_TEXT: Record<string, string> = {
  unsubscribed: "unsubscribed",
  hard_bounce: "the address bounced",
  complaint: "they marked a message as spam",
  soft_bounce: "the mailbox was full or unavailable several times in a row",
  reply_opt_out: "they asked in a reply not to be contacted",
  manual: "suppressed by hand",
};

function useContact(id: string) {
  const [detail, setDetail] = useState<ContactDetail | null>(null);
  const [error, setError] = useState<{ text: string; status: number } | null>(null);
  const reload = useCallback(async () => {
    try {
      setDetail(await crmApi.person(id));
      setError(null);
    } catch (e) {
      setError({
        text: errorText(e),
        status: (e as { status?: number }).status ?? 0,
      });
    }
  }, [id]);
  useEffect(() => {
    setDetail(null);
    void reload();
  }, [reload]);
  return { detail, error, reload };
}

function CreatePersonDealDialog({ detail, cfg, onClose }: { detail: ContactDetail; cfg: CRMConfigView; onClose: () => void }) {
  const { navigate } = useSales();
  const toast = useToast();
  const pipelines = cfg.config.pipelines.filter((p) => !p.archived);
  const target = cfg.targets[detail.row.segment];
  const p = detail.person;
  const [title, setTitle] = useState(detail.company ? `${detail.company.name} — Cozystack` : p.name);
  const [pipeline, setPipeline] = useState<string | null>(target?.pipeline_id ?? pipelines[0]?.id ?? null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const create = async () => {
    if (!title.trim()) {
      setError("A deal needs a title.");
      return;
    }
    setBusy(true);
    try {
      const d = await crmApi.createDeal({
        title: title.trim(),
        company_id: p.company_id || undefined,
        person_ids: [p.id],
        pipeline_id: pipeline ?? undefined,
        stage_id: pipeline && pipeline === target?.pipeline_id ? target.stage_id : undefined,
        status: pipeline ? "open" : "lead",
      });
      toast.toast({
        text: `Deal “${d.title}” created.`,
        tone: "success",
        ms: 3000,
      });
      navigate(crmHref("deals", d.id));
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title="Create deal"
      width={460}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void create()}>
            Create deal
          </button>
        </>
      }
    >
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          void create();
        }}
      >
        <label className="ui-form-row">
          <span>Title</span>
          <input className="ui-input" data-autofocus value={title} onChange={(e) => setTitle(e.target.value)} />
        </label>
        <div className="ui-form-row">
          <span>Pipeline</span>
          <Select label="Pipeline" options={pipelines.map((x) => ({ value: x.id, label: x.name }))} value={pipeline} onChange={setPipeline} clearable placeholder="None: a lead" />
        </div>
        {error && (
          <p className="ui-field-error" role="alert">
            {error}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

/** Consent: what the person agreed to and what the campaigns did. */
function ConsentBlock({ d, onSaved }: { d: ContactDetail; onSaved: () => void }) {
  const { today } = useSales();
  const state = d.row.consent;
  const opt = CONSENT_OPTIONS.find((o) => o.value === state);
  const c = d.person.consent;
  return (
    <div className="crm-consent">
      <p className="crm-consent-state">
        <Chip hue={opt?.color}>{CONSENT_LABEL[state]}</Chip>
      </p>
      {d.suppression && (
        <p className="ui-faint">
          No campaign or sequence mail goes to {d.suppression.email}: {SUPPRESSION_TEXT[d.suppression.reason] ?? d.suppression.reason} on {formatDate(dayOf(d.suppression.at), today)}.
        </p>
      )}
      {c && (
        <p className="ui-faint">
          {c.marketing ? "Agreed to marketing mail" : "Gave consent without marketing"} through {c.source} on {formatDate(dayOf(c.at), today)}
          {c.text ? `: “${c.text}”` : "."}
        </p>
      )}
      {!c && !d.suppression && <p className="ui-faint">Campaigns that require consent leave this person out.</p>}
      <h4 className="ui-micro crm-subhead">Legal basis</h4>
      <LegalBasisBlock p={d.person} onSaved={onSaved} />
      {d.campaigns.length > 0 && (
        <ul className="crm-list-plain crm-campaigns">
          {d.campaigns.map((x) => (
            <li key={`${x.campaign_id}-${x.at}`}>
              <span className="crm-campaign-name">{x.name}</span>
              <span className="ui-faint">
                {x.status}
                {x.clicked ? " · clicked" : ""}
                {x.replied ? " · replied" : ""} · {formatDate(dayOf(x.at), today)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** PersonRecordView: the record as a full page or inside the side panel. */
export function PersonRecordView({ id, mode, onChanged }: { id: string; mode: "page" | "peek"; onChanged?: () => void }) {
  const { state, today, navigate } = useSales();
  const { cfg, error: cfgError } = useCrmConfig();
  const refs = useCompanyRefs();
  const con = useContact(id);
  const [tab, setTab] = useState("activity");
  const [dealOpen, setDealOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const canWrite = state.can_write;
  const d = con.detail;
  // The address of a person merged into another opens the survivor: the
  // address bar follows it without a history entry.
  const survivor = d && d.person.id !== id ? d.person.id : null;
  useEffect(() => {
    if (survivor && mode === "page") {
      navigate(crmHref("contacts", survivor), { replace: true });
    }
  }, [survivor, mode, navigate]);
  const currency = cfg?.report_currency ?? "USD";

  const saved = useCallback(() => {
    void con.reload();
    onChanged?.();
  }, [con, onChanged]);

  const target: ActivityTarget | null = useMemo(
    () =>
      d
        ? {
            query: { person_id: d.person.id },
            links: {
              company_id: d.person.company_id || undefined,
              person_ids: [d.person.id],
            },
            recordKey: `person-${d.person.id}`,
            tagged: false,
            names: namesOf([{ id: d.person.id, name: d.person.name }], d.deals),
            defaultTo: d.person.email,
          }
        : null,
    [d],
  );

  usePageTitle(mode === "page" ? d?.person.name : undefined);
  if (cfgError || con.error) {
    if (con.error?.status === 404) {
      return (
        <EmptyState
          icon="person"
          text="This person was not found. They may have been deleted or merged into another record, or the address is wrong."
          primary={{
            label: "Back to people",
            run: () => navigate(crmHref("contacts")),
          }}
        />
      );
    }
    return <ErrorState text={`The person could not be loaded: ${cfgError ?? con.error?.text}`} onRetry={() => void con.reload()} />;
  }
  if (!cfg || !d || !target) {
    return (
      <div className="crm-record" aria-busy="true">
        <Skeleton shape="text" count={3} delay={0} />
        <Skeleton shape="row" count={6} columns={2} delay={0} />
      </div>
    );
  }

  const p = d.person;
  const defs = cardDefs("person", cfg.config.fields, cfg.owners, optionsOf(p.tags ?? []));
  const values = unprefix(personValues(p, cfg.config.fields, currency));
  const env = recordEnv(today, currency, refs, [{ id: p.id, name: p.name }]);
  const seg = SEGMENT_OPTIONS.find((o) => o.value === d.row.segment);
  const stage = STAGE_OPTIONS.find((o) => o.value === d.row.stage);
  const consent = CONSENT_OPTIONS.find((o) => o.value === d.row.consent);

  const facts = (
    <div className="crm-facts">
      {seg && <Chip hue={seg.color}>{seg.label}</Chip>}
      {stage && (
        <Chip hue={stage.color} title="Outreach stage">
          {stageLabel(d.row.stage)}
        </Chip>
      )}
      {consent && (
        <Chip hue={consent.color} title="Consent to campaign mail">
          {CONSENT_LABEL[d.row.consent]}
        </Chip>
      )}
      <span title="Owner">
        <Icon name="person" size={12} /> {p.owner || "No owner"}
      </span>
      {d.row.last_activity && <span title={formatDateTime(d.row.last_activity, today)}>active {relativeDate(dayOf(d.row.last_activity), today)}</span>}
      {p.email && (
        <a className="ui-link" href={`mailto:${p.email}`}>
          {p.email}
        </a>
      )}
      {p.linkedin && (
        <a className="ui-link" href={p.linkedin} target="_blank" rel="noopener noreferrer">
          LinkedIn
        </a>
      )}
    </div>
  );

  const subtitle = (
    <p className="crm-rec-sub">
      {p.title}
      {p.title && (d.company || p.employer) && " at "}
      {d.company ? <Link href={crmHref("accounts", d.company.id)}>{d.company.name}</Link> : p.employer}
      {p.alumni && <Chip hue="gray">Alumni</Chip>}
    </p>
  );

  const actions = (
    <div className="crm-rec-actions">
      <Link href={personHref(p.id)} className="ui-btn ui-btn-small ui-btn-ghost" title="The outreach dossier: touches, posts and the next step">
        <Icon name="star" size={14} /> Dream 100 dossier
      </Link>
      {canWrite && (
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => setDealOpen(true)}>
          <Icon name="plus" size={14} /> Create deal
        </button>
      )}
      {canWrite && (
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setMergeOpen(true)}>
          <Icon name="copy" size={14} /> Merge with…
        </button>
      )}
      <DataRequestActions p={p} />
    </div>
  );
  const mergeDialog = mergeOpen && <MergeWithDialog kind="person" id={p.id} name={p.name} onClose={() => setMergeOpen(false)} />;

  const fields = <FieldsPanel entity="person" id={p.id} version={p.version} cfg={cfg} defs={defs} values={values} env={env} canEdit={canWrite} keyFacts={KEY_FACTS} onSaved={saved} />;
  const company = d.company ? (
    <div className="crm-company-card">
      <Link href={crmHref("accounts", d.company.id)} className="crm-company-name">
        <Icon name="company" size={14} /> {d.company.name}
      </Link>
      <span className="ui-faint">
        {SEGMENT_OPTIONS.find((o) => o.value === d.company!.segment)?.label}
        {" · "}
        {d.company.open_deals === 0 ? "no open deals" : d.company.open_amount > 0 ? `${formatMoney(d.company.open_amount, currency)} open` : `${d.company.open_deals} open ${d.company.open_deals === 1 ? "deal" : "deals"}`}
        {" · "}
        {d.company.people} {d.company.people === 1 ? "person" : "people"}
      </span>
    </div>
  ) : (
    <p className="ui-faint crm-empty-line">{p.employer ? `Works at ${p.employer}, which is not tracked as a company.` : "No company on record."}</p>
  );
  const deals = <DealList deals={d.deals} empty="Not on any deal yet." />;
  const consentBlock = <ConsentBlock d={d} onSaved={saved} />;
  const activity = <ActivityPanel target={target} canWrite={canWrite} onChanged={saved} />;

  if (mode === "peek") {
    return (
      <div className="crm-peek">
        {subtitle}
        {facts}
        {actions}
        <Tabs
          label="Person"
          idBase={`peek-p-${p.id}`}
          items={[
            { id: "activity", label: "Activity" },
            { id: "fields", label: "Fields" },
            { id: "deals", label: "Deals", count: d.deals.length },
            { id: "consent", label: "Consent" },
          ]}
          value={tab}
          onChange={setTab}
        />
        <div {...tabPanelProps(`peek-p-${p.id}`, tab)} className="crm-peek-panel">
          {tab === "activity" && activity}
          {tab === "fields" && fields}
          {tab === "deals" && (
            <>
              <h4 className="ui-micro crm-subhead">Company</h4>
              {company}
              <h4 className="ui-micro crm-subhead">Deals</h4>
              {deals}
            </>
          )}
          {tab === "consent" && consentBlock}
        </div>
        {dealOpen && <CreatePersonDealDialog detail={d} cfg={cfg} onClose={() => setDealOpen(false)} />}
        {mergeDialog}
      </div>
    );
  }

  return (
    <div className="crm-record" data-fb="crm.person">
      {canWrite && <SkipLink target="record-composer">Skip to the composer</SkipLink>}
      <header className="crm-rec-head">
        <Link href={crmHref("contacts")} className="crm-back">
          <Icon name="chevron-left" size={14} /> People
        </Link>
        <div className="crm-rec-title">
          <h1>{p.name}</h1>
          {actions}
        </div>
        {subtitle}
        {facts}
        <DuplicatesHint kind="person" id={p.id} />
      </header>
      <div className="crm-rec-cols">
        <aside className="crm-rec-left" aria-label="Fields and related records">
          {fields}
          <Block title="Company">{company}</Block>
          <Block title="Deals" count={d.deals.length}>
            {deals}
          </Block>
          <Block title="Consent and campaigns">{consentBlock}</Block>
        </aside>
        <section className="crm-rec-right" aria-label="Activity">
          <Tabs
            label="Record"
            idBase={`p-${p.id}`}
            items={[
              { id: "activity", label: "Activity" },
              { id: "deals", label: "Deals", count: d.deals.length },
              { id: "consent", label: "Campaigns", count: d.campaigns.length },
            ]}
            value={tab}
            onChange={setTab}
          />
          <div {...tabPanelProps(`p-${p.id}`, tab)}>
            {tab === "activity" && activity}
            {tab === "deals" && <div className="crm-tab-list">{deals}</div>}
            {tab === "consent" && <div className="crm-tab-list">{consentBlock}</div>}
          </div>
        </section>
      </div>
      {dealOpen && <CreatePersonDealDialog detail={d} cfg={cfg} onClose={() => setDealOpen(false)} />}
        {mergeDialog}
    </div>
  );
}

export function PersonPage({ id }: { id: string }) {
  return <PersonRecordView id={id} mode="page" />;
}
