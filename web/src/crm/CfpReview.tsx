// The CFP review (crm-ux.md 9.7): blind scoring one submission at a time
// by keyboard (1–5, Enter saves and opens the next unscored one), the
// others' scores revealed only after one's own; and the results for the
// chair: sorted by the average or the median, the spread flagged when the
// reviewers disagree, and the shortlist that moves the deals' stage.
// A reviewer may abstain or declare a conflict of interest (the server
// also finds one when a speaker works where the reviewer does); the talk
// then leaves their list. Closing the review locks the scores and shows the
// speakers to the admins, who decide (accept, reject, waiting list), send
// the decision mails after a preview and promote from the waiting list.

import { useEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { crmHref, sectionHref, type Route } from "../routes";
import { Badge, Chip, EmptyState, ErrorState, Icon, Kbd, Modal, Segmented, Select, Skeleton, useShortcut, useToast } from "../ui";
import { formsApi, type DealOption, type Decision, type DecisionMailView, type FormView, type Review, type Submission } from "./formsApi";
import type { CRMConfig } from "./types";
import { answerText, BLIND_TEXT, CONFLICT_TEXT, isIdentityField, REVIEWER_ROLE_TEXT, nextUnscored, reviewOrder, SCORE_LABEL, speakerLabels, titleOf } from "./formlogic";
import { errorText, useLoad } from "./useLoad";
import { count, formatDateTime } from "../ui/format";

export const DECISION_LABEL: Record<Decision, string> = { accepted: "Accepted", rejected: "Rejected", waitlisted: "Waiting list" };

/** ReviewSetup: who reviews, how it is blind, how conflicts are handled
 *  and when the form closes, with the way to change it in Settings. */
export function ReviewSetup({ form }: { form: FormView }) {
  const { navigate } = useSales();
  const reviewers = form.reviewers ?? [];
  const settings = sectionHref("forms", undefined, form.id, { tab: "settings" });
  return (
    <section className="cfp-setup" aria-labelledby="cfp-setup-h">
      <div className="cfp-setup-head">
        <h2 id="cfp-setup-h" className="fm-h2">
          Review setup
        </h2>
        <a
          className="ui-btn ui-btn-small"
          href={settings}
          onClick={(e) => {
            e.preventDefault();
            navigate(settings);
          }}
        >
          Change in Settings
        </a>
      </div>
      <dl className="cfp-setup-list">
        <dt>Reviewers</dt>
        <dd>{reviewers.length ? reviewers.join(", ") : "Nobody yet. Name the program committee in Settings."}</dd>
        <dt>Blind review</dt>
        <dd>{BLIND_TEXT}</dd>
        <dt>Conflicts of interest</dt>
        <dd>{CONFLICT_TEXT}</dd>
        <dt>Deadline</dt>
        <dd>{form.deadline ? `${formatDateTime(form.deadline)}, Anywhere on Earth` : "None: the form takes submissions until it is switched off."}</dd>
        <dt>Reviewer role</dt>
        <dd>{REVIEWER_ROLE_TEXT}</dd>
      </dl>
    </section>
  );
}

/** CfpReview: the committee's scoring and its results, as the two modes of a
 *  switch; with only, one of them alone (a conference's Evaluation and
 *  Decisions tabs). onChanged hears of a score, a decision and the review
 *  being closed or opened. */
export default function CfpReview({ form: initial, route, config, only, onChanged }: { form: FormView; route: Route; config?: CRMConfig; only?: "review" | "results"; onChanged?: () => void }) {
  const { setQuery, state } = useSales();
  const mode = only ?? (route.query.mode === "results" ? "results" : "review");
  // The form as the committee's actions change it (closing the review).
  const [form, setForm] = useState(initial);
  useEffect(() => setForm(initial), [initial]);
  // What is held for review (a test, a duplicate) is not the committee's yet.
  const subs = useLoad(() => formsApi.submissions({ form: form.id, limit: 1000 }).then((xs) => xs.filter((x) => x.status !== "held")), [form.id]);
  const saved = (s: Submission) => {
    subs.set((xs) => xs.map((x) => (x.id === s.id ? s : x)));
    onChanged?.();
  };
  const changed = () => {
    void subs.reload();
    onChanged?.();
  };
  if (!form.review) {
    return <EmptyState icon="star" text="Reviews are off for this form. Switch on scoring by the program committee in Settings and publish." secondary={{ label: "Open Settings", run: () => setQuery({ tab: "settings" }) }} />;
  }
  if (subs.error && !subs.data) {
    return <ErrorState text={`The submissions could not be loaded. ${subs.error.detail}`} code={subs.error.code} details={subs.error.debug || subs.error.raw} onRetry={() => void subs.reload()} />;
  }
  return (
    <div className="cfp">
      {state.role !== "reviewer" && !only && <ReviewSetup form={form} />}
      {!only && (
      <div className="fs-bar">
        <Segmented
          label="Review mode"
          value={mode}
          onChange={(v) => setQuery({ mode: v === "review" ? undefined : v, sub: undefined })}
          items={[
            { id: "review", label: "Score" },
            { id: "results", label: "Results" },
          ]}
        />
      </div>
      )}
      {!subs.data && <Skeleton shape="text" count={8} />}
      {subs.data && subs.data.length === 0 && <EmptyState icon="form" text="No talk has been submitted yet. Submissions appear here as they come in." />}
      {subs.data && subs.data.length > 0 && mode === "review" && (
        <Scoring
          form={form}
          subs={subs.data}
          route={route}
          onSaved={saved}
          onLeft={(id) => {
            subs.set((xs) => xs.filter((x) => x.id !== id));
            onChanged?.();
          }}
          reload={changed}
        />
      )}
      {subs.data && subs.data.length > 0 && mode === "results" && (
        <Results form={form} setForm={setForm} subs={subs.data} config={config} onSaved={saved} reload={changed} openTalk={(id) => setQuery(only ? { tab: undefined, talk: id } : { mode: undefined, sub: id })} />
      )}
    </div>
  );
}

// ---- scoring ----

function Scoring({ form, subs, route, onSaved, onLeft, reload }: { form: FormView; subs: Submission[]; route: Route; onSaved: (s: Submission) => void; onLeft: (id: string) => void; reload: () => void }) {
  const { state, setQuery, canWrite: editor } = useSales();
  const closed = !!form.review_closed_at;
  // A reviewer scores the forms naming them without any other right.
  const canWrite = (editor || state.role === "reviewer") && !closed;
  const toast = useToast();
  const me = state.me;
  const order = useMemo(() => reviewOrder(subs.map((s) => s.id), me), [subs, me]);
  const scored = useMemo(() => new Set(subs.filter((s) => s.my_review).map((s) => s.id)), [subs]);
  const labels = useMemo(() => speakerLabels(subs), [subs]);
  const current = route.query.sub && order.includes(route.query.sub) ? route.query.sub : nextUnscored(order, scored, null) ?? order[0];
  const s = subs.find((x) => x.id === current);
  const [score, setScore] = useState<number | null>(s?.my_review?.score ?? null);
  const [comment, setComment] = useState(s?.my_review?.comment ?? "");
  const [saving, setSaving] = useState(false);
  const [conflictAsk, setConflictAsk] = useState(false);
  const [reason, setReason] = useState("");
  const commentRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    setScore(s?.my_review?.abstain ? null : (s?.my_review?.score ?? null));
    setComment(s?.my_review?.comment ?? "");
  }, [s?.id]);
  const idx = order.indexOf(current);
  const go = (id: string | null | undefined) => id && setQuery({ sub: id });
  const allDone = scored.size === order.length;

  // Saving moves on at once and stores the score behind it, so a reviewer
  // typing 4, Enter, 3, Enter never waits for the server.
  const save = async (next: boolean, abstain = false) => {
    if (!s || (score === null && !abstain) || !canWrite) {
      if (score === null && canWrite) {
        toast.toast({ tone: "error", text: "Give a score from 1 to 5 first, or abstain with A." });
      }
      return;
    }
    const id = s.id;
    const [sc, cm] = [score ?? 0, comment];
    if (next) {
      const after = new Set(scored);
      after.add(id);
      const n = nextUnscored(order, after, id);
      if (n) {
        go(n);
      } else {
        toast.toast({ tone: "success", text: `You scored all ${count(order.length, "submission")}.` });
      }
    }
    setSaving(true);
    try {
      onSaved(await (abstain ? formsApi.abstain(id, cm) : formsApi.review(id, sc, cm)));
    } catch (e) {
      toast.toast({
        tone: "error",
        text: `The score of ${titleOf(form, s)} was not saved: ${errorText(e)}`,
        actions: [{ label: "Open it", run: () => go(id) }],
      });
    } finally {
      setSaving(false);
    }
  };

  for (const n of [1, 2, 3, 4, 5]) {
    // eslint-disable-next-line react-hooks/rules-of-hooks
    useShortcut(String(n), () => setScore(n), { label: `Score ${n}: ${SCORE_LABEL[n]}`, group: "CFP review", id: `cfp:${n}` });
  }
  useShortcut("enter", () => void save(true), { label: "Save and open the next unscored", group: "CFP review", enabled: !conflictAsk });
  useShortcut("mod+enter", () => void save(true), { label: "Save and open the next unscored", group: "CFP review", allowInInput: true, id: "cfp:mod-enter" });
  useShortcut("arrowright", () => go(order[idx + 1]), { label: "Next submission", group: "CFP review" });
  useShortcut("arrowleft", () => go(order[idx - 1]), { label: "Previous submission", group: "CFP review" });
  useShortcut("s", () => go(nextUnscored(order, new Set([...scored, current]), current)), { label: "Skip", group: "CFP review" });
  useShortcut("c", () => commentRef.current?.focus(), { label: "Write a comment", group: "CFP review" });
  useShortcut("a", () => void save(true, true), { label: "Abstain and open the next unscored", group: "CFP review", enabled: !conflictAsk });

  // declare takes the talk out of the reviewer's list; the toast takes it back.
  const declare = async () => {
    if (!s) {
      return;
    }
    const id = s.id;
    const title = titleOf(form, s);
    setConflictAsk(false);
    try {
      await formsApi.declareConflict(id, reason.trim());
    } catch (e) {
      toast.toast({ tone: "error", text: `The conflict of interest was not recorded: ${errorText(e)}` });
      return;
    }
    setReason("");
    const n = nextUnscored(order, new Set([...scored, id]), id);
    onLeft(id);
    go(n ?? undefined);
    toast.change(`"${title}" left your list: you declared a conflict of interest`, async () => {
      await formsApi.withdrawConflict(id);
      reload();
    });
  };

  if (!s) {
    return null;
  }
  const shown = form.fields.filter((f) => f.type !== "hidden" && f.type !== "speakers" && !isIdentityField(f) && f.maps_to !== "deal.title");
  const chips = shown.filter((f) => f.type === "select" || f.type === "multiselect");
  const texts = shown.filter((f) => f.type !== "select" && f.type !== "multiselect" && f.type !== "consent" && f.type !== "checkbox");
  return (
    <div className="cfp-grid">
      <div className="cfp-progress" role="status">
        <span className="ui-tnum">
          {idx + 1} of {order.length}
        </span>
        <span className="cfp-dot">·</span>
        <span className="ui-tnum">{scored.size} scored by you</span>
        {allDone && <Badge tone="success">You scored every submission</Badge>}
        <span className="cfp-bar" aria-hidden="true">
          <span style={{ width: `${(scored.size / order.length) * 100}%` }} />
        </span>
        <button type="button" className="ui-btn ui-btn-small" onClick={() => go(nextUnscored(order, new Set([...scored, current]), current))} title="Skip (S)">
          Skip
        </button>
      </div>
      <article className="cfp-talk" aria-labelledby="cfp-title">
        <h2 id="cfp-title" className="cfp-title">
          {titleOf(form, s)}
        </h2>
        <div className="cfp-chips">
          {chips.flatMap((f) => {
            const v = s.answers[f.key];
            const xs = Array.isArray(v) ? v.map(String) : v ? [String(v)] : [];
            return xs.map((x) => (
              <Chip key={`${f.key}:${x}`} hue="blue" title={f.label}>
                {x}
              </Chip>
            ));
          })}
        </div>
        {texts.map((f) => {
          const v = answerText(s.answers[f.key]);
          return v ? (
            <section key={f.key} className="cfp-sec">
              <h3 className="ui-micro">{f.label}</h3>
              <p className="ui-multiline">{v}</p>
            </section>
          ) : null;
        })}
        {s.speakers_hidden ? (
          <p className="cfp-speaker">
            <Icon name="eye-off" size={14} /> {labels.get(s.id)}: name, company, bio and links are hidden while reviewing.
          </p>
        ) : (
          <p className="cfp-speaker">{speakerOf(form, s)}</p>
        )}
      </article>
      <aside className="cfp-side" aria-label="Your score">
        {closed && <p className="fm-hint">The review is closed, so the scores are locked.</p>}
        <h3 className="ui-micro">Your score</h3>
        <div className="cfp-stars" role="radiogroup" aria-label="Score from 1 to 5">
          {[1, 2, 3, 4, 5].map((n) => (
            <button key={n} type="button" role="radio" aria-checked={score === n} className={`cfp-star${score !== null && n <= score ? " cfp-star-on" : ""}`} onClick={() => setScore(n)} title={`${n}: ${SCORE_LABEL[n]} (${n})`} disabled={!canWrite}>
              <Icon name="star" size={20} />
              <span className="cfp-star-n">{n}</span>
            </button>
          ))}
        </div>
        <p className="cfp-score-label" aria-live="polite">
          {score ? SCORE_LABEL[score] : s.my_review?.abstain ? "You abstained" : "Press 1 to 5, or A to abstain"}
        </p>
        <label className="fm-field">
          <span className="fm-label">Comment for the committee</span>
          <textarea ref={commentRef} className="ui-input fm-textarea" rows={4} value={comment} disabled={!canWrite} onChange={(e) => setComment(e.target.value)} onKeyDown={(e) => e.key === "Escape" && (e.target as HTMLElement).blur()} />
        </label>
        <div className="cfp-nav">
          <button type="button" className="ui-btn" disabled={idx <= 0} onClick={() => go(order[idx - 1])} title="Previous (←)">
            <Icon name="arrow-left" size={14} /> Previous
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={saving || score === null || !canWrite} onClick={() => void save(true)}>
            Save and next <Kbd keys="enter" />
          </button>
        </div>
        {canWrite && (
          <div className="cfp-nav">
            <button type="button" className="ui-btn ui-btn-small" disabled={saving} onClick={() => void save(true, true)} title="Abstain (A)">
              Abstain <Kbd keys="a" />
            </button>
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setConflictAsk(true)}>
              I have a conflict of interest
            </button>
          </div>
        )}
        <Modal
          open={conflictAsk}
          onClose={() => setConflictAsk(false)}
          title="Declare a conflict of interest"
          footer={
            <>
              <button type="button" className="ui-btn" onClick={() => setConflictAsk(false)}>
                Cancel
              </button>
              <button type="button" className="ui-btn ui-btn-primary" onClick={() => void declare()}>
                Declare and skip this talk
              </button>
            </>
          }
        >
          <p>The talk leaves your list, and any score you gave it stops counting. The admins see your reason once the review is closed.</p>
          <label className="fm-field">
            <span className="fm-label">Reason (optional)</span>
            <input className="ui-input" data-autofocus value={reason} onChange={(e) => setReason(e.target.value)} onKeyDown={(e) => {
                if (e.key === "Enter") {
                  // The review's own Enter (save and next) must not see it.
                  e.preventDefault();
                  e.stopPropagation();
                  void declare();
                }
              }} placeholder="For example: a colleague, a client, a friend" />
          </label>
        </Modal>
        <section className="cfp-others" aria-live="polite">
          <h3 className="ui-micro">Other reviewers</h3>
          {s.blind ? (
            <p className="fm-muted">
              {s.stats.count ? `${s.stats.count} ${s.stats.count === 1 ? "score is" : "scores are"} hidden until you score.` : "Nobody has scored it yet."}
            </p>
          ) : (
            <>
              <StatsLine s={s} />
              <ReviewList reviews={(s.reviews ?? []).filter((r) => r.by !== me)} />
            </>
          )}
        </section>
      </aside>
    </div>
  );
}

