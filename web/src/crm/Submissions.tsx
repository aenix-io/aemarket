// A form's submissions (crm-ux.md 9.6): the record table with one column
// per question plus the status, the records it created, the page and the
// UTM; bulk "mark processed" and "mark spam"; a peek with the answers in
// form order and links to what was created. Submissions held for review
// (sent too fast, from a disposable address) wait under "For review"
// until someone releases them, which creates their records then; marking a
// processed submission spam offers to remove what it created.

import { useEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { companyHref, crmHref, personHref, type Route } from "../routes";
import { Badge, DataTable, EmptyState, ErrorState, Icon, Modal, PeekPanel, peekNeighbours, Segmented, Select, Skeleton, useToast, type Column, type FieldEnv, type FieldValue, type Row, type SavedView } from "../ui";
import { formsApi, type FormView, type Submission, type SubmissionStatus, type UndoItem } from "./formsApi";
import { answerText } from "./formlogic";
import { errorText, useLoad } from "./useLoad";
import { count, dayOf, formatDateTime, withZone } from "../ui/format";

const STATUS_OPTIONS = [
  { value: "new", label: "New", color: "blue" },
  { value: "processed", label: "Processed", color: "green" },
  { value: "spam", label: "Spam", color: "red" },
  { value: "held", label: "For review", color: "yellow" },
];

const statusLabel = (st: string) => (STATUS_OPTIONS.find((o) => o.value === st)?.label ?? st).toLowerCase();

type Box = "inbox" | "held" | "spam";

const FIXED: Column[] = [
  { key: "at", label: "Submitted", type: "date", width: 150, readOnly: true },
  { key: "status", label: "Status", type: "select", options: STATUS_OPTIONS, width: 120 },
  { key: "person", label: "Person", type: "text", width: 170, readOnly: true, readOnlyHint: "Created or found from the answers" },
  { key: "company", label: "Company", type: "text", width: 170, readOnly: true, readOnlyHint: "Created or found from the answers" },
  { key: "deal", label: "Deal", type: "text", width: 200, readOnly: true, readOnlyHint: "Created by the form's target" },
  { key: "page", label: "Page", type: "url", width: 220, readOnly: true },
  { key: "utm_source", label: "UTM source", type: "text", width: 120, readOnly: true },
  { key: "utm_medium", label: "UTM medium", type: "text", width: 120, readOnly: true },
  { key: "utm_campaign", label: "UTM campaign", type: "text", width: 140, readOnly: true },
];

/** Submissions: one form's submissions with a column per question, or,
 *  without a form, every form's with the form as a column. A picker of
 *  forms is shown when forms is given (the section's Submissions tab). */
export default function Submissions({ form, route, forms }: { form: FormView | null; route: Route; forms?: FormView[] }) {
  const { state, setQuery, navigate, canWrite } = useSales();
  const toast = useToast();
  const box: Box = route.query.box === "spam" || route.query.box === "held" ? route.query.box : "inbox";
  const formId = form?.id ?? "";
  const subs = useLoad(async () => {
    const xs = await formsApi.submissions({ form: formId || undefined, status: box === "inbox" ? "" : box, limit: 1000 });
    return box === "inbox" ? xs.filter((x) => x.status !== "spam" && x.status !== "held") : xs;
  }, [formId, box]);
  const [spamAsk, setSpamAsk] = useState<string[] | null>(null);
  const [deleteAsk, setDeleteAsk] = useState<string[] | null>(null);
  const counted = form ? [form] : (forms ?? []);
  // The open box counts what it shows, so a release or a mark updates it at once.
  const heldCount = box === "held" && subs.data ? subs.data.length : counted.reduce((n, f) => n + (f.held ?? 0), 0);
  const spamCount = box === "spam" && subs.data ? subs.data.length : counted.reduce((n, f) => n + (f.spam ?? 0), 0);
  const byForm = useMemo(() => new Map((forms ?? (form ? [form] : [])).map((f) => [f.id, f])), [forms, form]);
  const fields = form?.fields ?? [];
  const columns = useMemo<Column[]>(() => {
    const qs = fields.filter((f) => f.type !== "hidden").map<Column>((f) => ({ key: `a:${f.key}`, label: f.label || f.key, type: "text", width: f.type === "textarea" ? 260 : 160, readOnly: true }));
    const formCol: Column[] = form ? [] : [{ key: "form", label: "Form", type: "text", width: 200, readOnly: true }];
    return [FIXED[0], FIXED[1], ...formCol, ...qs, ...FIXED.slice(2)];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [form]);
  const defaultView = useMemo<SavedView>(
    () => ({ id: "all", name: "All", shared: true, isDefault: true, columns: columns.map((c) => ({ key: c.key, width: c.width ?? 160 })), filters: [], sorts: [{ field: "at", dir: "desc" }] }),
    [columns],
  );
  const [views, setViews] = useState<SavedView[] | null>(null);
  const [active, setActive] = useState("all");
  const rows = useMemo<Row[]>(
    () =>
      (subs.data ?? []).map((s) => {
        const values: Record<string, FieldValue> = {
          at: dayOf(s.at),
          status: s.status,
          person: s.person ?? "",
          company: s.company ?? "",
          deal: s.deal ?? "",
          page: s.page ?? "",
          utm_source: s.utm?.source ?? "",
          utm_medium: s.utm?.medium ?? "",
          utm_campaign: s.utm?.campaign ?? "",
          form: byForm.get(s.form_id)?.title ?? s.form_id,
        };
        for (const f of fields) {
          values[`a:${f.key}`] = answerText(s.answers[f.key]);
        }
        return { id: s.id, values };
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [subs.data, form, byForm],
  );
  const env: FieldEnv = { today: state.today.date, currency: "EUR", records: [] };
  const peek = route.query.sub ?? "";
  const peeked = subs.data?.find((s) => s.id === peek);

  const boxOf = (st: SubmissionStatus): Box => (st === "spam" ? "spam" : st === "held" ? "held" : "inbox");

  // setStatus changes the status. Releasing a held or spam submission that
  // never went through creates its person, company and deal now, so the
  // change is not offered for undo then; nor is a spam mark that removed
  // records.
  const setStatus = async (ids: string[], status: SubmissionStatus, undo = false) => {
    const before = new Map((subs.data ?? []).filter((s) => ids.includes(s.id)).map((s) => [s.id, s.status]));
    const releases = [...before.values()].some((st) => st === "spam" || st === "held") && status !== "spam" && status !== "held";
    subs.set((xs) => xs.map((s) => (ids.includes(s.id) ? { ...s, status } : s)));
    const failed: string[] = [];
    const updated = new Map<string, Submission>();
    await Promise.all(
      ids.map((id) =>
        formsApi
          .setSubmissionStatus(id, status, undo)
          .then((x) => void updated.set(id, x))
          .catch((e) => {
            failed.push(errorText(e));
          }),
      ),
    );
    if (failed.length) {
      toast.toast({ tone: "error", text: `${failed.length} of ${count(ids.length, "submission")} could not be marked as ${statusLabel(status)}. ${failed[0]}`, actions: [{ label: "Retry", run: () => void setStatus(ids, status, undo) }] });
      await subs.reload();
      return;
    }
    subs.set((xs) => xs.map((s) => updated.get(s.id) ?? s));
    if (releases) {
      const made = [...updated.values()].some((x) => !x.from_deal);
      toast.toast({ text: `${count(ids.length, "submission")} released.${made ? " The person, company and deal were created as the form's settings say." : ""}` });
    } else if (undo) {
      toast.toast({ text: `${count(ids.length, "submission")} marked as spam. The records nobody had changed since were removed.` });
    } else {
      toast.change(`${count(ids.length, "submission")} marked as ${statusLabel(status)}`, async () => {
        await Promise.all([...before.entries()].map(([id, st]) => formsApi.setSubmissionStatus(id, st)));
        await subs.reload();
      });
    }
    if (boxOf(status) !== box) {
      subs.set((xs) => xs.filter((s) => !ids.includes(s.id)));
    }
  };

  // markSpam asks first when a submission already created records.
  const markSpam = (ids: string[]) => {
    const processed = (subs.data ?? []).some((s) => ids.includes(s.id) && s.applied_at);
    if (processed) {
      setSpamAsk(ids);
    } else {
      void setStatus(ids, "spam");
    }
  };

  const remove = async (ids: string[]) => {
    const failed: string[] = [];
    await Promise.all(ids.map((id) => formsApi.deleteSubmission(id).catch((e) => void failed.push(errorText(e)))));
    subs.set((xs) => xs.filter((s) => !ids.includes(s.id) || failed.length > 0));
    if (failed.length) {
      toast.toast({ tone: "error", text: `${failed.length} of ${count(ids.length, "submission")} could not be deleted. ${failed[0]}` });
      await subs.reload();
      return;
    }
    toast.toast({ text: `${count(ids.length, "submission")} deleted` });
    if (ids.includes(peek)) {
      setQuery({ sub: undefined });
    }
  };

  if (subs.error && !subs.data) {
    return <ErrorState text={`The submissions could not be loaded. ${subs.error.detail}`} code={subs.error.code} details={subs.error.debug || subs.error.raw} onRetry={() => void subs.reload()} />;
  }
  const order = rows.map((r) => r.id);
  const nb = peek ? peekNeighbours(order, peek) : null;
  return (
    <div className="fs">
      <div className="fs-bar">
        {forms && (
          <Select
            label="Form"
            value={formId || null}
            clearable
            placeholder="Every form"
            options={forms.map((f) => ({ value: f.id, label: `${f.title}${f.language && f.language !== "en" ? ` (${f.language.toUpperCase()})` : ""}`, hint: f.new ? `${f.new} new` : undefined }))}
            onChange={(v) => setQuery({ form: v ?? undefined, sub: undefined })}
          />
        )}
        <Segmented
          label="Which submissions"
          value={box}
          onChange={(v) => setQuery({ box: v === "inbox" ? undefined : v, sub: undefined })}
          items={[
            { id: "inbox", label: "Received" },
            { id: "held", label: `For review${heldCount ? ` ${heldCount}` : ""}` },
            { id: "spam", label: `Spam${spamCount ? ` ${spamCount}` : ""}` },
          ]}
        />
      </div>
      {!subs.data && <Skeleton shape="row" columns={6} />}
      {subs.data && rows.length === 0 && (
        <EmptyState
          icon="form"
          text={box === "spam" ? "No submission was caught as spam." : box === "held" ? "No submission waits for review. Those sent too fast or from a disposable address appear here." : !form ? "No form has received a submission yet." : form.active ? "Nobody has sent this form yet. Its link and embed code are under Share." : "Nobody has sent this form yet. It is off; switch it on in Settings and publish it."}
          secondary={box !== "inbox" || !form || forms ? undefined : { label: "Open Share", run: () => setQuery({ tab: "share" }) }}
        />
      )}
      {subs.data && rows.length > 0 && (
        <DataTable
          noun={["submission", "submissions"]}
          icon="form"
          columns={columns}
          rows={rows}
          env={env}
          views={views ?? [defaultView]}
          activeView={active}
          onActiveViewChange={setActive}
          onViewsChange={setViews}
          pinned="at"
          height={Math.max(320, window.innerHeight - 280)}
          openRow={peek || undefined}
          onOpen={(id) => setQuery({ sub: id })}
          onCellChange={async (id, key, value) => {
            if (key !== "status" || !canWrite) {
              throw new Error("Only the status of a submission can be changed here.");
            }
            await setStatus([id], value as SubmissionStatus);
          }}
          bulkActions={
            !canWrite
              ? []
              : box === "inbox"
                ? [
                    { id: "processed", label: "Mark processed", icon: "check", run: (ids) => void setStatus(ids, "processed") },
                    { id: "spam", label: "Mark spam", icon: "alert", danger: true, run: markSpam },
                    { id: "new", label: "Mark new", icon: "undo", run: (ids) => void setStatus(ids, "new") },
                  ]
                : [
                    { id: "release", label: box === "spam" ? "Not spam" : "Release", icon: "check", run: (ids) => void setStatus(ids, "new") },
                    ...(box === "held" ? [{ id: "spam", label: "Mark spam", icon: "alert" as const, danger: true, run: (ids: string[]) => void setStatus(ids, "spam") }] : []),
                    ...(box === "spam" ? [{ id: "delete", label: "Delete", icon: "trash" as const, danger: true, run: (ids: string[]) => setDeleteAsk(ids) }] : []),
                  ]
          }
        />
      )}
      {peeked && (
        <PeekPanel
          title={peeked.person || peeked.answers.email ? String(peeked.person || peeked.answers.email) : "Submission"}
          label="Submission"
          subtitle={`${withZone(formatDateTime(peeked.at))} · ${STATUS_OPTIONS.find((o) => o.value === peeked.status)?.label ?? peeked.status}`}
          position={nb?.position}
          onPrev={nb?.prev ? () => setQuery({ sub: nb.prev }) : undefined}
          onNext={nb?.next ? () => setQuery({ sub: nb.next }) : undefined}
          onClose={() => setQuery({ sub: undefined })}
          actions={
            canWrite ? (
              <>
                {(peeked.status === "held" || peeked.status === "spam") && (
                  <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => void setStatus([peeked.id], "new")}>
                    <Icon name="check" size={14} /> {peeked.status === "spam" ? "Not spam" : "Release"}
                  </button>
                )}
                {(peeked.status === "new" || peeked.status === "processed") && peeked.status !== "processed" && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => void setStatus([peeked.id], "processed")}>
                    <Icon name="check" size={14} /> Processed
                  </button>
                )}
                {peeked.status !== "spam" && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => markSpam([peeked.id])}>
                    Spam
                  </button>
                )}
                {peeked.status === "spam" && (
                  <button type="button" className="ui-btn ui-btn-small ui-btn-danger" onClick={() => setDeleteAsk([peeked.id])}>
                    <Icon name="trash" size={14} /> Delete
                  </button>
                )}
              </>
            ) : undefined
          }
        >
          <SubmissionDetail s={peeked} form={byForm.get(peeked.form_id) ?? form ?? undefined} navigate={navigate} />
        </PeekPanel>
      )}
      {spamAsk && (
        <SpamDialog
          ids={spamAsk}
          subs={subs.data ?? []}
          onClose={() => setSpamAsk(null)}
          onConfirm={(undo) => {
            const ids = spamAsk;
            setSpamAsk(null);
            void setStatus(ids, "spam", undo);
          }}
        />
      )}
      <Modal
        open={deleteAsk !== null}
        onClose={() => setDeleteAsk(null)}
        title={deleteAsk && deleteAsk.length > 1 ? `Delete ${deleteAsk.length} spam submissions?` : "Delete this spam submission?"}
        footer={
          <>
            <button type="button" className="ui-btn" onClick={() => setDeleteAsk(null)}>
              Cancel
            </button>
            <button
              type="button"
              className="ui-btn ui-btn-danger"
              data-autofocus
              onClick={() => {
                const ids = deleteAsk ?? [];
                setDeleteAsk(null);
                void remove(ids);
              }}
            >
              Delete
            </button>
          </>
        }
      >
        <p>The answers are deleted for good; the history of the data repository keeps them.</p>
      </Modal>
    </div>
  );
}

