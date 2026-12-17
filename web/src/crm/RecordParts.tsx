// The parts the company and person records share (crm-ux.md 6, 7): the
// field column (RecordFields with the resolved layout, edited in place, the
// layout dragged on the card, a field added by its name), the activity
// panel (composer with Note, Task, Call, Meeting, File and Mail when a
// mailbox is connected, and the merged timeline), the deal list and the
// buying committee.

import { restoreDeleted } from "./opsApi";
import { useCommands } from "../ui/CommandPalette";
import type { Command } from "../ui/palette";
import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";

import { Link, useSales } from "../context";
import { stageLabel } from "../kinds";
import { crmHref } from "../routes";
import { formatDate } from "../ui/dates";
import type { FieldEnv } from "../ui/fields";
import { Icon } from "../ui/icons";
import { formatMoney } from "../ui/money";
import { Avatar, Chip, ErrorState, Skeleton } from "../ui/primitives";
import { RecordFields } from "../ui/RecordFields";
import { Composer, Timeline, type ComposerKind, type ComposerSubmit } from "../ui/Timeline";
import { itemName, type TimelineItem } from "../ui/timeline";
import { useToast } from "../ui/Toast";
import type { FieldDef, FieldValue, Layout, Option, RecordRef } from "../ui/types";
import { crmApi } from "./accountsApi";
import { conflictOf, conflictText, withBase } from "./conflict";
import { errorText, reloadConfig, useRecordDo } from "./hooks";
import { useShortcut } from "../ui/Shortcuts";
import { CUSTOM, committee, patchFor, READ_ONLY_FIELDS, STAGE_OPTIONS, timelineItems, type TimelineNames } from "./records";
import type { CRMConfigView, CRMMailbox, ContactRow, DealView, Entity, TimelineEntry } from "./types";

// ---------- fields ----------

export interface FieldsPanelProps {
  entity: "company" | "person";
  id: string;
  cfg: CRMConfigView;
  defs: FieldDef[];
  values: Record<string, FieldValue>;
  env: FieldEnv;
  canEdit: boolean;
  keyFacts?: string[];
  /** version: the record's version the page shows; an edit is saved on it
   *  and someone else's change of the same field meanwhile is a conflict. */
  version?: string;
  /** onSaved: a value was stored; the record reloads. */
  onSaved: () => void;
}

