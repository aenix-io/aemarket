// The CRM's Companies and People lists (crm-ux.md 4): the record table with
// saved views, filters on every field (custom ones included), the column
// chooser, inline editing, bulk owner, segment, tier and tag changes with
// undo, and the record peeked in the side panel (↑/↓ or J/K move it).

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { useSales } from "../context";
import { crmHref, routeHref, type CrmTab } from "../routes";
import { DataTable, type BulkAction } from "../ui/DataTable";
import { csvRows, type Row } from "../ui/table";
import { csvSeparator } from "../ui/format";
import { Modal } from "../ui/Overlay";
import { ErrorState, Skeleton } from "../ui/primitives";
import { MultiSelect, Select } from "../ui/Select";
import { PeekPanel, peekNeighbours } from "../ui/SidePanel";
import { useToast } from "../ui/Toast";
import type { FieldEnv } from "../ui/fields";
import type { FieldValue, Option, RecordRef } from "../ui/types";
import { crmApi, type BulkInput } from "./accountsApi";
import { exportCsv, type CsvSeparator } from "./csv";
import { CompanyRecordView } from "./CompanyRecord";
import { DuplicatesLink } from "./Merge";
import { errorText, useCompanies, useCrmConfig, usePeople, useViews } from "./hooks";
import { PersonRecordView } from "./PersonRecord";
import { accountRow, companyColumns, contactRow, optionsOf, patchFor, personColumns, SEGMENT_OPTIONS, TIER_OPTIONS } from "./records";
import type { AccountRow, ContactRow } from "./types";

type Entity = "company" | "person";

const TAB: Record<Entity, CrmTab> = { company: "accounts", person: "contacts" };

/** useFillHeight: the height from an element's top to the window's bottom. */
function useFillHeight(min = 320): [React.RefObject<HTMLDivElement | null>, number] {
  const ref = useRef<HTMLDivElement>(null);
  const [h, setH] = useState(560);
  useLayoutEffect(() => {
    const measure = () => {
      const top = ref.current?.getBoundingClientRect().top ?? 160;
      setH(Math.max(min, Math.floor(window.innerHeight - top - 132)));
    };
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [min]);
  return [ref, h];
}

type BulkKind = "owner" | "segment" | "tier" | "add_tags" | "remove_tags";

const BULK_TITLE: Record<BulkKind, string> = {
  owner: "Change the owner",
  segment: "Change the segment",
  tier: "Change the tier",
  add_tags: "Add tags",
  remove_tags: "Remove tags",
};

/** BulkDialog asks for the one value a bulk edit sets. */
function BulkDialog({
  kind,
  count,
  noun,
  owners,
  tags,
  entity,
  onApply,
  onClose,
}: {
  kind: BulkKind;
  count: number;
  noun: string;
  owners: Option[];
  tags: Option[];
  entity: Entity;
  onApply: (v: string | string[] | null) => void;
  onClose: () => void;
}) {
  const [one, setOne] = useState<string | null>(null);
  const [many, setMany] = useState<string[]>([]);
  const [extraOwners, setExtraOwners] = useState<Option[]>([]);
  const [extraTags, setExtraTags] = useState<Option[]>([]);
  const multi = kind === "add_tags" || kind === "remove_tags";
  const ready = multi ? many.length > 0 : kind === "owner" || kind === "tier" || (kind === "segment" && (one !== null || entity === "person"));
  const help: Record<BulkKind, string> = {
    owner: `Who answers for the ${count} ${noun}. Leave it empty to clear the owner.`,
    segment: entity === "person" ? `The segment of the ${count} ${noun}. Leave it empty to give them their company's segment.` : `The segment of the ${count} ${noun}.`,
    tier: `The tier of the ${count} ${noun}. Leave it empty to clear the tier.`,
    add_tags: `The tags to add to the ${count} ${noun}; tags they already have stay.`,
    remove_tags: `The tags to take off the ${count} ${noun}.`,
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={BULK_TITLE[kind]}
      width={440}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={!ready} onClick={() => onApply(multi ? many : one)}>
            Apply to {count} {noun}
          </button>
        </>
      }
    >
      <p className="crm-dialog-text">{help[kind]}</p>
      <div className="crm-dialog-field" data-autofocus>
        {kind === "owner" && (
          <Select
            label="Owner"
            options={[...owners, ...extraOwners]}
            value={one}
            onChange={setOne}
            clearable
            onCreate={(l) => {
              setExtraOwners((o) => [...o, { value: l, label: l }]);
              setOne(l);
            }}
            placeholder="No owner"
          />
        )}
        {kind === "segment" && <Select label="Segment" options={SEGMENT_OPTIONS} value={one} onChange={setOne} clearable={entity === "person"} placeholder={entity === "person" ? "Their company's" : "Choose a segment"} />}
        {kind === "tier" && <Select label="Tier" options={TIER_OPTIONS} value={one} onChange={setOne} clearable placeholder="No tier" />}
        {multi && (
          <MultiSelect
            label="Tags"
            options={[...tags, ...extraTags]}
            value={many}
            onChange={setMany}
            onCreate={
              kind === "add_tags"
                ? (l) => {
                    setExtraTags((t) => [...t, { value: l, label: l }]);
                    setMany((m) => [...m, l]);
                  }
                : undefined
            }
          />
        )}
      </div>
    </Modal>
  );
}

