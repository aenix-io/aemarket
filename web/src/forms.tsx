// The dialogs that create and edit records: company, person, signal, event,
// "left the company", and the hand-over to Pipedrive.

import { useMemo, useState, type FormEvent, type ReactNode } from "react";

import { salesApi } from "./api";
import { AsyncButton, Dialog, ExternalLink, Field, StageChip } from "./components";
import { useSales } from "./context";
import { HelpTip } from "./HelpTip";
import { EXCLUSION_REASONS, SNOOZE_LENGTHS, SNOOZE_REASONS, postOwnerGuess, shortDate } from "./prep";
import { companyHref, dealUrl, personHref } from "./routes";
import {
  APPEARANCE_FORMATS,
  CHANNEL_OPTIONS,
  CONTENT_KIND_OPTIONS,
  ROLES,
  SEGMENTS,
  SENIORITIES,
  SIGNAL_CATEGORIES,
  PRESENCES,
  presenceLabel,
  EVENT_KINDS,
  EVENT_REGIONS,
  EVENT_ROLES,
  TENDER_PLATFORMS,
  categoryLabel,
  eventKindLabel,
  eventRegionLabel,
  eventRoleLabel,
  urgencyLabel,
  roleLabel,
  segmentLabel,
  seniorityLabel,
} from "./kinds";
import type {
  Company,
  CompanyInput,
  ExclusionReason,
  SnoozeReason,
  ContentInput,
  ContentKind,
  Seniority,
  EventInput,
  EventKind,
  EventRegion,
  EventRole,
  Person,
  Presence,
  PersonInput,
  PushResult,
  Role,
  SalesEvent,
  Segment,
  Signal,
  SignalCategory,
  SignalInput,
} from "./types";

function FormDialog({
  title,
  submitLabel,
  onClose,
  onSubmit,
  children,
  wide,
}: {
  title: string;
  submitLabel: string;
  onClose: () => void;
  onSubmit: () => Promise<boolean>;
  children: ReactNode;
  wide?: boolean;
}) {
  const submit = async () => {
    if (await onSubmit()) {
      onClose();
    }
  };
  const onForm = (e: FormEvent) => {
    e.preventDefault();
    void submit();
  };
  return (
    <Dialog
      title={title}
      onClose={onClose}
      wide={wide}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          <AsyncButton className="btn btn-primary" onClick={submit}>
            {submitLabel}
          </AsyncButton>
        </>
      }
    >
      <form className="sales-form" onSubmit={onForm}>
        {children}
        <button type="submit" hidden />
      </form>
    </Dialog>
  );
}

function owners(companies: Iterable<Company>, me: string): string[] {
  const set = new Set<string>([me]);
  for (const c of companies) {
    if (c.owner) {
      set.add(c.owner);
    }
  }
  return [...set].filter(Boolean).sort();
}

