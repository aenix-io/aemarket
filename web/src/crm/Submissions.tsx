// A form's submissions (crm-ux.md 9.6): the record table with one column
// per question plus the status, the records it created, the page and the
// UTM; bulk "mark processed" and "mark spam"; a peek with the answers in
// form order and links to what was created.

import { useMemo, useState } from "react";

import { useSales } from "../context";
import { companyHref, crmHref, personHref, type Route } from "../routes";
import { Badge, DataTable, EmptyState, ErrorState, Icon, PeekPanel, peekNeighbours, Segmented, Select, Skeleton, useToast, type Column, type FieldEnv, type FieldValue, type Row, type SavedView } from "../ui";
import { formsApi, type FormView, type Submission, type SubmissionStatus } from "./formsApi";
import { answerText } from "./formlogic";
import { errorText, useLoad } from "./useLoad";
import { count, dayOf, formatDateTime, withZone } from "../ui/format";

const STATUS_OPTIONS = [
  { value: "new", label: "New", color: "blue" },
  { value: "processed", label: "Processed", color: "green" },
  { value: "spam", label: "Spam", color: "red" },
];

const statusLabel = (st: string) => (STATUS_OPTIONS.find((o) => o.value === st)?.label ?? st).toLowerCase();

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
  const box = (route.query.box as "inbox" | "spam") || "inbox";
  const formId = form?.id ?? "";
  const subs = useLoad(async () => {
    const xs = await formsApi.submissions({ form: formId || undefined, status: box === "spam" ? "spam" : "", limit: 1000 });
    return box === "spam" ? xs : xs.filter((x) => x.status !== "spam");
  }, [formId, box]);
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

  const setStatus = async (ids: string[], status: SubmissionStatus) => {
    const before = new Map((subs.data ?? []).filter((s) => ids.includes(s.id)).map((s) => [s.id, s.status]));
    subs.set((xs) => xs.map((s) => (ids.includes(s.id) ? { ...s, status } : s)));
    const failed: string[] = [];
    await Promise.all(
      ids.map((id) =>
        formsApi.setSubmissionStatus(id, status).catch((e) => {
          failed.push(errorText(e));
        }),
      ),
    );
    if (failed.length) {
      toast.toast({ tone: "error", text: `${failed.length} of ${count(ids.length, "submission")} could not be marked as ${statusLabel(status)}: ${failed[0]}`, actions: [{ label: "Retry", run: () => void setStatus(ids, status) }] });
      await subs.reload();
      return;
    }
    toast.change(`${count(ids.length, "submission")} marked as ${statusLabel(status)}`, async () => {
      await Promise.all([...before.entries()].map(([id, st]) => formsApi.setSubmissionStatus(id, st)));
      await subs.reload();
    });
    if ((box === "spam") !== (status === "spam")) {
      subs.set((xs) => xs.filter((s) => !ids.includes(s.id)));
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
            { id: "spam", label: `Spam${form?.spam ? ` ${form.spam}` : ""}` },
          ]}
        />
      </div>
      {!subs.data && <Skeleton shape="row" columns={6} />}
      {subs.data && rows.length === 0 && (
        <EmptyState
          icon="form"
          text={box === "spam" ? "No submission was caught as spam." : !form ? "No form has received a submission yet." : form.active ? "Nobody has sent this form yet. Its link and embed code are under Share." : "Nobody has sent this form yet. It is off; switch it on in Settings and publish it."}
          secondary={box === "spam" || !form || forms ? undefined : { label: "Open Share", run: () => setQuery({ tab: "share" }) }}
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
            canWrite
              ? [
                  { id: "processed", label: "Mark processed", icon: "check", run: (ids) => void setStatus(ids, "processed") },
                  { id: "spam", label: "Mark spam", icon: "alert", danger: true, run: (ids) => void setStatus(ids, "spam") },
                  { id: "new", label: "Mark new", icon: "undo", run: (ids) => void setStatus(ids, "new") },
                ]
              : []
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
                {peeked.status !== "processed" && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => void setStatus([peeked.id], "processed")}>
                    <Icon name="check" size={14} /> Processed
                  </button>
                )}
                {peeked.status !== "spam" && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => void setStatus([peeked.id], "spam")}>
                    Spam
                  </button>
                )}
              </>
            ) : undefined
          }
        >
          <SubmissionDetail s={peeked} form={byForm.get(peeked.form_id) ?? form ?? undefined} navigate={navigate} />
        </PeekPanel>
      )}
    </div>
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
      <section>
        <h3 className="ui-micro">Created</h3>
        <dl className="fs-dl">
          <dt>Person</dt>
          <dd>{s.person_id ? link(personHref(s.person_id), s.person || "Open") : <span className="ui-faint">None</span>}</dd>
          <dt>Company</dt>
          <dd>{s.company_id ? link(companyHref(s.company_id), s.company || "Open") : <span className="ui-faint">None</span>}</dd>
          <dt>Deal</dt>
          <dd>{s.deal_id ? link(crmHref("deals", s.deal_id), s.deal || "Open") : <span className="ui-faint">None</span>}</dd>
        </dl>
      </section>
      <section>
        <h3 className="ui-micro">Answers</h3>
        <dl className="fs-dl fs-answers">
          {qs.map((f) => {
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
      {(s.spam_reason || s.note) && (
        <section>
          <h3 className="ui-micro">Notes</h3>
          {s.spam_reason && (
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
