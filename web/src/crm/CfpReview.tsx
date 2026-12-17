// The CFP review (crm-ux.md 9.7): blind scoring one submission at a time
// by keyboard (1–5, Enter saves and opens the next unscored one), the
// others' scores revealed only after one's own; and the results for the
// chair: sorted by the average or the median, the spread flagged when the
// reviewers disagree, and the shortlist that moves the deals' stage.

import { useEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { crmHref, type Route } from "../routes";
import { Badge, Chip, EmptyState, ErrorState, Icon, Kbd, Segmented, Select, Skeleton, useShortcut, useToast } from "../ui";
import { formsApi, type DealOption, type FormView, type Submission } from "./formsApi";
import type { CRMConfig } from "./types";
import { answerText, isIdentityField, nextUnscored, reviewOrder, SCORE_LABEL, speakerLabels, titleOf } from "./formlogic";
import { errorText, useLoad } from "./useLoad";
import { count } from "../ui/format";

export default function CfpReview({ form, route, config }: { form: FormView; route: Route; config?: CRMConfig }) {
  const { setQuery } = useSales();
  const mode = route.query.mode === "results" ? "results" : "review";
  const subs = useLoad(() => formsApi.submissions({ form: form.id, limit: 1000 }), [form.id]);
  if (!form.review) {
    return <EmptyState icon="star" text="Reviews are off for this form. Switch on scoring by the program committee in Settings and publish." secondary={{ label: "Open Settings", run: () => setQuery({ tab: "settings" }) }} />;
  }
  if (subs.error && !subs.data) {
    return <ErrorState text={`The submissions could not be loaded. ${subs.error.detail}`} code={subs.error.code} details={subs.error.debug || subs.error.raw} onRetry={() => void subs.reload()} />;
  }
  return (
    <div className="cfp">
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
      {!subs.data && <Skeleton shape="text" count={8} />}
      {subs.data && subs.data.length === 0 && <EmptyState icon="form" text="No talk has been submitted yet. Submissions appear here as they come in." />}
      {subs.data && subs.data.length > 0 && mode === "review" && <Scoring form={form} subs={subs.data} route={route} onSaved={(s) => subs.set((xs) => xs.map((x) => (x.id === s.id ? s : x)))} />}
      {subs.data && subs.data.length > 0 && mode === "results" && <Results form={form} subs={subs.data} config={config} reload={() => void subs.reload()} />}
    </div>
  );
}

// ---- scoring ----

function Scoring({ form, subs, route, onSaved }: { form: FormView; subs: Submission[]; route: Route; onSaved: (s: Submission) => void }) {
  const { state, setQuery, canWrite: editor } = useSales();
  // A reviewer scores the forms naming them without any other right.
  const canWrite = editor || state.role === "reviewer";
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
  const commentRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    setScore(s?.my_review?.score ?? null);
    setComment(s?.my_review?.comment ?? "");
  }, [s?.id]);
  const idx = order.indexOf(current);
  const go = (id: string | null | undefined) => id && setQuery({ sub: id });
  const allDone = scored.size === order.length;

  // Saving moves on at once and stores the score behind it, so a reviewer
  // typing 4, Enter, 3, Enter never waits for the server.
  const save = async (next: boolean) => {
    if (!s || score === null || !canWrite) {
      if (score === null) {
        toast.toast({ tone: "error", text: "Give a score from 1 to 5 first." });
      }
      return;
    }
    const id = s.id;
    const [sc, cm] = [score, comment];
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
      onSaved(await formsApi.review(id, sc, cm));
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
  useShortcut("enter", () => void save(true), { label: "Save and open the next unscored", group: "CFP review" });
  useShortcut("mod+enter", () => void save(true), { label: "Save and open the next unscored", group: "CFP review", allowInInput: true, id: "cfp:mod-enter" });
  useShortcut("arrowright", () => go(order[idx + 1]), { label: "Next submission", group: "CFP review" });
  useShortcut("arrowleft", () => go(order[idx - 1]), { label: "Previous submission", group: "CFP review" });
  useShortcut("s", () => go(nextUnscored(order, new Set([...scored, current]), current)), { label: "Skip", group: "CFP review" });
  useShortcut("c", () => commentRef.current?.focus(), { label: "Write a comment", group: "CFP review" });

  if (!s) {
    return null;
  }
  const shown = form.fields.filter((f) => f.type !== "hidden" && !isIdentityField(f) && f.maps_to !== "deal.title");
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
        <p className="cfp-speaker">
          <Icon name="eye-off" size={14} /> {labels.get(s.id)}: name, company, bio and links are hidden while reviewing.
        </p>
      </article>
      <aside className="cfp-side" aria-label="Your score">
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
          {score ? SCORE_LABEL[score] : "Press 1 to 5"}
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
        <section className="cfp-others" aria-live="polite">
          <h3 className="ui-micro">Other reviewers</h3>
          {s.blind ? (
            <p className="fm-muted">
              {s.stats.count ? `${s.stats.count} ${s.stats.count === 1 ? "score is" : "scores are"} hidden until you score.` : "Nobody has scored it yet."}
            </p>
          ) : (
            <>
              <StatsLine s={s} />
              <ul className="cfp-reviews">
                {(s.reviews ?? [])
                  .filter((r) => r.by !== me)
                  .map((r) => (
                    <li key={r.by}>
                      <span className="cfp-r-score ui-tnum">{r.score}</span>
                      <span className="cfp-r-by">{r.by}</span>
                      {r.comment && <p className="ui-multiline">{r.comment}</p>}
                    </li>
                  ))}
              </ul>
            </>
          )}
        </section>
      </aside>
    </div>
  );
}