/** FieldsPanel: the record's fields in the layout everyone shares. */
export function FieldsPanel({ entity, id, cfg, defs, values, env, canEdit, keyFacts, version, onSaved }: FieldsPanelProps) {
  const toast = useToast();
  const custom = useMemo(() => new Set(cfg.config.fields.filter((f) => f.entity === entity).map((f) => f.key)), [cfg, entity]);
  const [layout, setLayout] = useState<Layout>(cfg.layouts[entity]);
  useEffect(() => setLayout(cfg.layouts[entity]), [cfg, entity]);

  const save = async (key: string, value: FieldValue) => {
    if (READ_ONLY_FIELDS.has(key)) {
      throw new Error("this value is set by the import and cannot be edited");
    }
    const p = patchFor(entity, custom.has(key) ? CUSTOM + key : key, value);
    if (p.kind === "none") {
      throw new Error(p.reason || "this value cannot be edited");
    }
    const put = (base: string | undefined) =>
      p.kind === "values"
        ? crmApi.setValues(entity, id, p.fields, base)
        : entity === "company"
          ? crmApi.updateCompany(id, withBase(p.body, base))
          : crmApi.updatePerson(id, withBase(p.body, base));
    try {
      await put(version);
    } catch (e) {
      const c = conflictOf<unknown>(e);
      if (!c) {
        throw e;
      }
      toast.toast({
        text: conflictText(entity, c.by),
        tone: "error",
        ms: 0,
        actions: [
          { label: "Reload", run: onSaved },
          {
            label: "Keep mine",
            run: () =>
              void put(c.version)
                .then(onSaved)
                .catch((err: unknown) => toast.toast({ text: `Your change was not saved: ${errorText(err)}`, tone: "error" })),
          },
        ],
      });
      return;
    }
    onSaved();
  };

  const putLayout = async (next: Layout, before: Layout, label = "Layout updated for everyone") => {
    setLayout(next);
    try {
      await crmApi.putLayout(entity, next);
      await reloadConfig();
      toast.change(label, async () => {
        setLayout(before);
        await crmApi.putLayout(entity, before);
        await reloadConfig();
      });
    } catch (e) {
      setLayout(before);
      toast.toast({
        text: `The layout was not saved: ${errorText(e)}`,
        tone: "error",
      });
    }
  };

  return (
    <RecordFields
      entity={entity}
      layout={layout}
      defs={defs}
      values={values}
      env={env}
      canEdit={canEdit}
      canEditLayout={canEdit}
      keyFacts={keyFacts}
      onChange={save}
      onLayoutChange={(next) => void putLayout(next, layout)}
      onAddField={async (def, next) => {
        const before = layout;
        const created = await crmApi.createField(entity, {
          label: def.label,
          type: def.type,
          options: def.options,
          required: def.required,
          help: def.help,
        });
        // the server makes the key; the layout names the one it chose
        const fixed: Layout =
          created.key === def.key
            ? next
            : {
                ...next,
                sections: next.sections.map((s) => ({
                  ...s,
                  fields: s.fields.map((k) => (k === def.key ? created.key : k)),
                })),
              };
        await crmApi.putLayout(entity, fixed);
        await reloadConfig();
        setLayout(fixed);
        toast.change(`Field “${created.label}” added`, async () => {
          await crmApi.deleteField(entity, created.key);
          await crmApi.putLayout(entity, before);
          await reloadConfig();
        });
      }}
      onCreateOption={(key, label) => {
        const def = cfg.config.fields.find((f) => f.entity === entity && f.key === key);
        const opt: Option = { value: label, label, color: "gray" };
        if (def) {
          void crmApi
            .updateField(entity, key, {
              options: [...(def.options ?? []), opt],
            })
            .then(() => reloadConfig())
            .catch((e) =>
              toast.toast({
                text: `The option was not added: ${errorText(e)}`,
                tone: "error",
              }),
            );
        }
        return opt;
      }}
    />
  );
}

// ---------- activity ----------

export interface ActivityTarget {
  /** what the timeline is of */
  query: { company_id?: string; person_id?: string };
  /** what a new note, task or file hangs on */
  links: { company_id?: string; person_ids?: string[] };
  recordKey: string;
  /** tagged: a company's timeline tags items with their people and deals */
  tagged: boolean;
  names: TimelineNames;
  /** defaultTo: the address a new message goes to */
  defaultTo?: string;
}