const KIND_WORD: Record<UndoItem["kind"], string> = { deal: "Deal", lead: "Lead", person: "Person", company: "Company", touch: "Touch", note: "Note" };

/** SpamDialog: marking processed submissions spam lists what they
 *  created and offers to remove what nobody has worked on since. */
function SpamDialog({ ids, subs, onClose, onConfirm }: { ids: string[]; subs: Submission[]; onClose: () => void; onConfirm: (undo: boolean) => void }) {
  const processed = subs.filter((s) => ids.includes(s.id) && s.applied_at).map((s) => s.id);
  const items = useLoad(async () => {
    const all = await Promise.all(processed.map((id) => formsApi.submissionUndo(id)));
    return all.flatMap((u) => u.items ?? []);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ids.join(",")]);
  const removable = (items.data ?? []).filter((x) => x.remove);
  const [undo, setUndo] = useState(true);
  // The button waits for the list; once it is there, Enter confirms.
  const confirm = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (items.data || items.error) {
      confirm.current?.focus();
    }
  }, [items.data, items.error]);
  return (
    <Modal
      open
      onClose={onClose}
      width={560}
      title={ids.length > 1 ? `Mark ${ids.length} submissions spam?` : "Mark this submission spam?"}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button ref={confirm} type="button" className="ui-btn ui-btn-danger" disabled={!items.data && !items.error} onClick={() => onConfirm(undo && removable.length > 0)}>
            {undo && removable.length > 0 ? "Mark spam and remove" : "Mark spam"}
          </button>
        </>
      }
    >
      {items.error && <ErrorState text={`What the submissions created could not be loaded: ${items.error.detail}`} code={items.error.code} onRetry={() => void items.reload()} />}
      {!items.data && !items.error && <Skeleton shape="text" count={3} />}
      {items.data && (
        <div className="fs-undo">
          <p>{ids.length > 1 ? "These submissions" : "This submission"} already created records. Those nobody has worked on since can be removed with the mark.</p>
          <ul className="fs-undo-list">
            {items.data.map((x) => (
              <li key={`${x.kind}-${x.id}`}>
                <span className="ui-micro">{KIND_WORD[x.kind]}</span> {x.name || x.id}
                {x.remove ? <Badge tone="danger">Can be removed</Badge> : <span className="ui-faint"> stays: {x.why}</span>}
              </li>
            ))}
          </ul>
          {removable.length > 0 && (
            <label className="ui-form-check">
              <input type="checkbox" checked={undo} onChange={(e) => setUndo(e.target.checked)} />
              Remove the {removable.length === 1 ? "record" : `${removable.length} records`} marked Can be removed
            </label>
          )}
        </div>
      )}
    </Modal>
  );
}

