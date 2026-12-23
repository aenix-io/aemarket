// The CRM's settings (admins only, /crm/settings): pipelines and their
// stages, custom fields of companies, people and deals, the managed lists
// (lost reasons, deal types, sources, products), where each category's
// deals start, and the CRM's own mail (the service mailbox and reminders).

import { useEffect, useMemo, useState, type DragEvent } from "react";

import { useSales } from "../context";
import { segmentLabel } from "../kinds";
import { Icon } from "../ui/icons";
import { Modal } from "../ui/Overlay";
import { Chip, EmptyState, ErrorState, Skeleton, Tabs, tabPanelProps } from "../ui/primitives";
import { Select } from "../ui/Select";
import { usePendingDeletes, useToast } from "../ui/Toast";
import { useUnsavedChanges } from "../ui/Unsaved";
import { TYPE_LABEL } from "../ui/fields";
import { FIELD_TYPES, HUES, type FieldDef, type FieldType, type Option } from "../ui/types";
import { HelpTip } from "../HelpTip";
import { crmApi, type StageInput } from "./accountsApi";
import { errorText, reloadConfig, useCrmConfig } from "./hooks";
import { DuplicatesList } from "./Merge";
import { ActivitySection, StatusSection, TrashSection } from "./Ops";
import { TemplatesSection } from "./TemplatesSettings";
import type { Billing, CRMConfigView, CRMMailbox, CRMTarget, Entity, Lists, Pipeline, Product, StageKind } from "./types";

import { SECTIONS, type Section } from "./settingsSections";
export type { Section };

const KIND_LABEL: Record<StageKind, string> = {
  open: "Working",
  won: "Won",
  lost: "Lost",
};

/** move returns the list with item i moved to j. */
export function move<T>(list: T[], i: number, j: number): T[] {
  if (i === j || i < 0 || j < 0 || i >= list.length || j >= list.length) {
    return list;
  }
  const out = list.slice();
  const [x] = out.splice(i, 1);
  out.splice(j, 0, x);
  return out;
}

/** useSaver runs a save, reloads the configuration and reports. */
function useSaver() {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const run = async (what: string, f: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true);
    try {
      await f();
      await reloadConfig();
      toast.toast({ text: `${what} saved.`, tone: "success", ms: 2500 });
      return true;
    } catch (e) {
      toast.toast({
        text: `${what} not saved: ${errorText(e)}`,
        tone: "error",
      });
      return false;
    } finally {
      setBusy(false);
    }
  };
  return { busy, run };
}

/** DragRow: one row of a list reordered by dragging or by the arrow buttons. */
function useDragList<T>(items: T[], onChange: (next: T[]) => void) {
  const [from, setFrom] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);
  return (i: number) => ({
    draggable: true,
    className: over === i && from !== null && from !== i ? "crm-drag-over" : undefined,
    onDragStart: (e: DragEvent) => {
      setFrom(i);
      e.dataTransfer.effectAllowed = "move";
    },
    onDragOver: (e: DragEvent) => {
      e.preventDefault();
      setOver(i);
    },
    onDragEnd: () => {
      setFrom(null);
      setOver(null);
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault();
      if (from !== null) {
        onChange(move(items, from, i));
      }
      setFrom(null);
      setOver(null);
    },
  });
}

function MoveButtons({ i, n, label, onMove }: { i: number; n: number; label: string; onMove: (j: number) => void }) {
  return (
    <span className="crm-move">
      <button type="button" className="ui-icon-btn" aria-label={`Move ${label} up`} disabled={i === 0} onClick={() => onMove(i - 1)}>
        <Icon name="chevron-up" size={14} />
      </button>
      <button type="button" className="ui-icon-btn" aria-label={`Move ${label} down`} disabled={i === n - 1} onClick={() => onMove(i + 1)}>
        <Icon name="chevron-down" size={14} />
      </button>
    </span>
  );
}

// ---------- pipelines ----------

interface StageDraft {
  key: string;
  id?: string;
  name: string;
  probability: string;
  rotting_days: string;
  kind: StageKind;
}

function draftOf(p: Pipeline): StageDraft[] {
  return p.stages.map((s) => ({
    key: s.id,
    id: s.id,
    name: s.name,
    probability: String(s.probability ?? 0),
    rotting_days: s.rotting_days ? String(s.rotting_days) : "",
    kind: s.kind ?? "open",
  }));
}

/** stageInputs checks a pipeline's stage drafts and makes the request. */
export function stageInputs(stages: StageDraft[]): {
  stages?: StageInput[];
  error?: string;
} {
  if (stages.length === 0) {
    return { error: "A pipeline needs at least one stage." };
  }
  const out: StageInput[] = [];
  for (const s of stages) {
    const name = s.name.trim();
    if (!name) {
      return { error: "Every stage needs a name." };
    }
    const prob = s.probability.trim() === "" ? 0 : Number(s.probability);
    if (!Number.isInteger(prob) || prob < 0 || prob > 100) {
      return {
        error: `The probability of ${name} must be a whole number from 0 to 100.`,
      };
    }
    const rot = s.rotting_days.trim() === "" ? 0 : Number(s.rotting_days);
    if (!Number.isInteger(rot) || rot < 0) {
      return {
        error: `The rotting days of ${name} must be a whole number, 0 or more.`,
      };
    }
    out.push({
      id: s.id,
      name,
      probability: prob,
      rotting_days: rot,
      kind: s.kind,
    });
  }
  return { stages: out };
}

