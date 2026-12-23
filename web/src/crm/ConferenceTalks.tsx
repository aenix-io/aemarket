// The Talks tab of a conference: every submission of its calls for papers in
// one table, a talk in the side panel, and for the admins the decisions on
// a selection, the receipts and bringing proposals in from deals. While a
// review is open the server sends no speaker, so none is shown.

import { useEffect, useMemo, useState } from "react";

import { useSales } from "../context";
import type { Route } from "../routes";
import { Chip, DataTable, EmptyState, ErrorState, Icon, PeekPanel, peekNeighbours, Select, Skeleton, useToast, type BulkAction, type FieldEnv, type SavedView } from "../ui";
import { HelpTip } from "../HelpTip";
import { count, formatDateTime, withZone } from "../ui/format";
import { DECISION_LABEL, ReviewList, speakerOf, StatsLine } from "./CfpReview";
import { decidable, receiptable, receiptLine, TALK_STATES, talkState, talkTable } from "./conflogic";
import type { Conference } from "./conferencesApi";
import { formsApi, type Decision, type FormView, type Submission } from "./formsApi";
import { ImportProposals, ReceiptDialog } from "./ProposalDialogs";
import { SubmissionDetail } from "./Submissions";
import type { CRMConfig } from "./types";
import { errorText, useLoad } from "./useLoad";

