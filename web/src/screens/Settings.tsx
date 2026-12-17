// Settings: the thresholds and rhythm of the method, the weekly targets, the report currency and
// FX table, the Pipedrive targets, and the research rules the agent follows.

import { useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Field } from "../components";
import { segmentLabel } from "../kinds";
import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import type { Settings } from "../types";
import { formatLong } from "../ui/dates";

/** longDay: "9 April 2026". */
const longDay = (day: string) => formatLong(day).replace(/^[A-Za-z]+, /, "");

export interface FxRow {
  code: string;
  rate: string;
}

function num(v: string): number {
  const n = Number(v);
  return Number.isFinite(n) ? n : 0;
}

function optNum(v: string): number | undefined {
  return v.trim() === "" ? undefined : num(v);
}

/** fxTableOf: the fx table the rows make, or the error of each row that is
 *  wrong. A row whose rate is empty is removed; a rate must be above 0. */
export function fxTableOf(rows: readonly FxRow[]): { table: Record<string, number>; errors: Record<number, string> } {
  const table: Record<string, number> = {};
  const errors: Record<number, string> = {};
  rows.forEach((r, i) => {
    const code = r.code.trim().toUpperCase();
    const rate = r.rate.trim();
    if (rate === "") {
      return;
    }
    if (!/^[A-Z]{3}$/.test(code)) {
      errors[i] = "Enter a three-letter currency code, such as EUR.";
      return;
    }
    const n = Number(rate);
    if (!Number.isFinite(n) || n <= 0) {
      errors[i] = `The rate of ${code} must be a number above 0. Clear it to remove the currency.`;
      return;
    }
    if (code in table) {
      errors[i] = `${code} is in the table twice.`;
      return;
    }
    table[code] = n;
  });
  return { table, errors };
}