function PipelineEditor({ p, cfg, defaultOpen }: { p: Pipeline; cfg: CRMConfigView; defaultOpen: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  const saver = useSaver();
  const [name, setName] = useState(p.name);
  const [stages, setStages] = useState<StageDraft[]>(() => draftOf(p));
  const [error, setError] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const toast = useToast();
  useEffect(() => {
    setName(p.name);
    setStages(draftOf(p));
  }, [p]);
  const counts = cfg.deal_counts[p.id] ?? {};
  const total = counts[""] ?? 0;
  const dirty = name !== p.name || JSON.stringify(stages.map(({ key: _k, ...s }) => s)) !== JSON.stringify(draftOf(p).map(({ key: _k, ...s }) => s));
  const drag = useDragList(stages, setStages);
  const set = (i: number, patch: Partial<StageDraft>) => setStages((ss) => ss.map((s, j) => (j === i ? { ...s, ...patch } : s)));

  const save = async (): Promise<boolean> => {
    const r = stageInputs(stages);
    if (r.error) {
      setError(r.error);
      return false;
    }
    if (!name.trim()) {
      setError("A pipeline needs a name.");
      return false;
    }
    setError(null);
    return saver.run(`Pipeline ${name.trim()}`, () => crmApi.updatePipeline(p.id, { name: name.trim(), stages: r.stages }));
  };
  useUnsavedChanges(dirty, {
    label: `Pipeline ${p.name}`,
    save,
    discard: () => {
      setName(p.name);
      setStages(draftOf(p));
    },
  });

  return (
    <section className={`crm-set-card${p.archived ? " crm-archived" : ""}`} aria-label={p.name}>
      <header className="crm-set-card-head">
        <button type="button" className="ui-icon-btn" aria-expanded={open} aria-label={`${open ? "Collapse" : "Expand"} ${p.name}`} onClick={() => setOpen((o) => !o)}>
          <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
        </button>
        <input className="ui-input crm-set-title" aria-label="Pipeline name" value={name} onChange={(e) => setName(e.target.value)} />
        <span className="ui-faint ui-tnum">
          {p.stages.length} stages · {total === 1 ? "1 deal" : `${total} deals`}
        </span>
        {p.archived && <Chip hue="gray">Archived</Chip>}
        <span className="ui-toolbar-gap" />
        <label className="ui-form-check">
          <input
            type="checkbox"
            checked={p.kind === "cfp"}
            disabled={saver.busy}
            onChange={(e) => void saver.run(`Pipeline ${p.name}`, () => crmApi.updatePipeline(p.id, { kind: e.target.checked ? "cfp" : "sales" }))}
          />
          Call for papers
          <HelpTip id="settings.pipeline.cfp" />
        </label>
        <button
          type="button"
          className="ui-btn ui-btn-small ui-btn-ghost"
          disabled={saver.busy}
          onClick={() => void saver.run(p.archived ? `Pipeline ${p.name}` : `Pipeline ${p.name}`, () => crmApi.updatePipeline(p.id, { archived: !p.archived }))}
        >
          {p.archived ? "Restore" : "Archive"}
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={total > 0} title={total > 0 ? "Move its deals or archive it instead" : undefined} onClick={() => setConfirmDelete(true)}>
          Delete
        </button>
      </header>
      {(open || dirty) && (
        <>
          <table className="crm-set-table">
            <thead>
              <tr>
                <th aria-label="Order" />
                <th>Stage</th>
                <th>Kind</th>
                <th className="ui-num">Probability, %</th>
                <th className="ui-num">Rotting after, days</th>
                <th className="ui-num">Deals</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {stages.map((s, i) => {
                const n = s.id ? (counts[s.id] ?? 0) : 0;
                return (
                  <tr key={s.key} {...drag(i)}>
                    <td className="crm-grip">
                      <Icon name="drag" size={14} className="ui-faint" />
                      <MoveButtons i={i} n={stages.length} label={s.name || "the stage"} onMove={(j) => setStages(move(stages, i, j))} />
                    </td>
                    <td>
                      <input className="ui-input ui-input-small" aria-label="Stage name" value={s.name} onChange={(e) => set(i, { name: e.target.value })} />
                    </td>
                    <td>
                      <select
                        className="ui-input ui-input-small"
                        aria-label={`Kind of ${s.name}`}
                        value={s.kind}
                        onChange={(e) =>
                          set(i, {
                            kind: e.target.value as StageKind,
                            probability: e.target.value === "won" ? "100" : e.target.value === "lost" ? "0" : s.probability,
                          })
                        }
                      >
                        {(Object.keys(KIND_LABEL) as StageKind[]).map((k) => (
                          <option key={k} value={k}>
                            {KIND_LABEL[k]}
                          </option>
                        ))}
                      </select>
                    </td>
                    <td className="ui-num">
                      <input
                        className="ui-input ui-input-small ui-tnum crm-num"
                        inputMode="numeric"
                        aria-label={`Probability of ${s.name}`}
                        value={s.probability}
                        onChange={(e) =>
                          set(i, {
                            probability: e.target.value.replace(/\D/g, ""),
                          })
                        }
                      />
                    </td>
                    <td className="ui-num">
                      <input
                        className="ui-input ui-input-small ui-tnum crm-num"
                        inputMode="numeric"
                        aria-label={`Rotting days of ${s.name}`}
                        placeholder="never"
                        value={s.rotting_days}
                        onChange={(e) =>
                          set(i, {
                            rotting_days: e.target.value.replace(/\D/g, ""),
                          })
                        }
                      />
                    </td>
                    <td className="ui-num ui-tnum">{n}</td>
                    <td>
                      <button
                        type="button"
                        className="ui-icon-btn"
                        aria-label={`Remove ${s.name}`}
                        disabled={n > 0}
                        title={n > 0 ? "Move its deals to another stage first" : undefined}
                        onClick={() => setStages(stages.filter((_, j) => j !== i))}
                      >
                        <Icon name="trash" size={14} />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          <div className="crm-set-actions">
            <button
              type="button"
              className="ui-btn ui-btn-small"
              onClick={() =>
                setStages([
                  ...stages,
                  {
                    key: `new-${Date.now()}`,
                    name: "",
                    probability: "50",
                    rotting_days: "",
                    kind: "open",
                  },
                ])
              }
            >
              <Icon name="plus" size={14} /> Add stage
            </button>
            {error && (
              <span className="ui-field-error" role="alert">
                {error}
              </span>
            )}
            <span className="ui-toolbar-gap" />
            {dirty && (
              <button
                type="button"
                className="ui-btn ui-btn-small ui-btn-ghost"
                onClick={() => {
                  setName(p.name);
                  setStages(draftOf(p));
                  setError(null);
                }}
              >
                Discard
              </button>
            )}
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty || saver.busy} onClick={() => void save()}>
              Save pipeline
            </button>
          </div>
        </>
      )}
      {confirmDelete && (
        <Modal
          open
          onClose={() => setConfirmDelete(false)}
          title={`Delete ${p.name}`}
          width={420}
          footer={
            <>
              <button type="button" className="ui-btn ui-btn-ghost" onClick={() => setConfirmDelete(false)}>
                Cancel
              </button>
              <button
                type="button"
                className="ui-btn ui-btn-danger"
                onClick={() => {
                  setConfirmDelete(false);
                  toast.remove({ name: `Pipeline ${p.name}`, key: `pipeline:${p.id}`, hide: () => {}, restore: () => {}, commit: () => crmApi.deletePipeline(p.id).then(() => reloadConfig()) });
                }}
              >
                Delete pipeline
              </button>
            </>
          }
        >
          <p className="crm-dialog-text">The pipeline and its {p.stages.length} stages are removed. It holds no deals.</p>
        </Modal>
      )}
    </section>
  );
}

function Pipelines({ cfg }: { cfg: CRMConfigView }) {
  const saver = useSaver();
  const [showArchived, setShowArchived] = useState(false);
  const all = useMemo(() => cfg.config.pipelines.slice().sort((a, b) => (a.order ?? 0) - (b.order ?? 0)), [cfg]);
  const pending = usePendingDeletes();
  const shown = all.filter((p) => (showArchived || !p.archived) && !pending.has(`pipeline:${p.id}`));
  const archived = all.length - all.filter((p) => !p.archived).length;
  const reorder = async (next: Pipeline[]) => {
    await saver.run("Pipeline order", async () => {
      for (let i = 0; i < next.length; i++) {
        if ((next[i].order ?? 0) !== i) {
          await crmApi.updatePipeline(next[i].id, { order: i });
        }
      }
    });
  };
  return (
    <div className="crm-set-section">
      <div className="crm-set-toolbar">
        <button
          type="button"
          className="ui-btn ui-btn-small ui-btn-primary"
          disabled={saver.busy}
          onClick={() =>
            void saver.run("New pipeline", () =>
              crmApi.createPipeline({
                name: "New pipeline",
                order: all.length,
                stages: [
                  { name: "Qualified", probability: 10, kind: "open" },
                  { name: "Proposal", probability: 50, kind: "open" },
                  { name: "Won", probability: 100, kind: "won" },
                  { name: "Lost", probability: 0, kind: "lost" },
                ],
              }),
            )
          }
        >
          <Icon name="plus" size={14} /> New pipeline
        </button>
        {archived > 0 && (
          <label className="ui-form-check">
            <input type="checkbox" checked={showArchived} onChange={(e) => setShowArchived(e.target.checked)} />
            Show {archived} archived
          </label>
        )}
      </div>
      <ol className="crm-set-order" aria-label="The pipelines in order">
        {shown.map((p) => {
          const i = all.indexOf(p);
          return (
            <li key={p.id}>
              <MoveButtons i={i} n={all.length} label={p.name} onMove={(j) => void reorder(move(all, i, j))} />
              <PipelineEditor p={p} cfg={cfg} defaultOpen={false} />
            </li>
          );
        })}
      </ol>
    </div>
  );
}

// ---------- fields ----------

const ENTITY_LABEL: Record<Entity, string> = {
  company: "Companies",
  person: "People",
  deal: "Deals",
};

function OptionsEditor({ options, use, onChange }: { options: Option[]; use: Record<string, number>; onChange: (o: Option[]) => void }) {
  const drag = useDragList(options, onChange);
  const set = (i: number, patch: Partial<Option>) => onChange(options.map((o, j) => (j === i ? { ...o, ...patch } : o)));
  return (
    <div className="crm-options">
      <ul className="crm-list-plain">
        {options.map((o, i) => {
          const n = use[o.value] ?? 0;
          return (
            <li key={`${o.value}-${i}`} {...drag(i)} className={`crm-option ${drag(i).className ?? ""}`}>
              <Icon name="drag" size={14} className="ui-faint" />
              <select className="ui-input ui-input-small crm-hue" aria-label={`Color of ${o.label}`} value={o.color ?? "gray"} data-hue={o.color ?? "gray"} onChange={(e) => set(i, { color: e.target.value })}>
                {HUES.map((h) => (
                  <option key={h} value={h}>
                    {h[0].toUpperCase() + h.slice(1)}
                  </option>
                ))}
              </select>
              <input
                className="ui-input ui-input-small"
                aria-label="Option"
                value={o.label}
                onChange={(e) =>
                  set(
                    i,
                    n > 0
                      ? { label: e.target.value }
                      : {
                          label: e.target.value,
                          value: o.value.startsWith("new-") || !o.value ? e.target.value.trim() : o.value,
                        },
                  )
                }
              />
              <span className="ui-faint ui-tnum crm-option-use">{n > 0 ? `${n} ${n === 1 ? "record" : "records"}` : ""}</span>
              <button type="button" className="ui-icon-btn" aria-label={`Remove ${o.label}`} disabled={n > 0} title={n > 0 ? "Records hold this option" : undefined} onClick={() => onChange(options.filter((_, j) => j !== i))}>
                <Icon name="trash" size={14} />
              </button>
            </li>
          );
        })}
      </ul>
      <button type="button" className="ui-btn ui-btn-small" onClick={() => onChange([...options, { value: "", label: "", color: HUES[options.length % HUES.length] }])}>
        <Icon name="plus" size={14} /> Add option
      </button>
    </div>
  );
}

function FieldDialog({ entity, def, cfg, onClose }: { entity: Entity; def: FieldDef | null; cfg: CRMConfigView; onClose: () => void }) {
  const saver = useSaver();
  const [label, setLabel] = useState(def?.label ?? "");
  const [type, setType] = useState<FieldType>(def?.type ?? "text");
  const [help, setHelp] = useState(def?.help ?? "");
  const [required, setRequired] = useState(!!def?.required);
  const [options, setOptions] = useState<Option[]>(def?.options ?? []);
  const [error, setError] = useState<string | null>(null);
  const use = cfg.option_use[entity]?.[def?.key ?? ""] ?? {};
  const hasOptions = type === "select" || type === "multiselect";
  const save = async () => {
    if (!label.trim()) {
      setError("A field needs a label.");
      return;
    }
    const opts = options.map((o) => ({
      ...o,
      label: o.label.trim(),
      value: (o.value || o.label).trim(),
    }));
    if (hasOptions && (opts.length === 0 || opts.some((o) => !o.label))) {
      setError("A choice field needs options, each with a name.");
      return;
    }
    const body = {
      label: label.trim(),
      help: help.trim(),
      required,
      options: hasOptions ? opts : undefined,
    };
    const ok = await saver.run(`Field ${label.trim()}`, () => (def ? crmApi.updateField(entity, def.key, body) : crmApi.createField(entity, { ...body, type })));
    if (ok) {
      onClose();
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={def ? `Edit ${def.label}` : `New field of ${ENTITY_LABEL[entity].toLowerCase()}`}
      width={520}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={saver.busy} onClick={() => void save()}>
            {def ? "Save field" : "Create field"}
          </button>
        </>
      }
    >
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="ui-form-row">
          <span>Label</span>
          <input className="ui-input" data-autofocus value={label} onChange={(e) => setLabel(e.target.value)} />
        </label>
        <label className="ui-form-row">
          <span>Type</span>
          <select className="ui-input" value={type} disabled={!!def} title={def ? "The type of a field with values stays as it is" : undefined} onChange={(e) => setType(e.target.value as FieldType)}>
            {FIELD_TYPES.map((t) => (
              <option key={t} value={t}>
                {TYPE_LABEL[t]}
              </option>
            ))}
          </select>
        </label>
        <label className="ui-form-row">
          <span>Help</span>
          <input className="ui-input" value={help} onChange={(e) => setHelp(e.target.value)} placeholder="Shown under the field" />
        </label>
        <label className="ui-form-check">
          <input type="checkbox" checked={required} onChange={(e) => setRequired(e.target.checked)} />
          Required
        </label>
        {hasOptions && (
          <div className="ui-form-row">
            <span>Options</span>
            <OptionsEditor options={options} use={use} onChange={setOptions} />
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

function Fields({ cfg }: { cfg: CRMConfigView }) {
  const saver = useSaver();
  const [entity, setEntity] = useState<Entity>("company");
  const [editing, setEditing] = useState<FieldDef | "new" | null>(null);
  const [query, setQuery] = useState("");
  const [showArchived, setShowArchived] = useState(false);
  const all = cfg.config.fields.filter((f) => f.entity === entity);
  const q = query.trim().toLowerCase();
  const toast = useToast();
  const pending = usePendingDeletes();
  const shown = all.filter((f) => (showArchived || !f.archived) && !pending.has(`field:${entity}:${f.key}`) && (!q || f.label.toLowerCase().includes(q) || f.key.includes(q)));
  const use = cfg.field_use[entity] ?? {};
  const archived = all.filter((f) => f.archived).length;
  return (
    <div className="crm-set-section">
      <Tabs
        label="Entity"
        idBase="crm-fields"
        items={(Object.keys(ENTITY_LABEL) as Entity[]).map((e) => ({
          id: e,
          label: ENTITY_LABEL[e],
          count: cfg.config.fields.filter((f) => f.entity === e && !f.archived).length,
        }))}
        value={entity}
        onChange={(e) => setEntity(e as Entity)}
      />
      <div {...tabPanelProps("crm-fields", entity)}>
        <div className="crm-set-toolbar">
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => setEditing("new")}>
            <Icon name="plus" size={14} /> New field
          </button>
          <label className="ui-search-inline">
            <Icon name="search" size={14} />
            <input className="ui-input ui-input-bare" aria-label="Find a field" placeholder="Find a field" value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
          {archived > 0 && (
            <label className="ui-form-check">
              <input type="checkbox" checked={showArchived} onChange={(e) => setShowArchived(e.target.checked)} />
              Show {archived} archived
            </label>
          )}
        </div>
        {shown.length === 0 ? (
          <EmptyState icon="columns" text={q ? "No field matches this name." : `${ENTITY_LABEL[entity]} have no custom fields yet.`} />
        ) : (
          <table className="crm-set-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Type</th>
                <th>Options</th>
                <th className="ui-num">Records with a value</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {shown.map((f) => {
                const n = use[f.key] ?? 0;
                return (
                  <tr key={f.key} className={f.archived ? "crm-archived" : undefined}>
                    <td>
                      <button type="button" className="ui-link-btn" onClick={() => setEditing(f)}>
                        {f.label}
                      </button>
                      {f.required && <span className="ui-faint"> · required</span>}
                      {f.archived && <Chip hue="gray">Archived</Chip>}
                    </td>
                    <td>{TYPE_LABEL[f.type]}</td>
                    <td>
                      <div className="crm-set-options">
                        {(f.options ?? []).slice(0, 6).map((o) => (
                          <Chip key={o.value} hue={o.color}>
                            {o.label}
                          </Chip>
                        ))}
                        {(f.options?.length ?? 0) > 6 && <span className="ui-faint">and {(f.options?.length ?? 0) - 6} more</span>}
                      </div>
                    </td>
                    <td className="ui-num ui-tnum">{n}</td>
                    <td className="crm-row-actions">
                      <button
                        type="button"
                        className="ui-btn ui-btn-small ui-btn-ghost"
                        disabled={saver.busy}
                        onClick={() =>
                          void saver.run(`Field ${f.label}`, () =>
                            crmApi.updateField(entity, f.key, {
                              archived: !f.archived,
                            }),
                          )
                        }
                      >
                        {f.archived ? "Restore" : "Archive"}
                      </button>
                      <button
                        type="button"
                        className="ui-icon-btn"
                        aria-label={`Delete ${f.label}`}
                        disabled={n > 0 || saver.busy}
                        title={n > 0 ? "Records hold a value: archive the field instead" : undefined}
                        onClick={() => toast.remove({ name: `Field ${f.label}`, key: `field:${entity}:${f.key}`, hide: () => {}, restore: () => {}, commit: () => crmApi.deleteField(entity, f.key).then(() => reloadConfig()) })}
                      >
                        <Icon name="trash" size={14} />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>
      {editing && <FieldDialog key={editing === "new" ? "new" : editing.key} entity={entity} def={editing === "new" ? null : editing} cfg={cfg} onClose={() => setEditing(null)} />}
    </div>
  );
}

// ---------- lists ----------

type StringList = "lost_reasons" | "deal_types" | "sources";

const LIST_TITLE: Record<StringList, string> = {
  lost_reasons: "Lost reasons",
  deal_types: "Deal types",
  sources: "Sources",
};
const LIST_HELP: Record<StringList, string> = {
  lost_reasons: "Offered when a deal is marked lost.",
  deal_types: "What kind of business a deal is, such as new business or a renewal.",
  sources: "Where a deal or a lead came from.",
};

function StringListEditor({ which, lists }: { which: StringList; lists: Lists }) {
  const saver = useSaver();
  const [items, setItems] = useState<string[]>(lists[which] ?? []);
  const [adding, setAdding] = useState("");
  useEffect(() => setItems(lists[which] ?? []), [lists, which]);
  const drag = useDragList(items, setItems);
  const dirty = JSON.stringify(items) !== JSON.stringify(lists[which] ?? []);
  const saveList = () =>
    saver.run(LIST_TITLE[which], () =>
      crmApi.putLists({
        ...lists,
        [which]: items.map((x) => x.trim()).filter(Boolean),
      }),
    );
  useUnsavedChanges(dirty, { label: LIST_TITLE[which], save: saveList, discard: () => setItems(lists[which] ?? []) });
  const add = () => {
    const v = adding.trim();
    if (v && !items.some((x) => x.toLowerCase() === v.toLowerCase())) {
      setItems([...items, v]);
    }
    setAdding("");
  };
  return (
    <section className="crm-set-card" aria-label={LIST_TITLE[which]}>
      <h3 className="crm-set-card-title">{LIST_TITLE[which]}</h3>
      <p className="ui-faint">{LIST_HELP[which]}</p>
      <ul className="crm-list-plain crm-strings">
        {items.map((x, i) => (
          <li key={`${x}-${i}`} {...drag(i)}>
            <Icon name="drag" size={14} className="ui-faint" />
            <input className="ui-input ui-input-small" aria-label={`${LIST_TITLE[which]}: item ${i + 1}`} value={x} onChange={(e) => setItems(items.map((y, j) => (j === i ? e.target.value : y)))} />
            <MoveButtons i={i} n={items.length} label={x} onMove={(j) => setItems(move(items, i, j))} />
            <button type="button" className="ui-icon-btn" aria-label={`Remove ${x}`} onClick={() => setItems(items.filter((_, j) => j !== i))}>
              <Icon name="trash" size={14} />
            </button>
          </li>
        ))}
      </ul>
      <div className="crm-set-actions">
        <input
          className="ui-input ui-input-small"
          aria-label={`New item of ${LIST_TITLE[which].toLowerCase()}`}
          placeholder="Add an item"
          value={adding}
          onChange={(e) => setAdding(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              add();
            }
          }}
        />
        <button type="button" className="ui-btn ui-btn-small" onClick={add} disabled={!adding.trim()}>
          Add
        </button>
        <span className="ui-toolbar-gap" />
        <button
          type="button"
          className="ui-btn ui-btn-small ui-btn-primary"
          disabled={!dirty || saver.busy}
          onClick={() => void saveList()}
        >
          Save
        </button>
      </div>
    </section>
  );
}

const BILLING_LABEL: Record<Billing, string> = {
  one_time: "One time",
  monthly: "Monthly",
  annual: "Annual",
};

interface ProductDraft {
  name: string;
  price: string;
  currency: string;
  billing: Billing | "";
}

function productDrafts(ps: Product[]): ProductDraft[] {
  return ps.map((p) => ({
    name: p.name,
    price: p.price !== undefined ? String(p.price) : "",
    currency: p.currency ?? "",
    billing: p.billing ?? "",
  }));
}

/** productsOf checks the product drafts and makes the list. */
export function productsOf(ds: ProductDraft[]): {
  products?: Product[];
  error?: string;
} {
  const out: Product[] = [];
  for (const d of ds) {
    const name = d.name.trim();
    if (!name) {
      return { error: "Every product needs a name." };
    }
    const p: Product = { name };
    if (d.price.trim()) {
      const n = Number(d.price.replace(",", "."));
      if (!Number.isFinite(n) || n < 0) {
        return { error: `The price of ${name} must be a number, 0 or more.` };
      }
      p.price = n;
    }
    const cur = d.currency.trim().toUpperCase();
    if (cur) {
      if (!/^[A-Z]{3}$/.test(cur)) {
        return {
          error: `The currency of ${name} must be a three-letter code such as EUR.`,
        };
      }
      p.currency = cur;
    }
    if (d.billing) {
      p.billing = d.billing;
    }
    out.push(p);
  }
  return { products: out };
}

function ProductsEditor({ lists, currency }: { lists: Lists; currency: string }) {
  const saver = useSaver();
  const [items, setItems] = useState<ProductDraft[]>(() => productDrafts(lists.products ?? []));
  const [error, setError] = useState<string | null>(null);
  useEffect(() => setItems(productDrafts(lists.products ?? [])), [lists]);
  const dirty = JSON.stringify(items) !== JSON.stringify(productDrafts(lists.products ?? []));
  const set = (i: number, patch: Partial<ProductDraft>) => setItems(items.map((p, j) => (j === i ? { ...p, ...patch } : p)));
  const save = async (): Promise<boolean> => {
    const r = productsOf(items);
    if (r.error) {
      setError(r.error);
      return false;
    }
    setError(null);
    return saver.run("Products", () => crmApi.putLists({ ...lists, products: r.products! }));
  };
  useUnsavedChanges(dirty, { label: "Products", save, discard: () => setItems(productDrafts(lists.products ?? [])) });
  return (
    <section className="crm-set-card" aria-label="Products">
      <h3 className="crm-set-card-title">Products</h3>
      <p className="ui-faint">The line items of a deal. A product without a currency is priced in {currency}.</p>
      {items.length > 0 && (
        <table className="crm-set-table">
          <thead>
            <tr>
              <th>Product</th>
              <th className="ui-num">Price</th>
              <th>Currency</th>
              <th>Billing</th>
              <th aria-label="Actions" />
            </tr>
          </thead>
          <tbody>
            {items.map((p, i) => (
              <tr key={i}>
                <td>
                  <input className="ui-input ui-input-small" aria-label="Product name" value={p.name} onChange={(e) => set(i, { name: e.target.value })} />
                </td>
                <td className="ui-num">
                  <input className="ui-input ui-input-small ui-tnum crm-num-wide" inputMode="decimal" aria-label={`Price of ${p.name}`} value={p.price} onChange={(e) => set(i, { price: e.target.value })} />
                </td>
                <td>
                  <input className="ui-input ui-input-small crm-cur" aria-label={`Currency of ${p.name}`} placeholder={currency} maxLength={3} value={p.currency} onChange={(e) => set(i, { currency: e.target.value.toUpperCase() })} />
                </td>
                <td>
                  <select className="ui-input ui-input-small" aria-label={`Billing of ${p.name}`} value={p.billing} onChange={(e) => set(i, { billing: e.target.value as Billing | "" })}>
                    <option value="">Not set</option>
                    {(Object.keys(BILLING_LABEL) as Billing[]).map((b) => (
                      <option key={b} value={b}>
                        {BILLING_LABEL[b]}
                      </option>
                    ))}
                  </select>
                </td>
                <td>
                  <button type="button" className="ui-icon-btn" aria-label={`Remove ${p.name}`} onClick={() => setItems(items.filter((_, j) => j !== i))}>
                    <Icon name="trash" size={14} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className="crm-set-actions">
        <button type="button" className="ui-btn ui-btn-small" onClick={() => setItems([...items, { name: "", price: "", currency: "", billing: "" }])}>
          <Icon name="plus" size={14} /> Add product
        </button>
        {error && (
          <span className="ui-field-error" role="alert">
            {error}
          </span>
        )}
        <span className="ui-toolbar-gap" />
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty || saver.busy} onClick={() => void save()}>
          Save
        </button>
      </div>
    </section>
  );
}

function ListsSection({ cfg }: { cfg: CRMConfigView }) {
  const lists = cfg.config.lists;
  return (
    <div className="crm-set-section crm-set-grid">
      <StringListEditor which="lost_reasons" lists={lists} />
      <StringListEditor which="deal_types" lists={lists} />
      <StringListEditor which="sources" lists={lists} />
      <ProductsEditor lists={lists} currency={cfg.report_currency} />
      <PipedriveLabels />
    </div>
  );
}

/** PipedriveLabels brings the labels of Pipedrive organizations and persons
 *  over as tags, which the Companies and People lists filter by. */
function PipedriveLabels() {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    try {
      const r = await crmApi.importPipedriveLabels();
      toast.toast({
        text: r.companies + r.people ? `Tags added to ${r.companies} ${r.companies === 1 ? "company" : "companies"} and ${r.people} ${r.people === 1 ? "person" : "people"}.` : "Every Pipedrive label is a tag here already.",
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The labels were not brought from Pipedrive: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="crm-set-card" aria-label="Labels from Pipedrive">
      <h3 className="crm-set-card-title">Labels from Pipedrive</h3>
      <p className="ui-faint">
        Pipedrive labels on organizations and persons, such as Customer or Hot lead, become tags on the matching companies and people. Tags you set here stay; running it again only adds labels that are new.
      </p>
      <div className="crm-set-actions">
        <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void run()}>
          {busy ? "Bringing…" : "Bring labels as tags"}
        </button>
      </div>
    </section>
  );
}

// ---------- targets ----------

function Targets({ cfg }: { cfg: CRMConfigView }) {
  const saver = useSaver();
  const [targets, setTargets] = useState<Record<string, CRMTarget>>(cfg.targets ?? {});
  useEffect(() => setTargets(cfg.targets ?? {}), [cfg]);
  const pipelines = cfg.config.pipelines.filter((p) => !p.archived);
  const dirty = JSON.stringify(targets) !== JSON.stringify(cfg.targets ?? {});
  const saveTargets = () => saver.run("Where deals start", () => crmApi.putTargets(targets));
  useUnsavedChanges(dirty, { label: "Where deals start", save: saveTargets, discard: () => setTargets(cfg.targets ?? {}) });
  const segments = cfg.segments;
  return (
    <div className="crm-set-section">
      <p className="ui-faint crm-set-lead">When someone from a category answers with a meeting or a price request, their deal opens in this pipeline and stage. A category without a pipeline makes a lead instead.</p>
      <table className="crm-set-table">
        <thead>
          <tr>
            <th>Category</th>
            <th>Pipeline</th>
            <th>Stage</th>
          </tr>
        </thead>
        <tbody>
          {segments.map((seg) => {
            const t = targets[seg];
            const p = pipelines.find((x) => x.id === t?.pipeline_id);
            return (
              <tr key={seg}>
                <td>{segmentLabel(seg)}</td>
                <td>
                  <select
                    className="ui-input ui-input-small"
                    aria-label={`Pipeline for ${segmentLabel(seg)}`}
                    value={t?.pipeline_id ?? ""}
                    onChange={(e) => {
                      const next = { ...targets };
                      if (e.target.value) {
                        next[seg] = { pipeline_id: e.target.value };
                      } else {
                        delete next[seg];
                      }
                      setTargets(next);
                    }}
                  >
                    <option value="">None: a lead</option>
                    {pipelines.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                  </select>
                </td>
                <td>
                  {p && (
                    <select
                      className="ui-input ui-input-small"
                      aria-label={`Stage for ${segmentLabel(seg)}`}
                      value={t?.stage_id ?? ""}
                      onChange={(e) =>
                        setTargets({
                          ...targets,
                          [seg]: {
                            pipeline_id: p.id,
                            stage_id: e.target.value || undefined,
                          },
                        })
                      }
                    >
                      <option value="">The first working stage</option>
                      {p.stages
                        .filter((s) => (s.kind ?? "open") === "open")
                        .map((s) => (
                          <option key={s.id} value={s.id}>
                            {s.name}
                          </option>
                        ))}
                    </select>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <div className="crm-set-actions">
        <span className="ui-toolbar-gap" />
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={!dirty || saver.busy} onClick={() => void saveTargets()}>
          Save
        </button>
      </div>
    </div>
  );
}

// ---------- mail ----------

function MailSettings({ cfg }: { cfg: CRMConfigView }) {
  const saver = useSaver();
  const { navigate } = useSales();
  const [boxes, setBoxes] = useState<CRMMailbox[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [mailbox, setMailbox] = useState<string | null>(cfg.settings.service_mailbox || null);
  const [remind, setRemind] = useState(cfg.settings.remind_by_mail);
  const repeatOf = (h?: number) => (h === -1 ? "" : String(h || 24));
  const [repeat, setRepeat] = useState(repeatOf(cfg.settings.form_repeat_hours));
  useEffect(() => {
    setMailbox(cfg.settings.service_mailbox || null);
    setRemind(cfg.settings.remind_by_mail);
    setRepeat(repeatOf(cfg.settings.form_repeat_hours));
  }, [cfg]);
  useEffect(() => {
    crmApi
      .mailboxes()
      .then(setBoxes)
      .catch((e) => setError(errorText(e)));
  }, []);
  const repeatHours = repeat.trim() === "" || repeat.trim() === "0" ? -1 : Number(repeat);
  const repeatBad = !Number.isInteger(repeatHours) || repeatHours < -1 || repeatHours > 720;
  const dirty =
    (mailbox ?? "") !== (cfg.settings.service_mailbox ?? "") || remind !== cfg.settings.remind_by_mail || repeat !== repeatOf(cfg.settings.form_repeat_hours);
  const saveMail = () =>
    saver.run("Mail settings", () =>
      crmApi.putSettings({
        service_mailbox: mailbox ?? "",
        remind_by_mail: remind,
        form_repeat_hours: repeatHours === 24 ? 0 : repeatHours,
      }),
    );
  useUnsavedChanges(dirty, { label: "Mail settings", save: repeatBad ? undefined : saveMail });
  if (error) {
    return <ErrorState text={`The mailboxes could not be loaded: ${error}`} />;
  }
  if (!boxes) {
    return <Skeleton shape="text" count={3} />;
  }
  return (
    <div className="crm-set-section crm-set-narrow">
      <p className="ui-faint crm-set-lead">The service mailbox sends the CRM's own mail: task reminders and form notifications. It is one of the connected mailboxes.</p>
      {boxes.length === 0 ? (
        <EmptyState
          icon="mail"
          text="No mailbox is connected yet. Connect one to send reminders by mail."
          primary={{
            label: "Open mailboxes",
            run: () => navigate("/mailboxes"),
          }}
        />
      ) : (
        <>
          <div className="ui-form-row">
            <span>Service mailbox</span>
            <Select
              label="Service mailbox"
              options={boxes.map((b) => ({
                value: b.id,
                label: b.email ?? b.id,
              }))}
              value={mailbox}
              onChange={(v) => {
                setMailbox(v);
                if (!v) {
                  setRemind(false);
                }
              }}
              clearable
              placeholder="None"
            />
          </div>
          <label className="ui-form-check">
            <input type="checkbox" checked={remind} disabled={!mailbox} onChange={(e) => setRemind(e.target.checked)} />
            Mail each owner a morning reminder of their tasks due today and overdue
          </label>
        </>
      )}
          <div className="ui-form-row">
            <label htmlFor="crm-repeat">Repeat form submissions</label>
            <span>
              <input id="crm-repeat" className={`ui-input${repeatBad ? " ui-invalid" : ""}`} inputMode="numeric" value={repeat} placeholder="Off" onChange={(e) => setRepeat(e.target.value)} style={{ width: 90 }} /> hours
            </span>
          </div>
          <p className={repeatBad ? "ui-field-error" : "ui-faint"}>
            {repeatBad
              ? "Write a whole number of hours from 1 to 720, or leave it empty to turn it off."
              : "When the same person sends the same form again within this time, the answers go to the open deal or lead as a note instead of a new one. Empty turns it off."}
          </p>
          <div className="crm-set-actions">
            <span className="ui-toolbar-gap" />
            <button
              type="button"
              className="ui-btn ui-btn-small ui-btn-primary"
              disabled={!dirty || saver.busy || repeatBad}
              onClick={() => void saveMail()}
            >
              Save
            </button>
          </div>
    </div>
  );
}

/** SettingsSection draws one section of the settings. */
export function SettingsSection({ cfg, section }: { cfg: CRMConfigView; section: Section }) {
  switch (section) {
    case "pipelines":
      return <Pipelines cfg={cfg} />;
    case "fields":
      return <Fields cfg={cfg} />;
    case "lists":
      return <ListsSection cfg={cfg} />;
    case "targets":
      return <Targets cfg={cfg} />;
    case "templates":
      return <TemplatesSection />;
    case "status":
      return <StatusSection />;
    case "duplicates":
      return (
        <div className="crm-set-section">
          <p className="ui-faint crm-set-lead">
            Companies and people that may be the same record: the pairs the Pipedrive import kept apart, and the pairs that share a domain, a name, an email address or a LinkedIn profile now. Merge a pair, or mark it as two different records.
          </p>
          <DuplicatesList />
        </div>
      );
    case "trash":
      return <TrashSection />;
    case "activity":
      return <ActivitySection />;
    default:
      return <MailSettings cfg={cfg} />;
  }
}

/** CrmSettings is the admins' CRM settings screen. */
export function CrmSettings() {
  const { state, route, setQuery } = useSales();
  const { cfg, error, reload } = useCrmConfig();
  const section = (SECTIONS.find((s) => s.id === route.query.section)?.id ?? "pipelines") as Section;
  if (!state.can_admin) {
    return <EmptyState icon="lock" text="Only admins change the CRM's settings. Ask an admin to change a pipeline, a field or a list." />;
  }
  if (error) {
    return <ErrorState text={`The CRM settings could not be loaded: ${error}`} onRetry={() => void reload()} />;
  }
  return (
    <div className="crm-page crm-settings" data-fb="crm.settings">
      <Tabs label="Settings" idBase="crm-set" items={SECTIONS} value={section} onChange={(id) => setQuery({ section: id === "pipelines" ? undefined : id })} />
      <div {...tabPanelProps("crm-set", section)} className="crm-set-body">
        {!cfg ? <Skeleton shape="row" count={6} columns={4} delay={0} /> : <SettingsSection cfg={cfg} section={section} />}
      </div>
    </div>
  );
}

export default CrmSettings;