/** useTimeline loads a record's timeline and reloads it on demand. */
export function useTimeline(query: { company_id?: string; person_id?: string }) {
  const [entries, setEntries] = useState<TimelineEntry[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const key = JSON.stringify(query);
  const reload = useCallback(async () => {
    try {
      setEntries(await crmApi.timeline(query));
      setError(null);
    } catch (e) {
      setError(errorText(e));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  useEffect(() => {
    setEntries(null);
    void reload();
  }, [reload]);
  return { entries, error, reload };
}

function rawId(itemId: string): { kind: string; id: string } {
  const i = itemId.indexOf(":");
  return { kind: itemId.slice(0, i), id: itemId.slice(i + 1) };
}

/** ActivityPanel: the composer over the record's timeline. */
export function ActivityPanel({ target, canWrite, onChanged }: { target: ActivityTarget; canWrite: boolean; onChanged?: () => void }) {
  // the palette's Log call, Log note and New task open the composer here
  const [composeKind, setComposeKind] = useState<{ kind: ComposerKind; n: number } | null>(null);
  const compose = (kind: ComposerKind) => setComposeKind((c) => ({ kind, n: (c?.n ?? 0) + 1 }));
  useCommands((): Command[] =>
    canWrite
      ? [
          { id: `${target.recordKey}:call`, label: "Log call", icon: "phone", kind: "command", context: true, create: true, run: () => compose("call") },
          { id: `${target.recordKey}:note`, label: "Log note", icon: "note", kind: "command", context: true, create: true, run: () => compose("note") },
          { id: `${target.recordKey}:task`, label: "New task on this record", icon: "check", kind: "command", context: true, create: true, run: () => compose("task") },
          { id: `${target.recordKey}:file`, label: "Attach file", icon: "attach", kind: "command", context: true, keywords: ["upload", "files", "document"], shortcut: "f", run: () => compose("file") },
        ]
      : [],
  );
  useShortcut("f", () => compose("file"), { label: "Attach a file", group: "Record", enabled: canWrite });
  useRecordDo({ call: () => compose("call"), note: () => compose("note"), task: () => compose("task"), file: () => compose("file") }, canWrite);
  const { today, navigate } = useSales();
  const toast = useToast();
  const tl = useTimeline(target.query);
  const [mailboxes, setMailboxes] = useState<CRMMailbox[]>([]);
  useEffect(() => {
    crmApi
      .mailboxes()
      .then((m) => setMailboxes(m.filter((x) => x.mine && x.can_send)))
      .catch(() => setMailboxes([]));
  }, []);
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  const items: TimelineItem[] = useMemo(() => timelineItems(tl.entries ?? [], target.names, target.tagged).filter((i) => !hidden.has(i.id)), [tl.entries, target.names, target.tagged, hidden]);

  const done = async (text: string) => {
    await tl.reload();
    onChanged?.();
    toast.toast({ text, tone: "success", ms: 2500 });
  };

  const submit = async (s: ComposerSubmit) => {
    const links = target.links;
    switch (s.kind) {
      case "note":
        await crmApi.createNote({ body: s.text, ...links });
        return done("Note saved.");
      case "task":
        await crmApi.createActivity({
          kind: "task",
          subject: s.text,
          due: s.due,
          due_time: s.time,
          ...links,
        });
        return done("Task created.");
      case "call":
      case "meeting": {
        const outcome = s.outcome ? ` · ${s.outcome}` : "";
        const subject = `${s.kind === "call" ? "Call" : "Meeting"}${outcome}`;
        const a = await crmApi.createActivity({
          kind: s.kind,
          subject,
          due: s.due ?? today,
          duration_min: s.duration,
          note: s.text || undefined,
          ...links,
        });
        await crmApi.completeActivity(a.id, true);
        if (s.followUp) {
          await crmApi.createActivity({
            kind: "task",
            subject: s.followUp.subject,
            due: s.followUp.due,
            ...links,
          });
        }
        return done(s.kind === "call" ? "Call logged." : "Meeting logged.");
      }
      case "file": {
        for (const f of s.files ?? []) {
          await crmApi.uploadFile(f, links);
        }
        return done((s.files?.length ?? 0) > 1 ? "Files uploaded." : "File uploaded.");
      }
      case "mail": {
        const box = mailboxes.find((m) => m.email === s.from) ?? mailboxes[0];
        if (!box) {
          throw new Error("connect a mailbox first");
        }
        const to = (s.to ?? "").split(/[,;\s]+/).filter(Boolean);
        const res = await crmApi.sendMail({
          mailbox_id: box.id,
          to,
          subject: s.subject ?? "",
          body_text: s.text,
        });
        toast.toast({
          text: "Message sent.",
          tone: "success",
          actions: [
            {
              label: "Undo",
              run: () => void fetch(`/api/crm/mail/${encodeURIComponent(res.pending_id)}/cancel`, { method: "POST", credentials: "same-origin" }),
            },
          ],
          ms: 10_000,
        });
        window.setTimeout(() => void tl.reload(), 12_000);
        return;
      }
    }
  };

  // remove: the kit's soft delete, as on the deal page: hidden at once,
  // deleted when the Undo toast is gone.
  const remove = (itemId: string) => {
    const { kind, id } = rawId(itemId);
    const del = kind === "n" ? crmApi.deleteNote : kind === "a" ? crmApi.deleteActivity : kind === "f" ? crmApi.deleteFile : null;
    if (!del) {
      toast.toast({
        text: "Mail, touches and campaign messages are kept; only notes, tasks, calls and files can be deleted here.",
        ms: 5000,
      });
      return;
    }
    const item = items.find((i) => i.id === itemId);
    toast.remove({
      name: item ? itemName(item) : "The entry",
      hide: () => setHidden((h) => new Set(h).add(itemId)),
      restore: () =>
        setHidden((h) => {
          const n = new Set(h);
          n.delete(itemId);
          return n;
        }),
      commit: () =>
        del(id).then(async () => {
          await tl.reload();
          onChanged?.();
        }),
      serverUndo: () =>
        restoreDeleted(kind === "n" ? "note" : kind === "a" ? "activity" : "file", id).then(async () => {
          await tl.reload();
          onChanged?.();
        }),
    });
  };

  const people = useMemo(() => (target.tagged ? [...new Set([...target.names.people.values()])].sort() : undefined), [target]);
  const kinds = mailboxes.length > 0 ? (["note", "task", "call", "meeting", "mail", "file"] as const) : (["note", "task", "call", "meeting", "file"] as const);

  return (
    <div className="crm-activity">
      {canWrite && (
        <div id="record-composer">
          <Composer
            key={composeKind ? `${composeKind.kind}-${composeKind.n}` : "c"}
            startKind={composeKind?.kind}
            focusOnOpen={!!composeKind}
            recordKey={target.recordKey} today={today} mailboxes={mailboxes.map((m) => m.email ?? m.id)} onConnectMailbox={() => navigate("/mailboxes")} defaultTo={target.defaultTo} kinds={[...kinds]} onSubmit={submit} />
        </div>
      )}
      {tl.error ? (
        <ErrorState text={`The timeline could not be loaded: ${tl.error}`} onRetry={() => void tl.reload()} />
      ) : !tl.entries ? (
        <Skeleton shape="text" count={5} />
      ) : (
        <Timeline
          items={items}
          today={today}
          people={people}
          onToggleTask={
            canWrite
              ? (itemId, isDone) => {
                  const { id } = rawId(itemId);
                  void crmApi
                    .completeActivity(id, isDone)
                    .then(() => tl.reload())
                    .then(() =>
                      toast.change(isDone ? "Task done" : "Task reopened", async () => {
                        await crmApi.completeActivity(id, !isDone);
                        await tl.reload();
                      }),
                    )
                    .catch((e) =>
                      toast.toast({
                        text: `The task was not changed: ${errorText(e)}`,
                        tone: "error",
                      }),
                    );
                }
              : undefined
          }
          onPin={
            canWrite
              ? (itemId, pinned) => {
                  const { kind, id } = rawId(itemId);
                  if (kind !== "n") {
                    toast.toast({
                      text: "Only notes can be pinned.",
                      ms: 3000,
                    });
                    return;
                  }
                  void crmApi
                    .updateNote(id, { pinned })
                    .then(() => tl.reload())
                    .catch((e) =>
                      toast.toast({
                        text: `The note was not pinned: ${errorText(e)}`,
                        tone: "error",
                      }),
                    );
                }
              : undefined
          }
          onDelete={canWrite ? remove : undefined}
          onCopyLink={(itemId) => {
            void navigator.clipboard?.writeText(`${window.location.origin}${window.location.pathname}#${itemId}`);
            toast.toast({ text: "Link copied.", ms: 2000 });
          }}
        />
      )}
    </div>
  );
}

// ---------- related records ----------

function money(amount: number | undefined, currency: string | undefined): string {
  return amount ? formatMoney(amount, currency || "USD") : "—";
}

const STATUS_HUE: Record<string, string> = {
  open: "blue",
  lead: "gray",
  won: "green",
  lost: "red",
};

function DealRow({ d, today }: { d: DealView; today: string }) {
  return (
    <li className="crm-deal">
      <Link href={crmHref("deals", d.id)} className="crm-deal-title">
        {d.title}
      </Link>
      <span className="crm-deal-meta">
        <Chip hue={d.status === "open" ? (d.rotting ? "orange" : "blue") : STATUS_HUE[d.status]}>{d.status === "open" ? (d.stage_name ?? "Open") : d.status === "lead" ? "Lead" : d.status === "won" ? "Won" : "Lost"}</Chip>
        <span className="ui-tnum">{money(d.amount, d.currency)}</span>
        {d.expected_close && d.status === "open" && <span className={d.expected_close < today ? "ui-danger-text" : "ui-faint"}>{formatDate(d.expected_close, today)}</span>}
        {d.pipeline_name && <span className="ui-faint">{d.pipeline_name}</span>}
      </span>
    </li>
  );
}

/** DealList: open deals and leads first; won and lost under "Closed". */
export function DealList({ deals, empty }: { deals: DealView[]; empty: string }) {
  const { today } = useSales();
  const [showClosed, setShowClosed] = useState(false);
  const open = deals.filter((d) => d.status === "open" || d.status === "lead");
  const closed = deals.filter((d) => d.status === "won" || d.status === "lost");
  if (deals.length === 0) {
    return <p className="ui-faint crm-empty-line">{empty}</p>;
  }
  return (
    <div className="crm-deals">
      {open.length > 0 && (
        <ul className="crm-list-plain">
          {open.map((d) => (
            <DealRow key={d.id} d={d} today={today} />
          ))}
        </ul>
      )}
      {closed.length > 0 && (
        <>
          <button type="button" className="ui-link-btn crm-closed-toggle" aria-expanded={showClosed} onClick={() => setShowClosed((s) => !s)}>
            <Icon name={showClosed ? "chevron-down" : "chevron-right"} size={12} /> Closed ({closed.length})
          </button>
          {showClosed && (
            <ul className="crm-list-plain">
              {closed.map((d) => (
                <DealRow key={d.id} d={d} today={today} />
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

function stageHue(stage: string): string {
  return STAGE_OPTIONS.find((o) => o.value === stage)?.color ?? "gray";
}

/** PersonLine: one person of a company with their stage and title. */
export function PersonLine({ p, onOpen }: { p: ContactRow; onOpen?: (id: string) => void }) {
  return (
    <li className="crm-person">
      <Avatar name={p.name} size={24} />
      <span className="crm-person-main">
        {onOpen ? (
          <button type="button" className="ui-link-btn crm-person-name" onClick={() => onOpen(p.id)}>
            {p.name}
          </button>
        ) : (
          <Link href={crmHref("contacts", p.id)} className="crm-person-name">
            {p.name}
          </Link>
        )}
        {p.title && <span className="ui-faint crm-person-title">{p.title}</span>}
      </span>
      <Chip hue={stageHue(p.stage)} title="Outreach stage">
        {stageLabel(p.stage)}
      </Chip>
      {p.open_deals > 0 && (
        <Chip hue="blue" icon="deal" title="Open deals they are on">
          {p.open_deals}
        </Chip>
      )}
    </li>
  );
}

/** Committee: a company's people grouped by role, the deciders first. */
export function Committee({ people, onOpen, empty }: { people: ContactRow[]; onOpen?: (id: string) => void; empty: string }) {
  if (people.length === 0) {
    return <p className="ui-faint crm-empty-line">{empty}</p>;
  }
  return (
    <div className="crm-committee">
      {committee(people).map((g) => (
        <section key={g.role} aria-label={g.label}>
          <h4 className="ui-micro crm-committee-role">
            {g.label} <span className="ui-faint">{g.people.length}</span>
          </h4>
          <ul className="crm-list-plain">
            {g.people.map((p) => (
              <PersonLine key={p.id} p={p} onOpen={onOpen} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

/** Block: a titled part of the record's left column. */
export function Block({ title, count, action, children }: { title: string; count?: number; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="crm-block" aria-label={title}>
      <header className="crm-block-head">
        <h3 className="ui-micro">
          {title}
          {count !== undefined && <span className="ui-faint"> {count}</span>}
        </h3>
        {action}
      </header>
      {children}
    </section>
  );
}

/** names of a company's people and deals for the timeline's tags */
export function namesOf(people: { id: string; name: string }[], deals: DealView[]): TimelineNames {
  return {
    people: new Map(people.map((p) => [p.id, p.name])),
    deals: new Map(deals.map((d) => [d.id, d.title])),
  };
}

/** recordEnv: the field environment of a record card. */
export function recordEnv(today: string, currency: string, companies: { id: string; name: string }[], people: { id: string; name: string }[]): FieldEnv {
  const records: RecordRef[] = [
    ...companies.map((c) => ({
      id: c.id,
      name: c.name,
      kind: "company" as const,
    })),
    ...people.map((p) => ({ id: p.id, name: p.name, kind: "person" as const })),
  ];
  return { today, currency, records };
}

export type { Entity };