/** ReviewList: the scores and comments, one a reviewer. */
export function ReviewList({ reviews }: { reviews: Review[] }) {
  return (
    <ul className="cfp-reviews">
      {reviews.map((r) => (
        <li key={r.by}>
          <span className="cfp-r-score ui-tnum">{r.abstain ? "–" : r.score}</span>
          <span className="cfp-r-by">
            {r.by}
            {r.abstain ? " abstained" : ""}
          </span>
          {r.comment && <p className="ui-multiline">{r.comment}</p>}
        </li>
      ))}
    </ul>
  );
}

export function StatsLine({ s }: { s: Submission }) {
  const f = (x: number | null) => (x === null || x === undefined ? "–" : x.toFixed(x % 1 ? 2 : 0));
  return (
    <p className="cfp-stats ui-tnum">
      Average {f(s.stats.average)} · median {f(s.stats.median)} · spread {f(s.stats.stdev)} · {s.stats.count} {s.stats.count === 1 ? "score" : "scores"}
      {s.stats.abstained ? ` · ${s.stats.abstained} abstained` : ""}
      {s.excluded ? ` · ${s.excluded} left out for a conflict of interest` : ""}
      {s.stats.split && (
        <Badge tone="warning" title="The scores are a standard deviation of 1 or more apart">
          Disagree
        </Badge>
      )}
    </p>
  );
}