export default function ConferenceTalks({ c, forms, config, route, onChanged, onConfig }: { c: Conference; forms: FormView[]; config?: CRMConfig; route: Route; onChanged: () => void; onConfig: () => void }) {
  const { state, setQuery, navigate } = useSales();
  const toast = useToast();
  const admin = !!state.can_admin;
  const subs = useLoad(() => formsApi.submissions({ conference: c.id, limit: 1000 }), [c.id]);
  const [importing, setImporting] = useState(false);
  const [receipts, setReceipts] = useState<Submission[] | null>(null);
  const [views, setViews] = useState<SavedView[] | null>(null);
  const [active, setActive] = useState("all");
  const [order, setOrder] = useState<string[]>([]);
  const { columns, rows, titles } = useMemo(() => talkTable(subs.data ?? [], forms, speakerOf), [subs.data, forms]);
  const defaultView = useMemo<SavedView>(
    () => ({ id: "all", name: "All talks", shared: true, isDefault: true, columns: columns.map((x) => ({ key: x.key, width: x.width ?? 140 })), filters: [], sorts: [{ field: "average", dir: "desc" }] }),
    [columns],
  );
  // A receipt goes in the background: look again while one is on its way.
  const waiting = (subs.data ?? []).some((s) => s.receipt === "waiting" && s.status !== "held");
  const reload = subs.reload;
  useEffect(() => {
    if (!waiting) {
      return;
    }
    const t = window.setInterval(() => void reload(), 5000);
    return () => window.clearInterval(t);
  }, [waiting, reload]);

  const changed = async () => {
    await subs.reload();
    onChanged();
  };
  const decide = async (ids: string[], d: Decision | "") => {
    const { yes, no } = decidable(subs.data ?? [], ids);
    if (yes.length === 0) {
      toast.toast({ tone: "error", text: "Close the review first: decisions are made when the scores are final. A held talk has to be released before." });
      return;
    }
    const before = new Map(yes.map((s) => [s.id, s.decision ?? ""] as const));
    const failed: string[] = [];
    await Promise.all(yes.map((s) => formsApi.setDecision(s.id, d).catch((e) => void failed.push(errorText(e)))));
    await changed();
    if (failed.length) {
      toast.toast({ tone: "error", text: `${failed.length} of ${count(yes.length, "decision")} could not be saved. ${failed[0]}` });
      return;
    }
    const left = no.length ? `; ${count(no.length, "talk")} without a closed review stayed as before` : "";
    toast.change(`${count(yes.length, "talk")}: ${d ? DECISION_LABEL[d].toLowerCase() : "no decision"}${left}`, async () => {
      await Promise.all([...before].map(([id, was]) => formsApi.setDecision(id, was as Decision | "")));
      await changed();
    });
  };
  const unmark = async (s: Submission) => {
    try {
      await formsApi.markReceipts(s.form_id, { ids: [s.id], undo: true });
      await changed();
      toast.toast({ text: "The talk counts as without a receipt again." });
    } catch (e) {
      toast.toast({ tone: "error", text: `The receipt was not changed: ${errorText(e)}` });
    }
  };

  if (subs.error && !subs.data) {
    return <ErrorState text={`The talks could not be loaded. ${subs.error.detail}`} code={subs.error.code} details={subs.error.debug || subs.error.raw} onRetry={() => void subs.reload()} />;
  }
  if (!subs.data) {
    return <Skeleton shape="row" columns={7} />;
  }
  const unsent = receiptable(subs.data);
  const proposals = c.calls.reduce((n, x) => n + (x.proposals ?? 0), 0);
  const env: FieldEnv = { today: state.today.date, currency: "EUR", records: [] };
  const peek = route.query.talk ?? "";
  const s = subs.data.find((x) => x.id === peek);
  const nb = s ? peekNeighbours(order.includes(peek) ? order : rows.map((r) => r.id), peek) : null;
  const form = s ? forms.find((f) => f.id === s.form_id) : undefined;
  const speaker = s ? String(rows.find((r) => r.id === s.id)?.values.speaker ?? "") : "";
  const closed = !!s?.review_closed;
  const bulk: BulkAction[] = admin
    ? [
        { id: "accepted", label: "Accept", icon: "check", run: (ids) => void decide(ids, "accepted") },
        { id: "waitlisted", label: "Waiting list", icon: "clock", run: (ids) => void decide(ids, "waitlisted") },
        { id: "rejected", label: "Reject", icon: "x", danger: true, run: (ids) => void decide(ids, "rejected") },
        ...(unsent.length ? [{ id: "receipt", label: "Send receipt", icon: "send" as const, run: (ids: string[]) => {
          const xs = receiptable(subs.data ?? [], ids);
          if (xs.length) {
            setReceipts(xs);
          } else {
            toast.toast({ text: "These talks have had their receipt, or are held." });
          }
        } }] : []),
      ]
    : [];
  return (
    <div className="cf-talks">
      <div className="cf-bar">
        <span className="fm-muted ui-tnum">
          {count(c.talks, "talk")}
          {rows.length > c.talks ? `, ${rows.length - c.talks} held` : ""}
        </span>
        <HelpTip id="conferences.talks" />
        <span className="ui-toolbar-gap" />
        {admin && unsent.length > 0 && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => setReceipts(unsent)}>
            <Icon name="send" size={14} /> Send receipts ({unsent.length})
          </button>
        )}
        {admin && forms.length > 0 && config && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => setImporting(true)}>
            <Icon name="plus" size={14} /> Bring in proposals{proposals ? ` (${proposals})` : ""}
          </button>
        )}
      </div>
      {rows.length === 0 ? (
        <EmptyState icon="form" text={c.calls.length === 0 ? "The conference has no call for papers yet. Choose its forms with Edit." : "No talk has been submitted yet. Submissions appear here as they come in."} />
      ) : (
        <DataTable
          noun={["talk", "talks"]}
          icon="form"
          columns={columns}
          rows={rows}
          env={env}
          views={views ?? [defaultView]}
          activeView={active}
          onActiveViewChange={setActive}
          onViewsChange={setViews}
          pinned="title"
          height={Math.max(320, (typeof window === "undefined" ? 800 : window.innerHeight) - 330)}
          openRow={peek || undefined}
          onOpen={(id) => setQuery({ talk: id })}
          onShownChange={setOrder}
          onCellChange={() => {
            throw new Error("A talk is changed in its side panel.");
          }}
          bulkActions={bulk}
        />
      )}
      {s && (
        <PeekPanel
          title={titles.get(s.id) ?? "Talk"}
          label={titles.get(s.id) ?? "Talk"}
          subtitle={
            <>
              <Chip hue={TALK_STATES.find((o) => o.value === talkState(s))?.color ?? "gray"}>{TALK_STATES.find((o) => o.value === talkState(s))?.label}</Chip>
              <span>{speaker}</span>
              <span>{withZone(formatDateTime(s.at))}</span>
            </>
          }
          position={nb?.position}
          onPrev={nb?.prev ? () => setQuery({ talk: nb.prev }) : undefined}
          onNext={nb?.next ? () => setQuery({ talk: nb.next }) : undefined}
          onClose={() => setQuery({ talk: undefined })}
          actions={
            <>
              {admin && closed && s.status !== "held" && (
                <Select
                  label="Decision"
                  value={s.decision ?? null}
                  clearable
                  placeholder="Undecided"
                  options={(Object.keys(DECISION_LABEL) as Decision[]).map((d) => ({ value: d, label: DECISION_LABEL[d] }))}
                  onChange={(d) => void decide([s.id], (d ?? "") as Decision | "")}
                />
              )}
              {!closed && s.reviewing && s.status !== "held" && (
                <button type="button" className="ui-btn ui-btn-small" onClick={() => setQuery({ tab: "evaluation", form: s.form_id, sub: s.id, talk: undefined })}>
                  <Icon name="star" size={14} /> {s.my_review ? "Change your score" : "Score it"}
                </button>
              )}
            </>
          }
        >
          <div className="cf-peek">
            {s.reviewing && s.status !== "held" && (
              <section>
                <h3 className="ui-micro">Scores</h3>
                {s.blind ? (
                  <p className="fm-muted">{s.stats.count ? `${count(s.stats.count, "score")} hidden until you score the talk.` : "Nobody has scored it yet."}</p>
                ) : (
                  <>
                    <StatsLine s={s} />
                    <ReviewList reviews={s.reviews ?? []} />
                  </>
                )}
              </section>
            )}
            {s.receipt && (
              <section>
                <h3 className="ui-micro">Receipt</h3>
                <p>
                  {receiptLine(s, (at) => (at.length > 10 ? withZone(formatDateTime(at)) : formatDateTime(at)))}
                </p>
                {admin && s.mail_marked_by && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => void unmark(s)}>
                    <Icon name="undo" size={14} /> It was not sent
                  </button>
                )}
                {admin && receiptable([s]).length > 0 && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={() => setReceipts([s])}>
                    <Icon name="send" size={14} /> Send the receipt
                  </button>
                )}
              </section>
            )}
            <SubmissionDetail s={s} form={form} navigate={navigate} />
          </div>
        </PeekPanel>
      )}
      {importing && config && (
        <ImportProposals
          forms={forms}
          pipelines={config.pipelines.filter((p) => !p.archived || p.kind === "cfp")}
          onClose={() => setImporting(false)}
          onPipelines={onConfig}
          onDone={() => {
            setImporting(false);
            void changed();
          }}
        />
      )}
      {receipts && (
        <ReceiptDialog
          talks={receipts}
          onClose={() => setReceipts(null)}
          onSent={() => {
            setReceipts(null);
            void changed();
          }}
          onUndone={() => void changed()}
        />
      )}
    </div>
  );
}