export function SettingsScreen() {
  const { state, canWrite, run, toast } = useSales();
  const s = state.settings;
  const [v, setV] = useState({
    stale_days: String(s.stale_days),
    connect_after_touches: String(s.connect_after_touches),
    connect_after_reactions: String(s.connect_after_reactions),
    batch_size: String(s.batch_size),
    research_cycle_days: String(s.research_cycle_days),
    offer_window_days: String(s.offer_window_days),
    event_lookahead_days: String(s.event_lookahead_days),
    currency: s.currency,
    pipeline_id: s.pipedrive.pipeline_id === undefined ? "" : String(s.pipedrive.pipeline_id),
    stage_id: s.pipedrive.stage_id === undefined ? "" : String(s.pipedrive.stage_id),
    deal_title_suffix: s.pipedrive.deal_title_suffix ?? "",
    research_rules: s.research_rules,
    t_touches: String(s.weekly_targets?.touches ?? 0),
    t_connections: String(s.weekly_targets?.connections ?? 0),
    t_guest_invites: String(s.weekly_targets?.guest_invites ?? 0),
    t_offers: String(s.weekly_targets?.offers ?? 0),
    t_meetings: String(s.weekly_targets?.meetings ?? 0),
    people_per_company: String(s.people_per_company ?? 4),
    snooze_returns_per_day: String(s.snooze_returns_per_day ?? 3),
    people_batch_size: String(s.people_batch_size ?? 20),
    m_daily_cap: String(s.mail.daily_cap),
    m_ramp_start: String(s.mail.ramp_start),
    m_ramp_per_day: String(s.mail.ramp_per_day),
    m_warmup_floor: String(s.mail.warmup_floor),
    m_sender_name: s.mail.sender_name ?? "",
    e_monthly_credits: String(s.enrichment.monthly_credits),
    e_clay_people: s.enrichment.clay_people_routine ?? "",
    e_clay_company: s.enrichment.clay_company_routine ?? "",
    k_authors: (s.k8s_blog?.authors ?? []).map((a) => [a.name, a.github ?? "", a.affiliation].join(" | ")).join("\n"),
    k_git_name: s.k8s_blog?.git_name ?? "",
    k_git_email: s.k8s_blog?.git_email ?? "",
    k_cla_email: s.k8s_blog?.cla_email ?? "",
    k_products: (s.k8s_blog?.products ?? []).join(", "),
    k_fork: s.k8s_blog?.fork ?? "",
  });
  // The pipeline and stage a pushed deal of each category lands in; empty
  // falls back to the general pipeline and stage above.
  const dealSegments = state.segments.filter((x) => x.deals).map((x) => x.id);
  const [targets, setTargets] = useState<Record<string, { pipeline: string; stage: string }>>(() =>
    Object.fromEntries(
      dealSegments.map((seg) => {
        const t = s.pipedrive.targets?.[seg];
        return [seg, { pipeline: t?.pipeline_id ? String(t.pipeline_id) : "", stage: t?.stage_id ? String(t.stage_id) : "" }];
      }),
    ),
  );
  const [fx, setFx] = useState<FxRow[]>(() => Object.entries(s.fx ?? {}).map(([code, rate]) => ({ code, rate: String(rate) })));
  const [fxErrors, setFxErrors] = useState<Record<number, string>>({});
  const [weekStart, setWeekStart] = useState<"monday" | "sunday">(s.week_start === "sunday" ? "sunday" : "monday");
  const set = (patch: Partial<typeof v>) => setV((o) => ({ ...o, ...patch }));
  const ro = !canWrite;

  const save = async () => {
    const { table: fxTable, errors } = fxTableOf(fx);
    setFxErrors(errors);
    if (Object.keys(errors).length > 0) {
      toast({ text: "Fix the exchange rates before saving", tone: "error" });
      return;
    }
    const targetTable: Record<string, { pipeline_id?: number; stage_id?: number }> = {};
    for (const [seg, t] of Object.entries(targets)) {
      if (t.pipeline.trim() !== "") {
        targetTable[seg] = { pipeline_id: num(t.pipeline), stage_id: optNum(t.stage) };
      }
    }
    const body: Partial<Settings> = {
      people_per_company: num(v.people_per_company),
      snooze_returns_per_day: num(v.snooze_returns_per_day),
      people_batch_size: num(v.people_batch_size),
      stale_days: num(v.stale_days),
      connect_after_touches: num(v.connect_after_touches),
      connect_after_reactions: num(v.connect_after_reactions),
      batch_size: num(v.batch_size),
      research_cycle_days: num(v.research_cycle_days),
      offer_window_days: num(v.offer_window_days),
      event_lookahead_days: num(v.event_lookahead_days),
      currency: v.currency.trim().toUpperCase(),
      fx: fxTable,
      week_start: weekStart,
      pipedrive: {
        pipeline_id: optNum(v.pipeline_id),
        stage_id: optNum(v.stage_id),
        deal_title_suffix: v.deal_title_suffix,
        targets: targetTable,
      },
      research_rules: v.research_rules,
      mail: {
        daily_cap: num(v.m_daily_cap),
        ramp_start: num(v.m_ramp_start),
        ramp_per_day: num(v.m_ramp_per_day),
        warmup_floor: num(v.m_warmup_floor),
        sender_name: v.m_sender_name.trim(),
      },
      enrichment: {
        monthly_credits: num(v.e_monthly_credits),
        clay_people_routine: v.e_clay_people.trim(),
        clay_company_routine: v.e_clay_company.trim(),
      },
      k8s_blog: {
        authors: v.k_authors
          .split("\n")
          .map((line) => line.split("|").map((x) => x.trim()))
          .filter((p) => p[0])
          .map(([name, github, affiliation]) => ({ name, github: github ?? "", affiliation: affiliation ?? "" })),
        git_name: v.k_git_name.trim(),
        git_email: v.k_git_email.trim(),
        cla_email: v.k_cla_email.trim(),
        products: v.k_products
          .split(",")
          .map((x) => x.trim())
          .filter(Boolean),
        fork: v.k_fork.trim(),
      },
      weekly_targets: {
        touches: num(v.t_touches),
        connections: num(v.t_connections),
        guest_invites: num(v.t_guest_invites),
        offers: num(v.t_offers),
        meetings: num(v.t_meetings),
      },
    };
    const res = await run(() => salesApi.updateSettings(body));
    if (res.ok) {
      toast({ text: "Settings saved" });
    }
  };

  const numField = (label: string, key: keyof typeof v, min = 0, help?: string) => (
    <Field label={label} help={help}>
      <input type="number" min={min} value={v[key]} readOnly={ro} onChange={(e) => set({ [key]: e.target.value })} />
    </Field>
  );

  return (
    <div className="sales-page sales-narrow">
      <div className="sales-filters" data-fb="settings.head">
        <h1 className="sales-h2">Settings</h1>
        <HelpTip id="nav.settings" className="help-screen" />
      </div>
      <form
        className="sales-form sales-settings"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <h2 className="sales-h2 sales-field-wide">
          Rhythm
          <HelpTip id="settings.rhythm" />
        </h2>
        {numField("Gone quiet after, days", "stale_days", 1, "settings.stale_days")}
        {numField("Public touches before connecting", "connect_after_touches", 0, "settings.connect_after_touches")}
        {numField("Reactions before connecting", "connect_after_reactions", 0, "settings.connect_after_reactions")}
        {numField("Batch size (0 = automatic)", "batch_size", 0, "settings.batch_size")}
        {numField("People without a company per day", "people_batch_size", 1, "settings.people_batch_size")}
        {numField("Research cycle, days", "research_cycle_days", 1, "settings.research_cycle_days")}
        {numField("Offer window, days", "offer_window_days", 1, "settings.offer_window_days")}
        {numField("Event lookahead, days", "event_lookahead_days", 1, "settings.event_lookahead_days")}
        {numField("People to warm up per company", "people_per_company", 1, "settings.people_per_company")}
        {numField("Snoozed people back per day (0 = no limit)", "snooze_returns_per_day", 0, "settings.snooze_returns_per_day")}
        <Field label="Weeks start on" help="settings.week_start">
          <select value={weekStart} disabled={ro} onChange={(e) => setWeekStart(e.target.value === "sunday" ? "sunday" : "monday")}>
            <option value="monday">Monday</option>
            <option value="sunday">Sunday</option>
          </select>
        </Field>

        <h2 className="sales-h2 sales-field-wide">
          Weekly targets
          <HelpTip id="settings.targets" />
        </h2>
        {numField("Touches", "t_touches")}
        {numField("Connections", "t_connections")}
        {numField("Guest invitations", "t_guest_invites")}
        {numField("Offers", "t_offers")}
        {numField("Meetings", "t_meetings")}

        <h2 className="sales-h2 sales-field-wide">
          Money
          <HelpTip id="settings.money" />
        </h2>
        <Field label="Report currency" help="settings.currency">
          <input value={v.currency} maxLength={3} readOnly={ro} onChange={(e) => set({ currency: e.target.value })} />
        </Field>
        <div className="sales-field sales-field-wide">
          <span className="sales-field-label">
            FX: units of {v.currency || "the report currency"} per unit of
            <HelpTip id="settings.fx" />
          </span>
          <div className="sales-fx">
            {fx.map((r, i) => (
              <div key={i} className="sales-fx-row" data-invalid={fxErrors[i] ? "" : undefined}>
                <input
                  aria-label="Currency"
                  value={r.code}
                  maxLength={3}
                  readOnly={ro}
                  onChange={(e) => setFx((rows) => rows.map((x, j) => (j === i ? { ...x, code: e.target.value } : x)))}
                />
                <input
                  aria-label="Rate"
                  type="number"
                  step="any"
                  value={r.rate}
                  readOnly={ro}
                  min={0}
                  aria-invalid={fxErrors[i] ? true : undefined}
                  aria-describedby={fxErrors[i] ? `fx-err-${i}` : undefined}
                  onChange={(e) => setFx((rows) => rows.map((x, j) => (j === i ? { ...x, rate: e.target.value } : x)))}
                />
                {fxErrors[i] ? (
                  <span id={`fx-err-${i}`} className="ui-danger-text sales-fx-note" role="alert">
                    {fxErrors[i]}
                  </span>
                ) : (
                  s.fx_dates?.[r.code.trim().toUpperCase()] &&
                  String(s.fx?.[r.code.trim().toUpperCase()]) === r.rate.trim() && <span className="ui-faint sales-fx-note">set on {longDay(s.fx_dates[r.code.trim().toUpperCase()])}</span>
                )}
                {canWrite && (
                  <button
                    type="button"
                    className="sales-icon-btn"
                    aria-label={`Remove ${r.code || "rate"}`}
                    onClick={() => setFx((rows) => rows.filter((_, j) => j !== i))}
                  >
                    ×
                  </button>
                )}
              </div>
            ))}
            {canWrite && (
              <button type="button" className="btn sales-btn-sm" onClick={() => setFx((rows) => [...rows, { code: "", rate: "" }])}>
                Add rate
              </button>
            )}
          </div>
        </div>

        <h2 className="sales-h2 sales-field-wide">
          Pipedrive
          <HelpTip id="settings.pipedrive" />
        </h2>
        {numField("Pipeline id (any category)", "pipeline_id", 0, "settings.pipeline_id")}
        {numField("Stage id (any category)", "stage_id", 0, "settings.stage_id")}
        <div className="sales-field sales-field-wide" data-fb="settings.pipedrive.targets">
          <span className="sales-field-label">
            Where a hand-over lands, by category (pipeline id, stage id)
            <HelpTip id="settings.targets_by_category" />
          </span>
          <div className="sales-fx">
            {dealSegments.map((seg) => (
              <div key={seg} className="sales-fx-row">
                <span className="sales-target-seg">{segmentLabel(seg)}</span>
                <input
                  aria-label={`${segmentLabel(seg)} pipeline id`}
                  type="number"
                  min={0}
                  placeholder="pipeline"
                  value={targets[seg]?.pipeline ?? ""}
                  readOnly={ro}
                  onChange={(e) => setTargets((t) => ({ ...t, [seg]: { ...(t[seg] ?? { stage: "" }), pipeline: e.target.value } }))}
                />
                <input
                  aria-label={`${segmentLabel(seg)} stage id`}
                  type="number"
                  min={0}
                  placeholder="stage"
                  value={targets[seg]?.stage ?? ""}
                  readOnly={ro}
                  onChange={(e) => setTargets((t) => ({ ...t, [seg]: { ...(t[seg] ?? { pipeline: "" }), stage: e.target.value } }))}
                />
              </div>
            ))}
          </div>
        </div>
        <Field label="Deal title suffix" help="settings.deal_title_suffix" wide>
          <input value={v.deal_title_suffix} readOnly={ro} onChange={(e) => set({ deal_title_suffix: e.target.value })} />
        </Field>

        <h2 className="sales-h2 sales-field-wide" data-fb="settings.mail">
          Sequence email
          <HelpTip id="settings.mail" />
        </h2>
        {numField("Emails a day per warmed mailbox", "m_daily_cap", 1, "settings.mail.daily_cap")}
        {numField("A new mailbox's first day", "m_ramp_start", 0, "settings.mail.ramp_start")}
        {numField("More each day after", "m_ramp_per_day", 0, "settings.mail.ramp_per_day")}
        {numField("Warm-up score needed to send (0–100)", "m_warmup_floor", 0, "settings.mail.warmup_floor")}
        <Field label="Sender name ({{sender_name}})" help="settings.mail.sender_name">
          <input value={v.m_sender_name} readOnly={ro} onChange={(e) => set({ m_sender_name: e.target.value })} />
        </Field>

        <h2 className="sales-h2 sales-field-wide" data-fb="settings.enrichment">
          Enrichment
          <HelpTip id="settings.enrichment" />
        </h2>
        {numField("Credits a month (Apollo, Clay)", "e_monthly_credits", 0, "settings.enrichment.credits")}
        <p className="sales-muted sales-field-wide">
          Spent this month: {state.credits.spent} of {state.credits.budget}.
        </p>
        <Field label="Clay routine: people" help="settings.enrichment.clay">
          <input value={v.e_clay_people} readOnly={ro} onChange={(e) => set({ e_clay_people: e.target.value })} />
        </Field>
        <Field label="Clay routine: companies">
          <input value={v.e_clay_company} readOnly={ro} onChange={(e) => set({ e_clay_company: e.target.value })} />
        </Field>

        <h2 className="sales-h2 sales-field-wide" data-fb="settings.k8s_blog">
          Kubernetes blog
        </h2>
        <p className="sales-muted sales-field-wide">
          A submission to the Kubernetes blog takes these from here rather than from the article. The commit is signed with the name and email of your CNCF CLA signature.
        </p>
        <Field label="Authors, one a line: name | GitHub login | affiliation" wide>
          <textarea rows={3} value={v.k_authors} readOnly={ro} placeholder="Timur Tukaev | tym83 | Ænix" onChange={(e) => set({ k_authors: e.target.value })} />
        </Field>
        <Field label="Commit author name">
          <input value={v.k_git_name} readOnly={ro} onChange={(e) => set({ k_git_name: e.target.value })} />
        </Field>
        <Field label="Commit author email">
          <input type="email" value={v.k_git_email} readOnly={ro} onChange={(e) => set({ k_git_email: e.target.value })} />
        </Field>
        <Field label="Email of the CNCF CLA signature">
          <input type="email" value={v.k_cla_email} readOnly={ro} onChange={(e) => set({ k_cla_email: e.target.value })} />
        </Field>
        <Field label="Your products and companies, comma-separated">
          <input value={v.k_products} readOnly={ro} placeholder="Cozystack, Ænix" onChange={(e) => set({ k_products: e.target.value })} />
        </Field>
        <Field label="Your fork of kubernetes/website (empty: the connected account's)" wide>
          <input value={v.k_fork} readOnly={ro} placeholder="owner/website" onChange={(e) => set({ k_fork: e.target.value })} />
        </Field>

        <h2 className="sales-h2 sales-field-wide">
          Research rules
          <HelpTip id="settings.research_rules" />
        </h2>
        <Field label="What the agent looks for and how" wide>
          <textarea rows={12} className="sales-mono" value={v.research_rules} readOnly={ro} onChange={(e) => set({ research_rules: e.target.value })} />
        </Field>

        {canWrite && (
          <div className="sales-form-actions sales-field-wide">
            <AsyncButton className="btn btn-primary" onClick={save} pendingText="Saving…">
              Save settings
            </AsyncButton>
          </div>
        )}
      </form>
    </div>
  );
}