// ---- results ----

/** speakerOf: the speaker, their company and the co-speakers, from the
 *  answers the server sends once the review is closed (to admins only). */
export function speakerOf(form: FormView, s: Submission): string {
  const name = form.fields.find((f) => f.maps_to === "person.name") ?? form.fields.find((f) => f.maps_to === "person.first_name");
  const last = form.fields.find((f) => f.maps_to === "person.last_name");
  const co = form.fields.find((f) => f.type === "speakers");
  const n = [name ? answerText(s.answers[name.key]) : "", last ? answerText(s.answers[last.key]) : ""].filter(Boolean).join(" ") || s.person || "";
  const others = co ? answerText(s.answers[co.key]) : "";
  return `${n}${s.company ? `, ${s.company}` : ""}${others ? ` with ${others}` : ""}`;
}

function Results({ form, setForm, subs, config, onSaved, reload, openTalk }: { form: FormView; setForm: (f: FormView) => void; subs: Submission[]; config?: CRMConfig; onSaved: (s: Submission) => void; reload: () => void; openTalk: (id: string) => void }) {
  const { state, navigate, canWrite } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const closed = !!form.review_closed_at;
  const [by, setBy] = useState<"average" | "median">("average");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [closeAsk, setCloseAsk] = useState(false);
  const [preview, setPreview] = useState(false);
  const pipeline = (config?.pipelines ?? []).find((p) => p.id === form.target.pipeline_id);
  const stages = (pipeline?.stages ?? []).filter((s) => !s.kind || s.kind === "open");
  const shortlist = stages.find((s) => /short/i.test(s.name)) ?? stages[Math.min(2, stages.length - 1)];
  const [stage, setStage] = useState<string | null>(shortlist?.id ?? null);
  const deals = useLoad<DealOption[]>(() => (pipeline ? formsApi.deals({ pipeline_id: pipeline.id, limit: 2000 }) : Promise.resolve([])), [pipeline?.id]);
  const dealStage = new Map((deals.data ?? []).map((d) => [d.id, d.stage_name ?? ""]));
  const labels = useMemo(() => speakerLabels(subs), [subs]);
  const scoredByMe = subs.filter((s) => s.my_review).length;
  const rows = useMemo(() => {
    const key = (s: Submission) => (by === "median" ? s.stats.median : s.stats.average) ?? -1;
    return [...subs].sort((a, b) => key(b) - key(a) || b.stats.count - a.stats.count);
  }, [subs, by]);
  const who = (s: Submission) => (s.speakers_hidden ? (labels.get(s.id) ?? "") : speakerOf(form, s));
  const trackField = form.fields.find((f) => /track/.test(f.key));
  const waiting = subs.filter((s) => s.decision === "waitlisted").length;
  const unsent = subs.filter((s) => s.decision && s.decision !== s.decision_sent).length;

  const move = async () => {
    if (!stage || !pipeline) {
      return;
    }
    const xs = subs.filter((s) => picked.has(s.id) && s.deal_id);
    const missing = picked.size - xs.length;
    const before = new Map(xs.map((s) => [s.deal_id as string, (deals.data ?? []).find((d) => d.id === s.deal_id)]));
    const failed: string[] = [];
    await Promise.all(xs.map((s) => formsApi.moveDeal(s.deal_id as string, stage, pipeline.id).catch((e) => failed.push(errorText(e)))));
    const name = stages.find((x) => x.id === stage)?.name ?? "the stage";
    if (failed.length) {
      toast.toast({ tone: "error", text: `${failed.length} of ${count(xs.length, "deal")} could not be moved to ${name}. ${failed[0]}` });
    } else {
      toast.change(`${xs.length} ${xs.length === 1 ? "talk" : "talks"} moved to ${name}${missing ? `; ${missing} without a deal stayed` : ""}`, async () => {
        const stageIds = new Map((pipeline?.stages ?? []).map((st) => [st.name, st.id]));
        await Promise.all(
          [...before.entries()].map(([id, d]) => {
            const back = d?.stage_name ? stageIds.get(d.stage_name) : undefined;
            return back ? formsApi.moveDeal(id, back, pipeline?.id) : Promise.resolve();
          }),
        );
        await deals.reload();
      });
    }
    setPicked(new Set());
    await deals.reload();
    reload();
  };

  const setClosed = async (on: boolean) => {
    setCloseAsk(false);
    try {
      setForm(await formsApi.closeReview(form.id, on));
      toast.toast({ text: on ? "The review is closed: the scores are locked and the speakers are shown to the admins." : "The review is open again: the scores can be changed and the speakers are hidden." });
      reload();
    } catch (e) {
      toast.toast({ tone: "error", text: `The review was not ${on ? "closed" : "reopened"}: ${errorText(e)}` });
    }
  };

  const decide = async (s: Submission, d: Decision | "") => {
    const before = s.decision ?? "";
    try {
      onSaved(await formsApi.setDecision(s.id, d));
      toast.change(`${titleOf(form, s)}: ${d ? DECISION_LABEL[d] : "no decision"}`, async () => {
        onSaved(await formsApi.setDecision(s.id, before));
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The decision on ${titleOf(form, s)} was not saved: ${errorText(e)}` });
    }
  };

  const promote = async () => {
    try {
      const x = await formsApi.promoteWaitlist(form.id);
      onSaved(x);
      toast.toast({ text: `${titleOf(form, x)} moved from the waiting list to accepted. Its mail goes with the next Send decisions.` });
    } catch (e) {
      toast.toast({ tone: "error", text: `Nobody was promoted: ${errorText(e)}` });
    }
  };

  return (
    <div className="cfp-results">
      <div className="cfp-results-bar">
        <span className="fm-muted ui-tnum">
          {subs.length} submissions · you scored {scoredByMe}
        </span>
        <Segmented
          label="Rank by"
          value={by}
          onChange={setBy}
          items={[
            { id: "average", label: "Average" },
            { id: "median", label: "Median" },
          ]}
        />
        {closed ? <Badge tone="neutral">Review closed</Badge> : <Badge tone="accent">Review open</Badge>}
        <span className="ui-toolbar-gap" />
        {admin && closed && (
          <>
            <button type="button" className="ui-btn ui-btn-small" disabled={waiting === 0} onClick={() => void promote()} title="Accept the best scored talk on the waiting list">
              Promote from waiting list
            </button>
            <button type="button" className="ui-btn ui-btn-small ui-btn-primary" disabled={unsent === 0} onClick={() => setPreview(true)}>
              Send decisions{unsent ? ` (${unsent})` : ""}
            </button>
          </>
        )}
        {admin && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => (closed ? void setClosed(false) : setCloseAsk(true))}>
            {closed ? "Reopen the review" : "Close the review"}
          </button>
        )}
      </div>
      {canWrite && pipeline && (
        <div className="cfp-results-bar">
          <span className="fm-muted">{picked.size} selected</span>
          <Select label="Move to stage" value={stage} options={stages.map((s) => ({ value: s.id, label: s.name }))} onChange={setStage} />
          <button type="button" className="ui-btn ui-btn-small" disabled={picked.size === 0 || !stage} onClick={() => void move()}>
            Move to {stages.find((s) => s.id === stage)?.name ?? "stage"}
          </button>
        </div>
      )}
      {!closed && scoredByMe < subs.length && <p className="fm-hint">The scores of a talk stay hidden from you until you score it yourself.</p>}
      <div className="cfp-table-wrap">
        <table className="fm-table cfp-table">
          <thead>
            <tr>
              <th aria-label="Select" />
              <th className="ui-micro">Talk</th>
              <th className="ui-micro">Speaker</th>
              {trackField && <th className="ui-micro">{trackField.label}</th>}
              <th className="ui-micro fm-num">{by === "median" ? "Median" : "Average"}</th>
              <th className="ui-micro fm-num">Scores</th>
              <th className="ui-micro fm-num">Spread</th>
              <th className="ui-micro fm-num">Yours</th>
              <th className="ui-micro">Stage</th>
              {closed && <th className="ui-micro">Decision</th>}
            </tr>
          </thead>
          <tbody>
            {rows.map((s) => {
              const v = by === "median" ? s.stats.median : s.stats.average;
              return (
                <tr key={s.id} className={picked.has(s.id) ? "fm-row-on" : undefined}>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={`Select ${titleOf(form, s)}`}
                      checked={picked.has(s.id)}
                      onChange={(e) =>
                        setPicked((p) => {
                          const n = new Set(p);
                          if (e.target.checked) {
                            n.add(s.id);
                          } else {
                            n.delete(s.id);
                          }
                          return n;
                        })
                      }
                    />
                  </td>
                  <td>
                    <button type="button" className="ui-link-btn cfp-tlink" onClick={() => openTalk(s.id)}>
                      {titleOf(form, s)}
                    </button>
                  </td>
                  <td className={s.speakers_hidden ? "fm-muted" : undefined}>
                    {who(s)}
                    {(s.conflicts ?? []).map((c) => (
                      <Badge key={c.by} tone="warning" title={c.reason ? `${c.by}: ${c.reason}` : c.by}>
                        {c.auto ? `${c.by}: same company` : `${c.by}: conflict`}
                      </Badge>
                    ))}
                  </td>
                  {trackField && <td className="fm-muted">{answerText(s.answers[trackField.key])}</td>}
                  <td className="fm-num ui-tnum">{s.blind ? <span className="ui-faint" title="Score it to see the others">hidden</span> : v === null ? "–" : v.toFixed(2)}</td>
                  <td className="fm-num ui-tnum">
                    {s.stats.count}
                    {s.stats.abstained ? <span className="ui-faint" title="Abstained">{` +${s.stats.abstained}`}</span> : null}
                  </td>
                  <td className="fm-num ui-tnum">
                    {s.blind || s.stats.stdev === null ? "–" : s.stats.stdev.toFixed(2)}
                    {s.stats.split && !s.blind && (
                      <Badge tone="warning" title="The reviewers disagree">
                        split
                      </Badge>
                    )}
                  </td>
                  <td className="fm-num ui-tnum">{s.my_review ? (s.my_review.abstain ? "abstained" : s.my_review.score) : <span className="ui-faint">–</span>}</td>
                  <td>
                    {s.deal_id ? (
                      <a
                        className="ui-link"
                        href={crmHref("deals", s.deal_id)}
                        onClick={(e) => {
                          if (!e.metaKey && !e.ctrlKey) {
                            e.preventDefault();
                            navigate(crmHref("deals", s.deal_id as string));
                          }
                        }}
                      >
                        {dealStage.get(s.deal_id) || "Open the deal"}
                      </a>
                    ) : (
                      <span className="ui-faint">{s.speakers_hidden ? "Hidden" : "No deal"}</span>
                    )}
                  </td>
                  {closed && (
                    <td className="cfp-decision">
                      {admin ? (
                        <Select
                          label={`Decision on ${titleOf(form, s)}`}
                          value={s.decision ?? null}
                          clearable
                          placeholder="Undecided"
                          options={(Object.keys(DECISION_LABEL) as Decision[]).map((d) => ({ value: d, label: DECISION_LABEL[d] }))}
                          onChange={(d) => void decide(s, (d ?? "") as Decision | "")}
                        />
                      ) : s.decision ? (
                        DECISION_LABEL[s.decision]
                      ) : (
                        <span className="ui-faint">Undecided</span>
                      )}
                      {s.decision_sent && <span className="ui-faint">{s.decision_sent === s.decision ? " mailed" : ` mailed: ${DECISION_LABEL[s.decision_sent]}`}</span>}
                      {s.decision_mail_error && (
                        <Badge tone="danger" title={s.decision_mail_error}>
                          not sent
                        </Badge>
                      )}
                    </td>
                  )}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {!pipeline && <p className="fm-hint">The form creates no deals in a pipeline, so the shortlist cannot move them; set the target in Settings.</p>}
      <p className="ui-faint fm-hint">
        {closed
          ? `The review was closed${form.review_closed_by ? ` by ${form.review_closed_by}` : ""} on ${form.review_closed_at?.slice(0, 10)}; the scores are locked.`
          : admin
            ? "Scores stay editable until you close the review. Closing it locks them and shows you the speakers."
            : "Scores stay editable until an admin closes the review."}
      </p>
      <Modal
        open={closeAsk}
        onClose={() => setCloseAsk(false)}
        title="Close the review?"
        footer={
          <>
            <button type="button" className="ui-btn" onClick={() => setCloseAsk(false)}>
              Cancel
            </button>
            <button type="button" className="ui-btn ui-btn-primary" data-autofocus onClick={() => void setClosed(true)}>
              Close the review
            </button>
          </>
        }
      >
        <p>The reviewers can no longer change their scores. The admins see the speakers and can then decide on each talk. You can reopen the review later.</p>
      </Modal>
      {preview && (
        <DecisionPreview
          form={form}
          onClose={() => setPreview(false)}
          onSent={() => {
            setPreview(false);
            reload();
          }}
        />
      )}
    </div>
  );
}

/** DecisionPreview: the mails Send decisions will send, one per talk, to
 *  the speaker and the co-speakers, from the service mailbox. */
function DecisionPreview({ form, onClose, onSent }: { form: FormView; onClose: () => void; onSent: () => void }) {
  const toast = useToast();
  const mails = useLoad<DecisionMailView[] | null>(() => formsApi.decisionMails(form.id), [form.id]);
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const list = mails.data ?? [];
  const ready = list.filter((m) => !m.problem);
  const send = async () => {
    setBusy(true);
    try {
      const res = await formsApi.sendDecisions(form.id);
      if (res.failed) {
        toast.toast({ tone: "error", text: `${res.sent} sent, ${res.failed} failed: ${res.errors?.[0] ?? "see the talks marked Not sent"}.` });
      } else {
        toast.toast({ tone: "success", text: `${res.sent} decision ${res.sent === 1 ? "mail" : "mails"} sent.` });
      }
      onSent();
    } catch (e) {
      toast.toast({ tone: "error", text: `The decisions were not sent: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      width={680}
      title="Send decisions"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" data-autofocus disabled={busy || ready.length === 0} onClick={() => void send()}>
            Send {ready.length} {ready.length === 1 ? "mail" : "mails"}
          </button>
        </>
      }
    >
      {mails.error && <ErrorState text={`The mails could not be prepared: ${mails.error.detail}`} code={mails.error.code} onRetry={() => void mails.reload()} />}
      {!mails.data && !mails.error && <Skeleton shape="text" count={4} />}
      {mails.data !== undefined && !mails.error && list.length === 0 && <p>Every decision has been mailed. A changed decision appears here again.</p>}
      {list.length > 0 && (
        <>
          <p>Each speaker and co-speaker gets the mail of their talk's decision from the service mailbox. The texts come from the form's Settings.</p>
          <ul className="cfp-mails">
            {list.map((m) => (
              <li key={m.submission_id}>
                <button type="button" className="ui-link-btn" aria-expanded={open === m.submission_id} onClick={() => setOpen(open === m.submission_id ? null : m.submission_id)}>
                  {m.talk || m.name}
                </button>{" "}
                <Badge tone={m.decision === "accepted" ? "success" : m.decision === "rejected" ? "neutral" : "warning"}>{DECISION_LABEL[m.decision]}</Badge>{" "}
                {m.problem ? <span className="ui-faint">Not sent: {m.problem}</span> : <span className="ui-faint">{m.to.join(", ")}</span>}
                {open === m.submission_id && (
                  <div className="cfp-mail">
                    <p>
                      <strong>{m.subject}</strong>
                    </p>
                    <p className="ui-multiline">{m.body}</p>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
    </Modal>
  );
}