export function SubmissionDetail({ s, form, navigate }: { s: Submission; form?: FormView; navigate: (h: string) => void }) {
  const qs = form ? form.fields.map((f) => ({ key: f.key, label: f.label || f.key })) : Object.keys(s.answers).map((k) => ({ key: k, label: k }));
  const link = (href: string, text: string) => (
    <a
      href={href}
      className="ui-link"
      onClick={(e) => {
        if (!e.metaKey && !e.ctrlKey) {
          e.preventDefault();
          navigate(href);
        }
      }}
    >
      {text}
    </a>
  );
  return (
    <div className="fs-detail">
      {s.status === "held" && (
        <p>
          <Badge tone="warning">For review</Badge> {s.spam_reason ? `Held for review: ${s.spam_reason}.` : "Held for review."} {s.from_deal ? "It came from a deal; release it when it is a real proposal." : "Release it to create its person, company and deal."}
        </p>
      )}
      {s.speakers_hidden ? (
        <p className="ui-faint">The speakers and where the talk came from are hidden until the committee's review is closed.</p>
      ) : (
      <section>
        <h3 className="ui-micro">{s.from_deal ? "Came from" : "Created"}</h3>
        <dl className="fs-dl">
          <dt>Person</dt>
          <dd>{s.person_id ? link(personHref(s.person_id), s.person || "Open") : <span className="ui-faint">None</span>}</dd>
          <dt>Company</dt>
          <dd>{s.company_id ? link(companyHref(s.company_id), s.company || "Open") : <span className="ui-faint">None</span>}</dd>
          <dt>Deal</dt>
          <dd>{s.deal_id ? link(crmHref("deals", s.deal_id), s.deal || "Open") : <span className="ui-faint">None</span>}</dd>
          {s.repeat_of && (
            <>
              <dt>Repeat</dt>
              <dd>Sent again within the repeat window; added to the open deal as a note.</dd>
            </>
          )}
          {s.created?.options?.length ? (
            <>
              <dt>Options added</dt>
              <dd>{s.created.options.join(", ")}</dd>
            </>
          ) : null}
        </dl>
      </section>
      )}
      <section>
        <h3 className="ui-micro">Answers</h3>
        <dl className="fs-dl fs-answers">
          {qs.filter((f) => !s.speakers_hidden || f.key in s.answers).map((f) => {
            const v = answerText(s.answers[f.key]);
            return [
              <dt key={`${f.key}-t`}>{f.label || f.key}</dt>,
              <dd key={`${f.key}-d`} className="ui-multiline">
                {v || <span className="ui-faint">Empty</span>}
              </dd>,
            ];
          })}
        </dl>
      </section>
      {!s.speakers_hidden && (
      <section>
        <h3 className="ui-micro">Where it came from</h3>
        <dl className="fs-dl">
          <dt>Page</dt>
          <dd>{s.page ? <a className="ui-link" href={s.page} target="_blank" rel="noreferrer">{s.page}</a> : <span className="ui-faint">Unknown</span>}</dd>
          {s.origin && (
            <>
              <dt>Site</dt>
              <dd>{s.origin}</dd>
            </>
          )}
          {s.referrer && (
            <>
              <dt>Referrer</dt>
              <dd>{s.referrer}</dd>
            </>
          )}
          {(["source", "medium", "campaign", "term", "content"] as const).map((k) =>
            s.utm?.[k] ? [<dt key={`${k}-t`}>UTM {k}</dt>, <dd key={`${k}-d`}>{s.utm[k]}</dd>] : null,
          )}
        </dl>
      </section>
      )}
      {((s.spam_reason && s.status === "spam") || s.note) && (
        <section>
          <h3 className="ui-micro">Notes</h3>
          {s.spam_reason && s.status === "spam" && (
            <p>
              <Badge tone="danger">Spam</Badge> {s.spam_reason}
            </p>
          )}
          {s.note && <p>{s.note}</p>}
        </section>
      )}
    </div>
  );
}