export function CompanyForm({ company, onClose }: { company?: Company; onClose: () => void }) {
  const { run, state, navigate } = useSales();
  const [v, setV] = useState<CompanyInput>({
    name: company?.name ?? "",
    domain: company?.domain ?? "",
    linkedin: company?.linkedin ?? "",
    segment: company?.segment ?? "dream100",
    tier: company?.tier ?? 2,
    owner: company?.owner ?? state.me,
    notes: company?.notes ?? "",
    employees: company?.employees ?? 0,
    revenue_usd: company?.revenue_usd ?? 0,
    industry: company?.industry ?? "",
    country: company?.country ?? "",
  });
  const set = (patch: Partial<CompanyInput>) => setV((o) => ({ ...o, ...patch }));
  const ownerList = owners(state.companies, state.me);
  const submit = async () => {
    if (company) {
      return (await run(() => salesApi.updateCompany(company.id, v))).ok;
    }
    const res = await run(() => salesApi.createCompany(v));
    const id = res.ok ? (res.value as { id?: string } | undefined)?.id : undefined;
    if (id) {
      navigate(companyHref(id));
    }
    return res.ok;
  };
  return (
    <FormDialog title={company ? `Edit ${company.name}` : "Add company"} submitLabel={company ? "Save" : "Add"} onClose={onClose} onSubmit={submit}>
      <Field label="Name">
        <input data-autofocus required value={v.name} onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <Field label="Domain">
        <input value={v.domain} placeholder="example.com" onChange={(e) => set({ domain: e.target.value })} />
      </Field>
      <Field label="LinkedIn" wide>
        <input value={v.linkedin} placeholder="linkedin.com/company/…" onChange={(e) => set({ linkedin: e.target.value })} />
      </Field>
      <Field label="Segment">
        <select value={v.segment} onChange={(e) => set({ segment: e.target.value as Segment })}>
          {SEGMENTS.map((s) => (
            <option key={s} value={s}>
              {segmentLabel(s)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Tier">
        <select value={v.tier} onChange={(e) => set({ tier: Number(e.target.value) })}>
          {[1, 2, 3].map((t) => (
            <option key={t} value={t}>
              Tier {t}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Employees">
        <input type="number" min={0} value={v.employees || ""} onChange={(e) => set({ employees: Number(e.target.value) || 0 })} />
      </Field>
      <Field label="Annual revenue, USD">
        <input type="number" min={0} value={v.revenue_usd || ""} onChange={(e) => set({ revenue_usd: Number(e.target.value) || 0 })} />
      </Field>
      <Field label="Industry">
        <input value={v.industry} onChange={(e) => set({ industry: e.target.value })} />
      </Field>
      <Field label="Country">
        <input value={v.country} onChange={(e) => set({ country: e.target.value })} />
      </Field>
      <Field label="Owner">
        <input list="sales-owners" value={v.owner} onChange={(e) => set({ owner: e.target.value })} />
        <datalist id="sales-owners">
          {ownerList.map((o) => (
            <option key={o} value={o} />
          ))}
        </datalist>
      </Field>
      <Field label="Notes" wide>
        <textarea rows={3} value={v.notes} onChange={(e) => set({ notes: e.target.value })} />
      </Field>
    </FormDialog>
  );
}

export function PersonForm({ person, companyId, onClose }: { person?: Person; companyId?: string; onClose: () => void }) {
  const { run, state, navigate } = useSales();
  const [v, setV] = useState<PersonInput>({
    name: person?.name ?? "",
    title: person?.title ?? "",
    company_id: person ? (person.company_id ?? "") : (companyId ?? ""),
    employer: person?.employer ?? "",
    role: person?.role ?? "",
    linkedin: person?.linkedin ?? "",
    email: person?.email ?? "",
    location: person?.location ?? "",
    owner: person?.owner ?? state.me,
    notes: person?.notes ?? "",
    segment: person?.segment ?? "",
    seniority: person?.seniority ?? "",
  });
  const set = (patch: Partial<PersonInput>) => setV((o) => ({ ...o, ...patch }));
  const companies = useMemo(() => [...state.companies].sort((a, b) => a.name.localeCompare(b.name)), [state.companies]);
  const submit = async () => {
    const body: PersonInput = { ...v, employer: v.company_id ? "" : v.employer };
    if (person) {
      return (await run(() => salesApi.updatePerson(person.id, body))).ok;
    }
    const res = await run(() => salesApi.createPerson(body));
    const id = res.ok ? (res.value as { id?: string } | undefined)?.id : undefined;
    if (id && !companyId) {
      navigate(personHref(id));
    }
    return res.ok;
  };
  return (
    <FormDialog title={person ? `Edit ${person.name}` : "Add person"} submitLabel={person ? "Save" : "Add"} onClose={onClose} onSubmit={submit}>
      <Field label="Name">
        <input data-autofocus required value={v.name} onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <Field label="Title">
        <input value={v.title} onChange={(e) => set({ title: e.target.value })} />
      </Field>
      <Field label="Company">
        <select value={v.company_id} onChange={(e) => set({ company_id: e.target.value })}>
          <option value="">Not tracked</option>
          {companies.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      </Field>
      {!v.company_id && (
        <Field label="Employer">
          <input value={v.employer} onChange={(e) => set({ employer: e.target.value })} />
        </Field>
      )}
      <Field label="Role">
        <select value={v.role} onChange={(e) => set({ role: e.target.value as Role | "" })}>
          <option value="">—</option>
          {ROLES.map((r) => (
            <option key={r} value={r}>
              {roleLabel(r)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Category">
        <select value={v.segment} onChange={(e) => set({ segment: e.target.value as Segment | "" })}>
          <option value="">The company's</option>
          {SEGMENTS.map((s) => (
            <option key={s} value={s}>
              {segmentLabel(s)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Seniority">
        <select value={v.seniority} onChange={(e) => set({ seniority: e.target.value as Seniority | "" })}>
          <option value="">Infer from the title</option>
          {SENIORITIES.map((s) => (
            <option key={s} value={s}>
              {seniorityLabel(s)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="LinkedIn">
        <input value={v.linkedin} placeholder="linkedin.com/in/…" onChange={(e) => set({ linkedin: e.target.value })} />
      </Field>
      <Field label="Email">
        <input type="email" value={v.email} onChange={(e) => set({ email: e.target.value })} />
      </Field>
      <Field label="Location">
        <input value={v.location} onChange={(e) => set({ location: e.target.value })} />
      </Field>
      <Field label="Owner">
        <input value={v.owner} onChange={(e) => set({ owner: e.target.value })} />
      </Field>
      <Field label="Notes" wide>
        <textarea rows={3} value={v.notes} onChange={(e) => set({ notes: e.target.value })} />
      </Field>
    </FormDialog>
  );
}

export function SignalForm({
  signal,
  companyId,
  onClose,
}: {
  signal?: Signal;
  companyId?: string;
  onClose: () => void;
}) {
  const { run, state, today } = useSales();
  const [v, setV] = useState<SignalInput>({
    company_id: signal?.company_id ?? companyId ?? state.companies[0]?.id ?? "",
    person_id: signal?.person_id ?? "",
    person_name: signal?.person_name ?? "",
    category: signal?.category ?? "news",
    format: signal?.format ?? "",
    venue: signal?.venue ?? "",
    title: signal?.title ?? "",
    url: signal?.url ?? "",
    summary: signal?.summary ?? "",
    relevance: signal?.relevance ?? 2,
    at: signal?.at ?? today,
    deadline: signal?.deadline ?? "",
    buyer: signal?.buyer ?? "",
    platform: signal?.platform ?? "",
    notice_id: signal?.notice_id ?? "",
    value: signal?.value ?? "",
    lots: signal?.lots ?? "",
    event_id: signal?.event_id ?? "",
    presence: signal?.presence ?? "attending",
  });
  const set = (patch: Partial<SignalInput>) => setV((o) => ({ ...o, ...patch }));
  const companies = useMemo(() => [...state.companies].sort((a, b) => a.name.localeCompare(b.name)), [state.companies]);
  const people = state.people.filter((p) => p.company_id === v.company_id && !p.alumni);
  const appearance = v.category === "appearance";
  const tender = v.category === "tender";
  const atEvent = v.category === "event" && !!v.event_id;
  const events = useMemo(() => [...state.events].sort((a, b) => b.date.localeCompare(a.date)), [state.events]);
  const submit = async () => {
    const t = (x: string | undefined) => (tender ? x || undefined : undefined);
    const body: SignalInput = {
      ...v,
      company_id: v.company_id || undefined,
      person_id: v.person_id || undefined,
      person_name: v.person_id ? undefined : v.person_name || undefined,
      format: appearance ? v.format || undefined : undefined,
      venue: appearance ? v.venue || undefined : undefined,
      deadline: t(v.deadline),
      buyer: t(v.buyer),
      platform: t(v.platform),
      notice_id: t(v.notice_id),
      value: t(v.value),
      lots: t(v.lots),
      event_id: atEvent ? v.event_id : undefined,
      presence: atEvent ? v.presence : undefined,
    };
    return (await run(() => (signal ? salesApi.updateSignal(signal.id, body) : salesApi.createSignal(body)))).ok;
  };
  return (
    <FormDialog title={signal ? "Edit signal" : "Add signal"} submitLabel={signal ? "Save" : "Add"} onClose={onClose} onSubmit={submit} wide>
      <Field label="Company">
        <select value={v.company_id} onChange={(e) => set({ company_id: e.target.value, person_id: "" })} required={!tender}>
          {tender && <option value="">No tracked company: the buyer below</option>}
          {companies.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Date">
        <input type="date" value={v.at} onChange={(e) => set({ at: e.target.value })} />
      </Field>
      <Field label="Person" help="signal_form.person">
        <select value={v.person_id} onChange={(e) => set({ person_id: e.target.value })}>
          <option value="">Not tracked / none</option>
          {people.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
      </Field>
      {!v.person_id && (
        <Field label="Person name">
          <input value={v.person_name} onChange={(e) => set({ person_name: e.target.value })} />
        </Field>
      )}
      <Field label="Category">
        <select value={v.category} onChange={(e) => set({ category: e.target.value as SignalCategory })}>
          {SIGNAL_CATEGORIES.map((c) => (
            <option key={c} value={c}>
              {categoryLabel(c)}
            </option>
          ))}
        </select>
      </Field>
      {v.category === "event" && (
        <>
          <Field label="At the event">
            <select value={v.event_id} onChange={(e) => set({ event_id: e.target.value })}>
              <option value="">None on record</option>
              {events.map((e) => (
                <option key={e.id} value={e.id}>
                  {e.name} · {e.date}
                </option>
              ))}
            </select>
          </Field>
          {atEvent && (
            <Field label="Presence">
              <select value={v.presence} onChange={(e) => set({ presence: e.target.value as Presence })}>
                {PRESENCES.map((p) => (
                  <option key={p} value={p}>
                    {presenceLabel(p)}
                  </option>
                ))}
              </select>
            </Field>
          )}
        </>
      )}
      <Field label="Urgency" help="signal_form.urgency">
        <select value={v.relevance} onChange={(e) => set({ relevance: Number(e.target.value) })}>
          <option value={3}>{urgencyLabel(3)}</option>
          <option value={2}>{urgencyLabel(2)}</option>
          <option value={1}>{urgencyLabel(1)}</option>
        </select>
      </Field>
      {tender && (
        <>
          <Field label="Buyer">
            <input value={v.buyer} required={!v.company_id} onChange={(e) => set({ buyer: e.target.value })} />
          </Field>
          <Field label="Platform">
            <input value={v.platform} list="sales-tender-platforms" onChange={(e) => set({ platform: e.target.value })} />
            <datalist id="sales-tender-platforms">
              {TENDER_PLATFORMS.map((p) => (
                <option key={p} value={p} />
              ))}
            </datalist>
          </Field>
          <Field label="Notice">
            <input value={v.notice_id} onChange={(e) => set({ notice_id: e.target.value })} />
          </Field>
          <Field label="Deadline">
            <input type="date" value={v.deadline} onChange={(e) => set({ deadline: e.target.value })} />
          </Field>
          <Field label="Value">
            <input value={v.value} placeholder="EUR 2M" onChange={(e) => set({ value: e.target.value })} />
          </Field>
          <Field label="Lots">
            <input value={v.lots} onChange={(e) => set({ lots: e.target.value })} />
          </Field>
        </>
      )}
      {appearance && (
        <>
          <Field label="Format">
            <select value={v.format} onChange={(e) => set({ format: e.target.value })}>
              <option value="">—</option>
              {APPEARANCE_FORMATS.map((f) => (
                <option key={f} value={f}>
                  {f}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Venue">
            <input value={v.venue} onChange={(e) => set({ venue: e.target.value })} />
          </Field>
        </>
      )}
      <Field label="Title" wide>
        <input data-autofocus required={!atEvent} value={v.title} placeholder={atEvent ? "Empty: the presence and the event" : undefined} onChange={(e) => set({ title: e.target.value })} />
      </Field>
      <Field label="URL" wide>
        <input type="url" value={v.url} onChange={(e) => set({ url: e.target.value })} />
      </Field>
      <Field label="Summary" wide>
        <textarea rows={3} value={v.summary} onChange={(e) => set({ summary: e.target.value })} />
      </Field>
    </FormDialog>
  );
}

/** ChipPicker: a list of ids shown as removable chips, with a select to add one more. */
export function ChipPicker({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: readonly { id: string; label: string }[];
  value: readonly string[];
  onChange: (ids: string[]) => void;
}) {
  const names = new Map(options.map((o) => [o.id, o.label]));
  const rest = options.filter((o) => !value.includes(o.id));
  return (
    <div className="sales-chip-picker">
      {value.map((id) => (
        <span key={id} className="sales-chip">
          {names.get(id) ?? id}
          <button type="button" className="sales-chip-x" aria-label={`Remove ${names.get(id) ?? id}`} onClick={() => onChange(value.filter((x) => x !== id))}>
            ×
          </button>
        </span>
      ))}
      <select aria-label={label} value="" onChange={(e) => e.target.value && onChange([...value, e.target.value])}>
        <option value="">Add…</option>
        {rest.map((o) => (
          <option key={o.id} value={o.id}>
            {o.label}
          </option>
        ))}
      </select>
    </div>
  );
}

export function EventForm({ event, onClose }: { event?: SalesEvent; onClose: () => void }) {
  const { run, state } = useSales();
  const [v, setV] = useState({
    name: event?.name ?? "",
    kind: (event?.kind ?? "ours") as EventKind,
    role: (event?.role ?? "") as EventRole | "",
    date: event?.date ?? "",
    end_date: event?.end_date ?? "",
    location: event?.location ?? "",
    region: (event?.region ?? "") as EventRegion | "",
    url: event?.url ?? "",
    cfp_deadline: event?.cfp_deadline ?? "",
    cfp_url: event?.cfp_url ?? "",
    cost: event?.cost ?? "",
    topics: (event?.topics ?? []).join(", "),
    company_ids: event?.company_ids ?? [],
    person_ids: event?.person_ids ?? [],
    notes: event?.notes ?? "",
  });
  const set = (patch: Partial<typeof v>) => setV((o) => ({ ...o, ...patch }));
  const companyOptions = useMemo(
    () => [...state.companies].sort((a, b) => a.name.localeCompare(b.name)).map((c) => ({ id: c.id, label: c.name })),
    [state.companies],
  );
  const personOptions = useMemo(
    () => [...state.people].sort((a, b) => a.name.localeCompare(b.name)).map((p) => ({ id: p.id, label: p.name })),
    [state.people],
  );
  const submit = async () => {
    // Every field goes, the empty ones as "": an edit clears what was emptied.
    const body: EventInput = {
      ...v,
      topics: v.topics
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean),
    };
    return (await run(() => (event ? salesApi.updateEvent(event.id, body) : salesApi.createEvent(body)))).ok;
  };
  return (
    <FormDialog title={event ? `Edit ${event.name}` : "Add event"} submitLabel={event ? "Save" : "Add"} onClose={onClose} onSubmit={submit} wide>
      <Field label="Name" wide>
        <input data-autofocus required value={v.name} onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <Field label="Kind">
        <select value={v.kind} onChange={(e) => set({ kind: e.target.value as EventKind })}>
          {EVENT_KINDS.map((k) => (
            <option key={k} value={k}>
              {eventKindLabel(k)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Our role" help="event_form.role">
        <select value={v.role} onChange={(e) => set({ role: e.target.value as EventRole | "" })}>
          <option value="">—</option>
          {EVENT_ROLES.map((r) => (
            <option key={r} value={r}>
              {eventRoleLabel(r)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Starts">
        <input type="date" required value={v.date} onChange={(e) => set({ date: e.target.value })} />
      </Field>
      <Field label="Ends">
        <input type="date" value={v.end_date} onChange={(e) => set({ end_date: e.target.value })} />
      </Field>
      <Field label="Location">
        <input value={v.location} onChange={(e) => set({ location: e.target.value })} />
      </Field>
      <Field label="Region">
        <select value={v.region} onChange={(e) => set({ region: e.target.value as EventRegion | "" })}>
          <option value="">—</option>
          {EVENT_REGIONS.map((r) => (
            <option key={r} value={r}>
              {eventRegionLabel(r)}
            </option>
          ))}
        </select>
      </Field>
      <Field label="URL">
        <input type="url" value={v.url} onChange={(e) => set({ url: e.target.value })} />
      </Field>
      <Field label="Cost">
        <input value={v.cost} placeholder="Tickets, booth, travel" onChange={(e) => set({ cost: e.target.value })} />
      </Field>
      <Field label="CFP closes">
        <input type="date" value={v.cfp_deadline} onChange={(e) => set({ cfp_deadline: e.target.value })} />
      </Field>
      <Field label="CFP link">
        <input type="url" value={v.cfp_url} onChange={(e) => set({ cfp_url: e.target.value })} />
      </Field>
      <Field label="Companies of ours there" wide>
        <ChipPicker label="Add a company" options={companyOptions} value={v.company_ids} onChange={(ids) => set({ company_ids: ids })} />
      </Field>
      <Field label="People of ours there" wide>
        <ChipPicker label="Add a person" options={personOptions} value={v.person_ids} onChange={(ids) => set({ person_ids: ids })} />
      </Field>
      <Field label="Topics" wide>
        <input value={v.topics} placeholder="Comma-separated" onChange={(e) => set({ topics: e.target.value })} />
      </Field>
      <Field label="Notes" wide>
        <textarea rows={3} value={v.notes} placeholder="Who speaks, exhibits or attends, and with what" onChange={(e) => set({ notes: e.target.value })} />
      </Field>
    </FormDialog>
  );
}

type MoveChoice = "tracked" | "other" | "left";

export function MoveForm({ person, onClose }: { person: Person; onClose: () => void }) {
  const { run, state } = useSales();
  const [choice, setChoice] = useState<MoveChoice>("tracked");
  const others = useMemo(
    () => state.companies.filter((c) => c.id !== person.company_id).sort((a, b) => a.name.localeCompare(b.name)),
    [state.companies, person.company_id],
  );
  const [companyId, setCompanyId] = useState(others[0]?.id ?? "");
  const [employer, setEmployer] = useState("");
  const [title, setTitle] = useState("");
  const submit = async () => {
    const body =
      choice === "tracked"
        ? { company_id: companyId, title: title || undefined }
        : choice === "other"
          ? { employer, title: title || undefined }
          : {};
    return (await run(() => salesApi.movePerson(person.id, body))).ok;
  };
  return (
    <FormDialog title={`${person.name} left the company`} submitLabel="Save" onClose={onClose} onSubmit={submit}>
      <fieldset className="sales-radios sales-field-wide">
        <legend className="sales-field-label">Where to</legend>
        <label>
          <input type="radio" name="move" checked={choice === "tracked"} onChange={() => setChoice("tracked")} data-autofocus />
          A tracked company
        </label>
        <label>
          <input type="radio" name="move" checked={choice === "other"} onChange={() => setChoice("other")} />
          Another employer
        </label>
        <label>
          <input type="radio" name="move" checked={choice === "left"} onChange={() => setChoice("left")} />
          Just left
        </label>
      </fieldset>
      {choice === "tracked" && (
        <Field label="Company">
          <select value={companyId} onChange={(e) => setCompanyId(e.target.value)}>
            {others.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </Field>
      )}
      {choice === "other" && (
        <Field label="Employer">
          <input required value={employer} onChange={(e) => setEmployer(e.target.value)} />
        </Field>
      )}
      {choice !== "left" && (
        <Field label="New title">
          <input value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
      )}
    </FormDialog>
  );
}

/** SnoozeForm: put a person off for a while — the person given, or one picked from people (a company's row). They come back by themselves, a few a day. */
export function SnoozeForm({ person, people, onClose }: { person?: Person; people?: readonly Person[]; onClose: () => void }) {
  const { state, run, toast } = useSales();
  const choices = person ? [person] : [...(people ?? [])].filter((p) => !p.snoozed_now).sort((a, b) => a.name.localeCompare(b.name));
  const [id, setId] = useState(choices[0]?.id ?? "");
  const [days, setDays] = useState(SNOOZE_LENGTHS[0].days);
  const [reason, setReason] = useState<SnoozeReason>("quiet_linkedin");
  const [note, setNote] = useState("");
  const who = choices.find((p) => p.id === id);
  const submit = async () => {
    if (!who) {
      return false;
    }
    const res = await run(() => salesApi.snoozePerson(who.id, { days, reason, note: note.trim() || undefined }));
    if (res.ok) {
      const until = res.value?.snoozed?.until;
      toast({ text: until ? `Snoozed until ${shortDate(until, state.today.date)}: ${who.name}` : `Snoozed: ${who.name}` });
    }
    return res.ok;
  };
  return (
    <FormDialog title={person ? `Snooze ${person.name}` : "Snooze a person"} submitLabel="Snooze" onClose={onClose} onSubmit={submit}>
      {!person && (
        <Field label="Person" wide>
          <select value={id} onChange={(e) => setId(e.target.value)} data-autofocus>
            {choices.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
                {p.title ? ` · ${p.title}` : ""}
              </option>
            ))}
          </select>
        </Field>
      )}
      <fieldset className="sales-radios sales-field-wide">
        <legend className="sales-field-label">For</legend>
        {SNOOZE_LENGTHS.map((l, i) => (
          <label key={l.days}>
            <input type="radio" name="snooze-days" checked={days === l.days} onChange={() => setDays(l.days)} data-autofocus={person && i === 0 ? true : undefined} />
            {l.label}
          </label>
        ))}
      </fieldset>
      <fieldset className="sales-radios sales-field-wide">
        <legend className="sales-field-label">Reason</legend>
        {SNOOZE_REASONS.map((r) => (
          <label key={r.value}>
            <input type="radio" name="snooze-reason" checked={reason === r.value} onChange={() => setReason(r.value)} />
            {r.label}
          </label>
        ))}
      </fieldset>
      <Field label="Note" wide>
        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="What you found" />
      </Field>
    </FormDialog>
  );
}

/** ToPersonForm: move news that is a person's LinkedIn post into the person's row as the post to comment on; the news goes. */
export function ToPersonForm({ signalId, url, people, onClose }: { signalId: string; url?: string; people: readonly Person[]; onClose: () => void }) {
  const { run, toast } = useSales();
  const choices = [...people].sort((a, b) => a.name.localeCompare(b.name));
  const [id, setId] = useState(postOwnerGuess(choices, url) || choices[0]?.id || "");
  const who = choices.find((p) => p.id === id);
  const submit = async () => {
    if (!who) {
      return false;
    }
    const ok = (await run(() => salesApi.signalToPerson(signalId, who.id))).ok;
    if (ok) {
      toast({ text: `The post is in ${who.name}'s row` });
    }
    return ok;
  };
  return (
    <FormDialog title="To the person's row" submitLabel="Move the post" onClose={onClose} onSubmit={submit}>
      <Field label="Whose post" wide>
        <select value={id} onChange={(e) => setId(e.target.value)} data-autofocus>
          {choices.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
              {p.title ? ` · ${p.title}` : ""}
            </option>
          ))}
        </select>
      </Field>
    </FormDialog>
  );
}

/** ExcludeForm: take a person out of every list with a reason — the person given, or one picked from people (a company's row). */
export function ExcludeForm({ person, people, onClose }: { person?: Person; people?: readonly Person[]; onClose: () => void }) {
  const { run, toast } = useSales();
  const choices = person ? [person] : [...(people ?? [])].sort((a, b) => a.name.localeCompare(b.name));
  const [id, setId] = useState(choices[0]?.id ?? "");
  const [reason, setReason] = useState<ExclusionReason>("broken_account");
  const [note, setNote] = useState("");
  const who = choices.find((p) => p.id === id);
  const submit = async () => {
    if (!who) {
      return false;
    }
    const ok = (await run(() => salesApi.excludePerson(who.id, { reason, note: note.trim() || undefined }))).ok;
    if (ok) {
      toast({ text: `Excluded: ${who.name}` });
    }
    return ok;
  };
  return (
    <FormDialog title={person ? `Exclude ${person.name}` : "Exclude a person"} submitLabel="Exclude" onClose={onClose} onSubmit={submit}>
      {!person && (
        <Field label="Person" wide>
          <select value={id} onChange={(e) => setId(e.target.value)} data-autofocus>
            {choices.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
                {p.title ? ` · ${p.title}` : ""}
              </option>
            ))}
          </select>
        </Field>
      )}
      <fieldset className="sales-radios sales-field-wide">
        <legend className="sales-field-label">Reason</legend>
        {EXCLUSION_REASONS.map((r, i) => (
          <label key={r.value}>
            <input type="radio" name="exclude-reason" checked={reason === r.value} onChange={() => setReason(r.value)} data-autofocus={person && i === 0 ? true : undefined} />
            {r.label}
          </label>
        ))}
      </fieldset>
      <Field label="Note" wide>
        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="What you found" />
      </Field>
    </FormDialog>
  );
}

export function PushForm({ company, onClose }: { company: Company; onClose: () => void }) {
  const { run, state } = useSales();
  const people = state.people.filter((p) => p.company_id === company.id && !p.alumni);
  const [picked, setPicked] = useState<Set<string>>(
    () => new Set(people.filter((p) => p.stage === "replied" || p.stage === "commercial").map((p) => p.id)),
  );
  const [result, setResult] = useState<PushResult | null>(null);
  const toggle = (id: string) =>
    setPicked((s) => {
      const n = new Set(s);
      if (n.has(id)) {
        n.delete(id);
      } else {
        n.add(id);
      }
      return n;
    });
  const push = async () => {
    const res = await run(() => salesApi.push(company.id, { person_ids: [...picked] }));
    if (res.ok) {
      setResult(res.value);
    }
  };
  if (result) {
    const url = result.deal_url ?? dealUrl(state.pipedrive.url, result.deal_id);
    return (
      <Dialog
        title="Pushed to Pipedrive"
        onClose={onClose}
        footer={
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Done
          </button>
        }
      >
        <p>
          {company.name} is now a deal in Pipedrive.{" "}
          {url && <ExternalLink href={url}>Open the deal</ExternalLink>}
        </p>
      </Dialog>
    );
  }
  return (
    <Dialog
      title={`Push ${company.name} to Pipedrive`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          <AsyncButton className="btn btn-primary" onClick={push} pendingText="Pushing…">
            Push
          </AsyncButton>
        </>
      }
    >
      <p className="sales-muted">
        People to create in Pipedrive with the deal:
        <HelpTip id="push.people" />
      </p>
      <ul className="sales-checklist">
        {people.map((p) => (
          <li key={p.id}>
            <label>
              <input type="checkbox" checked={picked.has(p.id)} onChange={() => toggle(p.id)} />
              <span>{p.name}</span>
              <span className="sales-muted">{p.title}</span>
              <StageChip stage={p.stage} />
            </label>
          </li>
        ))}
      </ul>
    </Dialog>
  );
}

/** A content piece made for particular people or companies. */
export function ContentForm({
  personIds = [],
  companyIds = [],
  onClose,
}: {
  personIds?: string[];
  companyIds?: string[];
  onClose: () => void;
}) {
  const { run, people, companies } = useSales();
  const [v, setV] = useState<ContentInput>({
    title: "",
    kind: "article",
    channel: "habr",
    url: "",
    published_at: "",
    person_ids: personIds,
    company_ids: companyIds,
  });
  const set = (patch: Partial<ContentInput>) => setV((o) => ({ ...o, ...patch }));
  const targets = [
    ...(v.person_ids ?? []).map((id) => people.get(id)?.name ?? id),
    ...(v.company_ids ?? []).map((id) => companies.get(id)?.name ?? id),
  ];
  const submit = async () => (await run(() => salesApi.createContent(v))).ok;
  return (
    <FormDialog title="Add a piece made for them" submitLabel="Add" onClose={onClose} onSubmit={submit}>
      <Field label="Title" wide>
        <input data-autofocus required value={v.title} onChange={(e) => set({ title: e.target.value })} />
      </Field>
      <Field label="Kind">
        <select value={v.kind} onChange={(e) => set({ kind: e.target.value as ContentKind })}>
          {CONTENT_KIND_OPTIONS.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Channel">
        <select value={v.channel} onChange={(e) => set({ channel: e.target.value })}>
          {CHANNEL_OPTIONS.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Address" wide>
        <input value={v.url} placeholder="https://…" onChange={(e) => set({ url: e.target.value })} />
      </Field>
      <Field label="Published on (empty while a draft)">
        <input type="date" value={v.published_at} onChange={(e) => set({ published_at: e.target.value })} />
      </Field>
      <p className="sales-muted sales-field-wide">Made for: {targets.join(", ") || "nobody yet"}</p>
    </FormDialog>
  );
}