/** NewRecordDialog: the name (and the segment or company) of a new record. */
function NewRecordDialog({ entity, companies, onCreated, onClose }: { entity: Entity; companies: Option[]; onCreated: (id: string) => void; onClose: () => void }) {
  const toast = useToast();
  const [name, setName] = useState("");
  const [segment, setSegment] = useState<string | null>("dream100");
  const [company, setCompany] = useState<string | null>(null);
  const [domain, setDomain] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const create = async () => {
    if (!name.trim()) {
      setError(entity === "company" ? "A company needs a name." : "A person needs a name.");
      return;
    }
    setBusy(true);
    try {
      const body =
        entity === "company"
          ? {
              name: name.trim(),
              segment: segment ?? "other",
              domain: domain.trim() || undefined,
            }
          : { name: name.trim(), company_id: company ?? undefined };
      const res = (await (entity === "company" ? crmApi.createCompany(body) : crmApi.createPerson(body))) as { id: string };
      toast.toast({
        text: entity === "company" ? `${name.trim()} added.` : `${name.trim()} added.`,
        tone: "success",
        ms: 3000,
      });
      onCreated(res.id);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={entity === "company" ? "New company" : "New person"}
      width={440}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void create()}>
            Create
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
          <span>Name</span>
          <input className="ui-input" data-autofocus value={name} onChange={(e) => setName(e.target.value)} placeholder={entity === "company" ? "Acme GmbH" : "Anna Schmidt"} />
        </label>
        {entity === "company" ? (
          <>
            <label className="ui-form-row">
              <span>Domain</span>
              <input className="ui-input" value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="acme.example" />
            </label>
            <div className="ui-form-row">
              <span>Segment</span>
              <Select label="Segment" options={SEGMENT_OPTIONS} value={segment} onChange={setSegment} />
            </div>
          </>
        ) : (
          <div className="ui-form-row">
            <span>Company</span>
            <Select label="Company" options={companies} value={company} onChange={setCompany} clearable placeholder="No company" />
          </div>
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

/** RecordList is the Companies or the People screen. */
export function RecordList({ entity }: { entity: Entity }) {
  const { state, route, setQuery, navigate, today } = useSales();
  const toast = useToast();
  const canWrite = state.can_write;
  const { cfg, error: cfgError, reload: reloadCfg } = useCrmConfig();
  const companies = useCompanies();
  const people = usePeople();
  const list = entity === "company" ? companies : people;
  const { views, setViews } = useViews(entity, canWrite);
  const [activeView, setActiveView] = useState<string>(route.query.view ?? "");
  const [bulk, setBulk] = useState<{ kind: BulkKind; ids: string[] } | null>(null);
  const [creating, setCreating] = useState(false);
  // "New company" or "New person" from the palette arrives as ?new=1
  useEffect(() => {
    if (route.query.new && canWrite) {
      setQuery({ new: undefined });
      setCreating(true);
    }
  }, [route.query.new]);
  const [tableRef, height] = useFillHeight();
  const peek = route.query.peek;
  const noun: [string, string] = entity === "company" ? ["company", "companies"] : ["person", "people"];

  const viewId = views.some((v) => v.id === activeView) ? activeView : ((views.find((v) => v.isDefault) ?? views[0])?.id ?? "");
  const currency = cfg?.report_currency ?? "USD";
  const defs = cfg?.config.fields ?? [];
  const owners = cfg?.owners ?? [];

  const columns = useMemo(() => {
    if (entity === "company") {
      return companyColumns(defs, (list.rows as AccountRow[] | null) ?? [], owners, currency);
    }
    return personColumns(defs, (list.rows as ContactRow[] | null) ?? [], owners);
  }, [entity, defs, list.rows, owners, currency]);

  const rows: Row[] = useMemo(() => {
    if (!list.rows) {
      return [];
    }
    return entity === "company" ? (list.rows as AccountRow[]).map((r) => accountRow(r, defs, currency)) : (list.rows as ContactRow[]).map((r) => contactRow(r, defs, currency));
  }, [entity, list.rows, defs, currency]);

  const records: RecordRef[] = useMemo(
    () =>
      (companies.rows ?? []).map((c) => ({
        id: c.id,
        name: c.name,
        kind: "company" as const,
      })),
    [companies.rows],
  );
  const env: FieldEnv = useMemo(() => ({ today, currency, records }), [today, currency, records]);
  const companyOptions = useMemo(() => records.map((r) => ({ value: r.id, label: r.name })), [records]);

  // the order the side panel walks: the rows the table shows, filtered and
  // sorted as the view has them
  const [shownIds, setShownIds] = useState<string[] | null>(null);
  const ids = useMemo(() => shownIds ?? rows.map((r) => r.id), [shownIds, rows]);

  const refreshRow = useCallback(
    async (id: string) => {
      try {
        if (entity === "company") {
          const d = await crmApi.company(id);
          companies.patch([id], () => d.row);
        } else {
          const d = await crmApi.person(id);
          people.patch([id], () => d.row);
        }
      } catch {
        void list.reload();
      }
    },
    [entity, companies, people, list],
  );

  const onCellChange = useCallback(
    async (id: string, key: string, value: FieldValue) => {
      const p = patchFor(entity, key, value);
      if (p.kind === "none") {
        throw new Error(p.reason || "this value cannot be edited");
      }
      if (p.kind === "values") {
        await crmApi.setValues(entity, id, p.fields);
      } else if (entity === "company") {
        await crmApi.updateCompany(id, p.body);
      } else {
        await crmApi.updatePerson(id, p.body);
      }
      await refreshRow(id);
    },
    [entity, refreshRow],
  );

  const runBulk = async (kind: BulkKind, ids: string[], v: string | string[] | null) => {
    setBulk(null);
    const rowsById = new Map(((list.rows ?? []) as (AccountRow | ContactRow)[]).map((r) => [r.id, r]));
    const before = ids.map((id) => rowsById.get(id)).filter((r): r is AccountRow | ContactRow => !!r);
    const call = (b: BulkInput) => (entity === "company" ? crmApi.bulkCompanies(b) : crmApi.bulkPeople(b));
    const body: BulkInput = { ids };
    let label = "";
    switch (kind) {
      case "owner":
        body.owner = (v as string | null) ?? "";
        label = v ? `Owner set to ${v}` : "Owner cleared";
        break;
      case "segment":
        body.segment = (v as string | null) ?? "";
        label = v ? `Segment set to ${SEGMENT_OPTIONS.find((o) => o.value === v)?.label}` : "Own segment cleared";
        break;
      case "tier":
        body.tier = v ? Number(v) : 0;
        label = v ? `Tier set to ${v}` : "Tier cleared";
        break;
      case "add_tags":
        body.add_tags = v as string[];
        label = `Tags added`;
        break;
      case "remove_tags":
        body.remove_tags = v as string[];
        label = `Tags removed`;
        break;
    }
    try {
      const res = await call(body);
      await list.reload();
      // undo: put each record's old value back, one request per old value
      toast.change(`${label} on ${res.changed} ${res.changed === 1 ? noun[0] : noun[1]}`, async () => {
        const groups = new Map<string, BulkInput>();
        for (const r of before) {
          let k = "";
          let b: BulkInput = { ids: [] };
          if (kind === "owner") {
            k = r.owner ?? "";
            b = { ids: [], owner: r.owner ?? "" };
          } else if (kind === "segment") {
            const seg = entity === "person" ? ((r as ContactRow).own_segment ?? "") : r.segment;
            k = seg;
            b = { ids: [], segment: seg };
          } else if (kind === "tier") {
            k = String(r.tier ?? 0);
            b = { ids: [], tier: r.tier ?? 0 };
          } else if (kind === "add_tags") {
            const added = (v as string[]).filter((t) => !r.tags.some((x) => x.toLowerCase() === t.toLowerCase()));
            if (added.length === 0) {
              continue;
            }
            k = added.join("\u0000");
            b = { ids: [], remove_tags: added };
          } else {
            const removed = (v as string[]).filter((t) => r.tags.some((x) => x.toLowerCase() === t.toLowerCase()));
            if (removed.length === 0) {
              continue;
            }
            k = removed.join("\u0000");
            b = { ids: [], add_tags: removed };
          }
          const g = groups.get(k) ?? b;
          g.ids.push(r.id);
          groups.set(k, g);
        }
        for (const g of groups.values()) {
          await call(g);
        }
        await list.reload();
      });
    } catch (e) {
      toast.toast({
        text: `Nothing was changed: ${errorText(e)}`,
        tone: "error",
        actions: [{ label: "Retry", run: () => void runBulk(kind, ids, v) }],
      });
    }
  };

  // The server records the export first (it needs edit access); the file
  // is built only once it agreed.
  const exportCSV = async (sel: string[], separator: CsvSeparator) => {
    const view = views.find((v) => v.id === viewId);
    const keys = view?.columns.map((c) => c.key) ?? ["name"];
    const cols = keys.map((k) => columns.find((c) => c.key === k)).filter((c): c is (typeof columns)[number] => !!c);
    const chosen = rows.filter((r) => sel.includes(r.id));
    try {
      await exportCsv({ entity: noun[1] === "companies" ? "companies" : "people", name: `${noun[1]}-${today}.csv`, rows: csvRows(chosen, cols, env), view: view?.name, separator });
    } catch (e) {
      toast.toast({ tone: "error", text: `The ${noun[1]} were not exported. ${errorText(e)}` });
    }
  };

  // Export CSV writes the separator the workspace's locale expects in a
  // spreadsheet; the other one is offered next to it.
  const sepDefault = csvSeparator();
  const sepOther: "," | ";" = sepDefault === "," ? ";" : ",";
  const csvActions: BulkAction[] = [
    { id: "csv", label: "Export CSV", icon: "file", run: (sel) => void exportCSV(sel, sepDefault) },
    { id: "csv-other", label: sepOther === ";" ? "Export CSV with semicolons" : "Export CSV with commas", icon: "file", run: (sel) => void exportCSV(sel, sepOther) },
  ];
  const bulkActions: BulkAction[] = canWrite
    ? [
        {
          id: "owner",
          label: "Owner",
          icon: "person",
          run: (sel) => setBulk({ kind: "owner", ids: sel }),
        },
        {
          id: "segment",
          label: "Segment",
          icon: "flag",
          run: (sel) => setBulk({ kind: "segment", ids: sel }),
        },
        {
          id: "tier",
          label: "Tier",
          icon: "star",
          run: (sel) => setBulk({ kind: "tier", ids: sel }),
        },
        {
          id: "add_tags",
          label: "Add tags",
          icon: "plus",
          run: (sel) => setBulk({ kind: "add_tags", ids: sel }),
        },
        {
          id: "remove_tags",
          label: "Remove tags",
          icon: "x",
          run: (sel) => setBulk({ kind: "remove_tags", ids: sel }),
        },
        ...csvActions,
      ]
    : [];

  const tagOptions = useMemo(() => optionsOf(((list.rows ?? []) as (AccountRow | ContactRow)[]).flatMap((r) => r.tags)), [list.rows]);
  const ownerOptions = useMemo(() => optionsOf(owners), [owners]);

  const nav = peek ? peekNeighbours(ids, peek) : null;
  const openPeek = (id: string | undefined) => setQuery({ peek: id });

  let body: ReactNode;
  if (cfgError || list.error) {
    body = <ErrorState text={`The ${noun[1]} could not be loaded: ${cfgError ?? list.error}`} code={cfgError ? undefined : list.errorCode} onRetry={() => void (cfgError ? reloadCfg() : list.reload())} />;
  } else if (!cfg || !list.rows) {
    body = (
      <div className="ui-datatable" aria-busy="true">
        <Skeleton shape="row" columns={6} delay={0} />
      </div>
    );
  } else {
    body = (
      <DataTable
        noun={noun}
        icon={entity}
        columns={columns}
        rows={rows}
        env={env}
        views={views}
        activeView={viewId}
        onActiveViewChange={(id) => {
          setActiveView(id);
          setQuery({ view: id });
        }}
        onViewsChange={setViews}
        pinned="name"
        onShownChange={setShownIds}
        openRow={peek}
        onOpen={(id, { full }) => (full ? navigate(crmHref(TAB[entity], id)) : openPeek(id))}
        onCellChange={onCellChange}
        onCreateOption={(_key, label) => ({ value: label, label })}
        onNew={canWrite ? () => setCreating(true) : undefined}
        toolbarEnd={
          <>
            <DuplicatesLink kind={entity} />
            {canWrite && (
              <a
                className="ui-btn ui-btn-small ui-btn-ghost"
                href={routeHref({ view: "import", query: {} })}
                onClick={(e) => {
                  e.preventDefault();
                  navigate(routeHref({ view: "import", query: {} }));
                }}
              >
                Import CSV
              </a>
            )}
          </>
        }
        bulkActions={bulkActions}
        height={height}
      />
    );
  }

  return (
    <div className="crm-page crm-list" data-fb={`crm.${TAB[entity]}`} ref={tableRef}>
      {body}
      {peek && nav && (
        <PeekPanel
          label={entity === "company" ? "Company" : "Person"}
          title={(rows.find((r) => r.id === peek)?.values.name as string | undefined) ?? ""}
          position={nav.position}
          onClose={() => openPeek(undefined)}
          onPrev={nav.prev ? () => openPeek(nav.prev) : undefined}
          onNext={nav.next ? () => openPeek(nav.next) : undefined}
          onExpand={() => navigate(crmHref(TAB[entity], peek))}
        >
          {entity === "company" ? <CompanyRecordView key={peek} id={peek} mode="peek" onChanged={() => void refreshRow(peek)} /> : <PersonRecordView key={peek} id={peek} mode="peek" onChanged={() => void refreshRow(peek)} />}
        </PeekPanel>
      )}
      {bulk && (
        <BulkDialog
          kind={bulk.kind}
          count={bulk.ids.length}
          noun={bulk.ids.length === 1 ? noun[0] : noun[1]}
          owners={ownerOptions}
          tags={tagOptions}
          entity={entity}
          onApply={(v) => void runBulk(bulk.kind, bulk.ids, v)}
          onClose={() => setBulk(null)}
        />
      )}
      {creating && (
        <NewRecordDialog
          entity={entity}
          companies={companyOptions}
          onClose={() => setCreating(false)}
          onCreated={(id) => {
            setCreating(false);
            void list.reload().then(() => openPeek(id));
          }}
        />
      )}
    </div>
  );
}
