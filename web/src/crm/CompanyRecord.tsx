// The company record (crm-ux.md 6, account-based): the header with the
// segment, tier, owner and open pipeline; the fields in the shared layout;
// the buying committee with roles and outreach stages; the deals with stage
// and amount; and the timeline merged from the company, its people and its
// deals. Full page at /crm/accounts/<id>, one column in the side panel.

import { usePageTitle } from "../ui/AppShell";
import { SkipLink } from "../ui/primitives";
import { useCallback, useEffect, useMemo, useState } from "react";

import { Link, useSales } from "../context";
import { companyHref, crmHref } from "../routes";
import { relativeDate } from "../ui/dates";
import { formatMoney } from "../ui/money";
import { Modal } from "../ui/Overlay";
import { Chip, EmptyState, ErrorState, Skeleton, Tabs, tabPanelProps } from "../ui/primitives";
import { Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import { Icon } from "../ui/icons";
import { crmApi } from "./accountsApi";
import { PortalTab } from "./CompanyPortal";
import { noPortal, portalApi } from "./portalApi";
import { useLoad } from "./useLoad";
import { DuplicatesHint, MergeWithDialog } from "./Merge";
import { errorText, useCompanyRefs, useCrmConfig } from "./hooks";
import { cardDefs, companyValues, optionsOf, SEGMENT_OPTIONS, TIER_OPTIONS, unprefix } from "./records";
import { ActivityPanel, Block, Committee, DealList, FieldsPanel, namesOf, recordEnv, type ActivityTarget } from "./RecordParts";
import type { AccountDetail, CRMConfigView, Pipeline } from "./types";
import { dayOf, formatDateTime } from "../ui/format";

const KEY_FACTS = ["segment", "tier", "owner", "country"];

function useAccount(id: string) {
  const [detail, setDetail] = useState<AccountDetail | null>(null);
  const [error, setError] = useState<{ text: string; status: number } | null>(null);
  const reload = useCallback(async () => {
    try {
      setDetail(await crmApi.company(id));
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

/** CreateDealDialog opens a deal on the company in its segment's pipeline. */
function CreateDealDialog({ detail, cfg, onClose }: { detail: AccountDetail; cfg: CRMConfigView; onClose: () => void }) {
  const { navigate } = useSales();
  const toast = useToast();
  const pipelines = cfg.config.pipelines.filter((p) => !p.archived);
  const target = cfg.targets[detail.company.segment];
  const [title, setTitle] = useState(`${detail.company.name} — Cozystack`);
  const [pipeline, setPipeline] = useState<string | null>(target?.pipeline_id ?? pipelines[0]?.id ?? null);
  const stagesOf = (p: Pipeline | undefined) => (p?.stages ?? []).filter((s) => (s.kind ?? "open") === "open");
  const [stage, setStage] = useState<string | null>(target?.stage_id ?? null);
  const [people, setPeople] = useState<string[]>(detail.people.filter((p) => p.role === "decision_maker" || p.role === "champion").map((p) => p.id));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const p = pipelines.find((x) => x.id === pipeline);
  const create = async () => {
    if (!title.trim()) {
      setError("A deal needs a title.");
      return;
    }
    setBusy(true);
    try {
      const d = await crmApi.createDeal({
        title: title.trim(),
        company_id: detail.company.id,
        person_ids: people.length ? people : undefined,
        pipeline_id: pipeline ?? undefined,
        stage_id: stage ?? undefined,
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
      width={480}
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
          <Select
            label="Pipeline"
            options={pipelines.map((x) => ({ value: x.id, label: x.name }))}
            value={pipeline}
            onChange={(v) => {
              setPipeline(v);
              setStage(null);
            }}
            clearable
            placeholder="None: a lead"
          />
        </div>
        {p && (
          <div className="ui-form-row">
            <span>Stage</span>
            <Select label="Stage" options={stagesOf(p).map((s) => ({ value: s.id, label: s.name }))} value={stage} onChange={setStage} clearable placeholder="The first working stage" />
          </div>
        )}
        {detail.people.length > 0 && (
          <fieldset className="crm-pick-people">
            <legend>People on the deal</legend>
            {detail.people.map((x) => (
              <label key={x.id} className="ui-form-check">
                <input type="checkbox" checked={people.includes(x.id)} onChange={(e) => setPeople((ps) => (e.target.checked ? [...ps, x.id] : ps.filter((y) => y !== x.id)))} />
                {x.name}
                {x.title && <span className="ui-faint"> · {x.title}</span>}
              </label>
            ))}
          </fieldset>
        )}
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

/** CompanyRecordView: the record as a full page or inside the side panel. */
export function CompanyRecordView({ id, mode, onChanged }: { id: string; mode: "page" | "peek"; onChanged?: () => void }) {
  const { state, today, navigate, route } = useSales();
  const { cfg, error: cfgError } = useCrmConfig();
  const refs = useCompanyRefs();
  const acc = useAccount(id);
  const [tab, setTab] = useState(mode === "page" && route.query.tab === "portal" ? "portal" : "activity");
  const portal = useLoad(() => portalApi.company(id), [id]);
  const [dealOpen, setDealOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const canWrite = state.can_write;
  const d = acc.detail;
  // The address of a company merged into another opens the survivor:
  // the address bar follows it without a history entry.
  const survivor = d && d.company.id !== id ? d.company.id : null;
  useEffect(() => {
    if (survivor && mode === "page") {
      navigate(crmHref("accounts", survivor), { replace: true });
    }
  }, [survivor, mode, navigate]);
  const currency = cfg?.report_currency ?? "USD";

  const saved = useCallback(() => {
    void acc.reload();
    onChanged?.();
  }, [acc, onChanged]);

  const everyone = useMemo(() => (d ? [...d.people, ...d.alumni] : []), [d]);
  const target: ActivityTarget | null = useMemo(
    () =>
      d
        ? {
            query: { company_id: d.company.id },
            links: { company_id: d.company.id },
            recordKey: `company-${d.company.id}`,
            tagged: true,
            names: namesOf(everyone, [...d.deals, ...d.partner_deals]),
            defaultTo: d.people.find((p) => p.email && (p.role === "decision_maker" || p.role === "champion"))?.email ?? d.people.find((p) => p.email)?.email,
          }
        : null,
    [d, everyone],
  );

  usePageTitle(mode === "page" ? d?.company.name : undefined);
  if (cfgError || acc.error) {
    if (acc.error?.status === 404) {
      return (
        <EmptyState
          icon="company"
          text="This company was not found. It may have been deleted or merged into another one, or the address is wrong."
          primary={{
            label: "Back to companies",
            run: () => navigate(crmHref("accounts")),
          }}
        />
      );
    }
    return <ErrorState text={`The company could not be loaded: ${cfgError ?? acc.error?.text}`} onRetry={() => void acc.reload()} />;
  }
  if (!cfg || !d || !target) {
    return (
      <div className="crm-record" aria-busy="true">
        <Skeleton shape="text" count={3} delay={0} />
        <Skeleton shape="row" count={6} columns={2} delay={0} />
      </div>
    );
  }

  const c = d.company;
  const tagOptions = optionsOf(c.tags ?? []);
  const defs = cardDefs("company", cfg.config.fields, cfg.owners, tagOptions);
  const values = unprefix(companyValues(c, cfg.config.fields, currency));
  const env = recordEnv(today, currency, refs, everyone);
  const seg = SEGMENT_OPTIONS.find((o) => o.value === c.segment);
  const tier = TIER_OPTIONS.find((o) => o.value === String(c.tier ?? ""));

  const facts = (
    <div className="crm-facts">
      {seg && <Chip hue={seg.color}>{seg.label}</Chip>}
      {tier && <Chip hue={tier.color}>{tier.label}</Chip>}
      <span title="Owner">
        <Icon name="person" size={12} /> {c.owner || "No owner"}
      </span>
      <span className="ui-tnum" title={`Open deals, in ${currency}`}>
        {d.row.open_deals === 0
          ? "No open deals"
          : d.row.open_amount > 0
            ? `${formatMoney(d.row.open_amount, currency)} open in ${d.row.open_deals} ${d.row.open_deals === 1 ? "deal" : "deals"}`
            : `${d.row.open_deals} open ${d.row.open_deals === 1 ? "deal" : "deals"}, no amount yet`}
      </span>
      <span>
        {d.row.people} {d.row.people === 1 ? "person" : "people"}
      </span>
      {d.row.last_activity && <span title={formatDateTime(d.row.last_activity, today)}>active {relativeDate(dayOf(d.row.last_activity), today)}</span>}
      {c.domain && (
        <a className="ui-link" href={`https://${c.domain}`} target="_blank" rel="noopener noreferrer">
          {c.domain}
        </a>
      )}
    </div>
  );

  const actions = (
    <div className="crm-rec-actions">
      <Link href={companyHref(c.id)} className="ui-btn ui-btn-small ui-btn-ghost" title="The outreach dossier: touches, signals and the sequence">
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
    </div>
  );
  const mergeDialog = mergeOpen && <MergeWithDialog kind="company" id={c.id} name={c.name} onClose={() => setMergeOpen(false)} />;

  const fields = <FieldsPanel entity="company" id={c.id} version={c.version} cfg={cfg} defs={defs} values={values} env={env} canEdit={canWrite} keyFacts={KEY_FACTS} onSaved={saved} />;
  const committee = <Committee people={d.people} onOpen={(pid) => navigate(crmHref("contacts", pid))} empty="Nobody from this company is on record yet." />;
  const deals = (
    <>
      <DealList deals={d.deals} empty="No deals with this company yet." />
      {d.partner_deals.length > 0 && (
        <>
          <h4 className="ui-micro crm-subhead">As a partner</h4>
          <DealList deals={d.partner_deals} empty="" />
        </>
      )}
    </>
  );
  // The tab is there when the installation has a portal; a failure to load
  // is told inside it.
  const hasPortal = portal.data ? portal.data.links.length > 0 : tab === "portal" || (!!portal.error && !noPortal(portal.error));
  const guests = portal.data?.spaces.flatMap((s) => s.members).filter((m) => m.state === "invited" || m.state === "active").length;
  const portalTab = hasPortal ? [{ id: "portal", label: "Portal", count: guests }] : [];
  const portalPanel = <PortalTab company={{ id: c.id, name: c.name, domain: c.domain }} portal={portal} />;
  const alumni = d.alumni.length > 0 && <Committee people={d.alumni} onOpen={(pid) => navigate(crmHref("contacts", pid))} empty="" />;
  const activity = <ActivityPanel target={target} canWrite={canWrite} onChanged={saved} />;

  if (mode === "peek") {
    const items = [
      { id: "activity", label: "Activity" },
      { id: "fields", label: "Fields" },
      { id: "people", label: "People", count: d.people.length },
      {
        id: "deals",
        label: "Deals",
        count: d.deals.length + d.partner_deals.length,
      },
      ...portalTab,
    ];
    return (
      <div className="crm-peek">
        {facts}
        {actions}
        <Tabs label="Company" idBase={`peek-co-${c.id}`} items={items} value={tab} onChange={setTab} />
        <div {...tabPanelProps(`peek-co-${c.id}`, tab)} className="crm-peek-panel">
          {tab === "activity" && activity}
          {tab === "fields" && fields}
          {tab === "people" && (
            <>
              {committee}
              {alumni && (
                <>
                  <h4 className="ui-micro crm-subhead">Alumni</h4>
                  {alumni}
                </>
              )}
            </>
          )}
          {tab === "deals" && deals}
          {tab === "portal" && portalPanel}
        </div>
        {dealOpen && <CreateDealDialog detail={d} cfg={cfg} onClose={() => setDealOpen(false)} />}
        {mergeDialog}
      </div>
    );
  }

  return (
    <div className="crm-record" data-fb="crm.company">
      {canWrite && <SkipLink target="record-composer">Skip to the composer</SkipLink>}
      <header className="crm-rec-head">
        <Link href={crmHref("accounts")} className="crm-back">
          <Icon name="chevron-left" size={14} /> Companies
        </Link>
        <div className="crm-rec-title">
          <h1>{c.name}</h1>
          {actions}
        </div>
        {facts}
        <DuplicatesHint kind="company" id={c.id} />
      </header>
      <div className="crm-rec-cols">
        <aside className="crm-rec-left" aria-label="Fields and related records">
          {fields}
          <Block title="Buying committee" count={d.people.length}>
            {committee}
          </Block>
          <Block title="Deals" count={d.deals.length}>
            {deals}
          </Block>
          {alumni && (
            <Block title="Alumni" count={d.alumni.length}>
              {alumni}
            </Block>
          )}
        </aside>
        <section className="crm-rec-right" aria-label="Activity">
          <Tabs
            label="Record"
            idBase={`co-${c.id}`}
            items={[
              { id: "activity", label: "Activity" },
              { id: "people", label: "People", count: d.people.length },
              { id: "deals", label: "Deals", count: d.deals.length },
              ...portalTab,
            ]}
            value={tab}
            onChange={setTab}
          />
          <div {...tabPanelProps(`co-${c.id}`, tab)}>
            {tab === "activity" && activity}
            {tab === "people" && (
              <div className="crm-tab-list">
                {committee}
                {alumni && (
                  <>
                    <h4 className="ui-micro crm-subhead">Alumni</h4>
                    {alumni}
                  </>
                )}
              </div>
            )}
            {tab === "deals" && <div className="crm-tab-list">{deals}</div>}
            {tab === "portal" && portalPanel}
          </div>
        </section>
      </div>
      {dealOpen && <CreateDealDialog detail={d} cfg={cfg} onClose={() => setDealOpen(false)} />}
      {mergeDialog}
    </div>
  );
}

export function CompanyPage({ id }: { id: string }) {
  return <CompanyRecordView id={id} mode="page" />;
}