function StatsLine({ s }: { s: Submission }) {
  const f = (x: number | null) => (x === null || x === undefined ? "–" : x.toFixed(x % 1 ? 2 : 0));
  return (
    <p className="cfp-stats ui-tnum">
      Average {f(s.stats.average)} · median {f(s.stats.median)} · spread {f(s.stats.stdev)} · {s.stats.count} {s.stats.count === 1 ? "score" : "scores"}
      {s.stats.split && (
        <Badge tone="warning" title="The scores are a standard deviation of 1 or more apart">
          Disagree
        </Badge>
      )}
    </p>
  );
}

// ---- results ----

function Results({ form, subs, config, reload }: { form: FormView; subs: Submission[]; config?: CRMConfig; reload: () => void }) {
  const { state, navigate, setQuery, canWrite } = useSales();
  const toast = useToast();
  const [by, setBy] = useState<"average" | "median">("average");
  const [reveal, setReveal] = useState(false);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const pipeline = (config?.pipelines ?? []).find((p) => p.id === form.target.pipeline_id);
  const stages = (pipeline?.stages ?? []).filter((s) => !s.kind || s.kind === "open");
  const shortlist = stages.find((s) => /short/i.test(s.name)) ?? stages[Math.min(2, stages.length - 1)];
  const [stage, setStage] = useState<string | null>(shortlist?.id ?? null);
  const deals = useLoad<DealOption[]>(() => (pipeline ? formsApi.deals({ status: "", limit: 2000 }) : Promise.resolve([])), [pipeline?.id]);
  const dealStage = new Map((deals.data ?? []).map((d) => [d.id, d.stage_name ?? ""]));
  const labels = useMemo(() => speakerLabels(subs), [subs]);
  const scoredByMe = subs.filter((s) => s.my_review).length;
  const rows = useMemo(() => {
    const key = (s: Submission) => (by === "median" ? s.stats.median : s.stats.average) ?? -1;
    return [...subs].sort((a, b) => key(b) - key(a) || b.stats.count - a.stats.count);
  }, [subs, by]);
  const identity = form.fields.find((f) => f.maps_to === "person.name") ?? form.fields.find((f) => f.maps_to === "person.first_name");
  const last = form.fields.find((f) => f.maps_to === "person.last_name");
  const who = (s: Submission) => {
    if (!reveal) {
      return labels.get(s.id) ?? "";
    }
    const n = [identity ? answerText(s.answers[identity.key]) : "", last ? answerText(s.answers[last.key]) : ""].filter(Boolean).join(" ") || s.person || "";
    return `${n}${s.company ? `, ${s.company}` : ""}`;
  };
  const trackField = form.fields.find((f) => /track/.test(f.key));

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
        <label className="fm-check">
          <input type="checkbox" checked={reveal} onChange={(e) => setReveal(e.target.checked)} />
          <span>Show speakers</span>
        </label>
        <span className="ui-toolbar-gap" />
        {canWrite && pipeline && (
          <>
            <span className="fm-muted">{picked.size} selected</span>
            <Select label="Move to stage" value={stage} options={stages.map((s) => ({ value: s.id, label: s.name }))} onChange={setStage} />
            <button type="button" className="ui-btn ui-btn-primary" disabled={picked.size === 0 || !stage} onClick={() => void move()}>
              Move to {stages.find((s) => s.id === stage)?.name ?? "stage"}
            </button>
          </>
        )}
      </div>
      {scoredByMe < subs.length && <p className="fm-hint">The scores of a talk stay hidden from you until you score it yourself.</p>}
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
                  <button type="button" className="ui-link-btn cfp-tlink" onClick={() => setQuery({ mode: undefined, sub: s.id })}>
                    {titleOf(form, s)}
                  </button>
                </td>
                <td className={reveal ? undefined : "fm-muted"}>{who(s)}</td>
                {trackField && <td className="fm-muted">{answerText(s.answers[trackField.key])}</td>}
                <td className="fm-num ui-tnum">{s.blind ? <span className="ui-faint" title="Score it to see the others">hidden</span> : v === null ? "–" : v.toFixed(2)}</td>
                <td className="fm-num ui-tnum">{s.stats.count}</td>
                <td className="fm-num ui-tnum">
                  {s.blind || s.stats.stdev === null ? "–" : s.stats.stdev.toFixed(2)}
                  {s.stats.split && !s.blind && (
                    <Badge tone="warning" title="The reviewers disagree">
                      split
                    </Badge>
                  )}
                </td>
                <td className="fm-num ui-tnum">{s.my_review?.score ?? <span className="ui-faint">–</span>}</td>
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
                    <span className="ui-faint">No deal</span>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {!pipeline && <p className="fm-hint">The form creates no deals in a pipeline, so the shortlist cannot move them; set the target in Settings.</p>}
      <p className="ui-faint fm-hint">{state.me}: scores stay editable until the committee closes the review.</p>
    </div>
  );
}
