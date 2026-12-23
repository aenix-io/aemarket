// Conferences (crm-ux.md 9.9): the company's own events. The list; one
// conference with its Talks, Evaluation, Decisions, Speakers and Schedule.
// The talks are the submissions of its calls for papers, and the Evaluation
// and Decisions tabs are the CFP review of a form (CfpReview.tsx), one half
// each. A reviewer sees the conferences whose forms name them, with the
// Talks and the Evaluation.

import { lazy, Suspense, useEffect, useMemo, useState } from "react";

import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { personHref, sectionHref, type Route } from "../routes";
import { Badge, Chip, EmptyState, ErrorState, Icon, Modal, MultiSelect, Select, Skeleton, Tabs, useToast } from "../ui";
import { usePageTitle } from "../ui/AppShell";
import { count, formatDateTime, formatDay, formatDayRange } from "../ui/format";
import { DECISION_LABEL } from "./CfpReview";
import { useCreateCommand } from "./commands";
import { conferencesApi, type Conference, type ConferenceCall, type ConferenceFields, type ConferenceStatus, type Speaker, type SpeakerTalk } from "./conferencesApi";
import { CONFERENCE_STATUS, speakerConfirmed } from "./conflogic";
import { formsApi, type Confirmation, type FormView } from "./formsApi";
import type { CRMConfig } from "./types";
import { errorText, useLoad } from "./useLoad";

import "./forms.css";
import "./conferences.css";

const CfpReview = lazy(() => import("./CfpReview"));
const ConferenceTalks = lazy(() => import("./ConferenceTalks"));
const ConferenceSchedule = lazy(() => import("./ConferenceSchedule"));

export default function Conferences({ route }: { route: Route }) {
  return route.id ? <ConferencePage key={route.id} id={route.id} route={route} /> : <ConferenceList route={route} />;
}

export function conferenceHref(id: string, query: Record<string, string> = {}): string {
  return sectionHref("conferences", undefined, id, query);
}

/** whenAndWhere: the days and the place in one line. */
function whenAndWhere(c: Pick<Conference, "starts" | "ends" | "place" | "online">): string {
  const days = c.starts ? formatDayRange(c.starts, c.ends) : "";
  const place = [c.place, c.online ? "online" : ""].filter(Boolean).join(" and ");
  return [days, place].filter(Boolean).join(" · ");
}

// ---- the list ----

function ConferenceList({ route }: { route: Route }) {
  const { state, navigate, setQuery } = useSales();
  const admin = !!state.can_admin;
  const list = useLoad(() => conferencesApi.list(), []);
  const creating = admin && route.query.new === "1";
  useCreateCommand("conference", "New conference", () => setQuery({ new: "1" }), admin, "event");
  return (
    <div className="sales-page fm-page" data-fb="conferences.list">
      <header className="fm-head">
        <h1 className="fm-h1">Conferences</h1>
        {list.data && list.data.length > 0 && <span className="fm-count ui-tnum">{list.data.length}</span>}
        <HelpTip id="nav.conferences" />
        <span className="ui-toolbar-gap" />
        {admin && (
          <button type="button" className="ui-btn ui-btn-primary" onClick={() => setQuery({ new: "1" })}>
            <Icon name="plus" size={14} /> New conference
          </button>
        )}
      </header>
      {list.error && !list.data && <ErrorState text={`The conferences could not be loaded. ${list.error.detail}`} code={list.error.code} details={list.error.debug || list.error.raw} onRetry={() => void list.reload()} />}
      {!list.data && !list.error && <Skeleton shape="row" columns={5} />}
      {list.data && list.data.length === 0 && (
        <EmptyState
          icon="event"
          text={state.role === "reviewer" ? "No conference has a call for papers that lists you among its reviewers yet." : "There are no conferences yet. A conference brings its calls for papers, the committee's scores, the speakers and the schedule together."}
          primary={admin ? { label: "New conference", run: () => setQuery({ new: "1" }) } : undefined}
        />
      )}
      {list.data && list.data.length > 0 && (
        <ul className="cf-list">
          {list.data.map((c) => (
            <li key={c.id}>
              <a
                className="cf-card"
                href={conferenceHref(c.id)}
                onClick={(e) => {
                  if (!e.metaKey && !e.ctrlKey && e.button === 0) {
                    e.preventDefault();
                    navigate(conferenceHref(c.id));
                  }
                }}
              >
                <span className="cf-card-head">
                  <span className="cf-card-name">{c.name}</span>
                  <StatusChip c={c} />
                </span>
                <span className="fm-muted">{whenAndWhere(c) || "No dates yet"}</span>
                <span className="cf-counts ui-tnum">
                  <span>{count(c.talks, "talk")}</span>
                  <span>{c.accepted} accepted</span>
                  {leftForMe(c) > 0 && <Badge tone="accent">{leftForMe(c)} left for you to score</Badge>}
                </span>
              </a>
            </li>
          ))}
        </ul>
      )}
      {creating && (
        <ConferenceDialog
          onClose={() => setQuery({ new: undefined })}
          onSaved={(c) => navigate(conferenceHref(c.id))}
        />
      )}
    </div>
  );
}

function StatusChip({ c }: { c: Pick<Conference, "status"> }) {
  const s = CONFERENCE_STATUS[c.status];
  return <Chip hue={s?.hue ?? "gray"}>{s?.label ?? c.status}</Chip>;
}

/** leftForMe: the talks the visitor still has to score, over the open reviews. */
export function leftForMe(c: Pick<Conference, "calls">): number {
  return c.calls.reduce((n, x) => n + (x.review && !x.review_closed ? (x.mine?.left ?? 0) : 0), 0);
}

// ---- one conference ----

type Tab = "talks" | "evaluation" | "decisions" | "speakers" | "schedule";

function ConferencePage({ id, route }: { id: string; route: Route }) {
  const { state, navigate, setQuery } = useSales();
  const reviewer = state.role === "reviewer";
  const admin = !!state.can_admin;
  const load = useLoad(() => conferencesApi.get(id), [id]);
  const forms = useLoad(() => formsApi.forms(), []);
  const config = useLoad<CRMConfig | undefined>(() => (reviewer ? Promise.resolve(undefined) : formsApi.config().then((v) => v.config)), [reviewer]);
  const [editing, setEditing] = useState(false);
  const c = load.data;
  usePageTitle(c?.name);
  const mine = useMemo(() => (forms.data ?? []).filter((f) => c?.form_ids.includes(f.id)), [forms.data, c?.form_ids]);

  if (load.error && !c) {
    return (
      <div className="sales-page">
        {load.error.status === 404 ? (
          <ErrorState text="This conference was not found. It may have been deleted, or the address is wrong." back={{ label: "Back to conferences", href: sectionHref("conferences"), onClick: (e) => { e.preventDefault(); navigate(sectionHref("conferences")); } }} />
        ) : (
          <ErrorState text={`The conference could not be loaded. ${load.error.detail}`} code={load.error.code} details={load.error.debug || load.error.raw} onRetry={() => void load.reload()} />
        )}
      </div>
    );
  }
  if (!c || (!forms.data && !forms.error)) {
    return (
      <div className="sales-page">
        <Skeleton shape="text" count={6} />
      </div>
    );
  }
  const left = leftForMe(c);
  const tabs = [
    { id: "talks", label: "Talks", count: c.talks },
    { id: "evaluation", label: "Evaluation", count: left || undefined },
    ...(reviewer
      ? []
      : [
          { id: "decisions", label: "Decisions" },
          { id: "speakers", label: "Speakers" },
          { id: "schedule", label: "Schedule" },
        ]),
  ];
  const tab = (tabs.some((t) => t.id === route.query.tab) ? route.query.tab : "talks") as Tab;
  const reviews = mine.filter((f) => f.review);
  const form = reviews.find((f) => f.id === route.query.form) ?? reviews[0];
  const changed = () => {
    void load.reload();
    void forms.reload();
  };
  const review = (only: "review" | "results") =>
    form ? (
      <>
        {reviews.length > 1 && (
          <div className="cf-bar">
            <Select label="Call for papers" value={form.id} options={reviews.map((f) => ({ value: f.id, label: f.title }))} onChange={(v) => v && setQuery({ form: v, sub: undefined })} />
          </div>
        )}
        {only === "review" && <Progress call={c.calls.find((x) => x.form_id === form.id)} />}
        <CfpReview key={`${form.id}:${only}`} form={form} route={route} config={config.data} only={only} onChanged={changed} />
      </>
    ) : (
      <EmptyState icon="star" text={c.calls.length ? "No call for papers of this conference is scored. Switch on scoring in the Settings of its form." : "The conference has no call for papers yet. Choose its forms with Edit."} />
    );
  return (
    <div className="fm-work" data-fb="conferences.page">
      <header className="fm-work-head">
        <a
          href={sectionHref("conferences")}
          className="fm-back"
          onClick={(e) => {
            e.preventDefault();
            navigate(sectionHref("conferences"));
          }}
        >
          <Icon name="chevron-left" size={14} /> Conferences
        </a>
        <h1 className="fm-work-title">{c.name}</h1>
        <StatusChip c={c} />
        <span className="ui-toolbar-gap" />
        {c.url && (
          <a className="ui-btn" href={c.url} target="_blank" rel="noreferrer">
            <Icon name="external" size={14} /> Site
          </a>
        )}
        {admin && (
          <button type="button" className="ui-btn" onClick={() => setEditing(true)}>
            <Icon name="edit" size={14} /> Edit
          </button>
        )}
      </header>
      <div className="cf-meta">
        <span>{whenAndWhere(c) || "No dates yet"}</span>
        {c.calls.map((x) => (
          <CallLine key={x.form_id} x={x} link={!reviewer} />
        ))}
        {c.decision_date && <span>Speakers hear from us by {formatDay(c.decision_date)}</span>}
        <span className="ui-tnum">
          {c.accepted} accepted, {c.waitlisted} on the waiting list, {c.confirmed} confirmed
        </span>
      </div>
      {c.notes && <p className="cf-notes ui-multiline">{c.notes}</p>}
      <div className="fm-work-tabs">
        <Tabs items={tabs} value={tab} onChange={(t) => setQuery({ tab: t === "talks" ? undefined : t, sub: undefined, talk: undefined, day: undefined })} label="Conference" idBase="cf" />
      </div>
      <div className="fm-work-body">
        <Suspense fallback={<Skeleton shape="text" />}>
          {tab === "talks" && <ConferenceTalks c={c} forms={mine} config={config.data} route={route} onChanged={changed} onConfig={() => void config.reload()} />}
          {tab === "evaluation" && review("review")}
          {tab === "decisions" && review("results")}
          {tab === "speakers" && <Speakers c={c} onChanged={changed} />}
          {tab === "schedule" && <ConferenceSchedule c={c} forms={mine} />}
        </Suspense>
      </div>
      {editing && (
        <ConferenceDialog
          initial={c}
          onClose={() => setEditing(false)}
          onSaved={(x) => {
            setEditing(false);
            load.set(() => x);
            void forms.reload();
          }}
          onDeleted={() => navigate(sectionHref("conferences"))}
        />
      )}
    </div>
  );
}

function CallLine({ x, link }: { x: ConferenceCall; link: boolean }) {
  const { navigate } = useSales();
  const href = sectionHref("forms", undefined, x.form_id, { tab: "settings" });
  const state = x.review_closed ? "review closed" : x.closed ? "closed" : !x.active ? "off" : x.deadline ? `open until ${formatDateTime(x.deadline)}` : "open";
  return (
    <span>
      {link ? (
        <a
          className="ui-link"
          href={href}
          onClick={(e) => {
            if (!e.metaKey && !e.ctrlKey) {
              e.preventDefault();
              navigate(href);
            }
          }}
        >
          {x.title}
        </a>
      ) : (
        x.title
      )}
      : {state}
    </span>
  );
}

/** Progress: how far each reviewer of a call for papers is. */
function Progress({ call }: { call?: ConferenceCall }) {
  const { state } = useSales();
  if (!call || call.reviewers.length === 0) {
    return call ? <p className="fm-hint">Nobody is named as a reviewer yet. Name the program committee in the Settings of the call for papers.</p> : null;
  }
  return (
    <section className="cf-progress" aria-labelledby="cf-progress-h">
      <h2 id="cf-progress-h" className="fm-h2">
        Progress <HelpTip id="conferences.progress" />
      </h2>
      <ul>
        {call.reviewers.map((r) => {
          const done = r.scored + r.abstained;
          const total = done + r.left;
          return (
            <li key={r.login}>
              <span className="cf-progress-who">{r.login === state.me ? `${r.login} (you)` : r.login}</span>
              <span className="cfp-bar" aria-hidden="true">
                <span style={{ width: `${total ? (done / total) * 100 : 100}%` }} />
              </span>
              <span className="fm-muted ui-tnum">
                {done} of {total}
                {r.abstained ? `, ${r.abstained} abstained` : ""}
                {r.left ? "" : ", done"}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

// ---- speakers ----

const CONFIRMED = { yes: ["Confirmed", "success"], no: ["Declined", "danger"], waiting: ["No answer yet", "warning"] } as const;

function Speakers({ c, onChanged }: { c: Conference; onChanged: () => void }) {
  const { state, navigate } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const [q, setQ] = useState("");
  const [only, setOnly] = useState<"all" | "accepted">("all");
  const load = useLoad(() => conferencesApi.speakers(c.id), [c.id]);
  if (load.error && !load.data) {
    return <ErrorState text={`The speakers could not be loaded. ${load.error.detail}`} code={load.error.code} onRetry={() => void load.reload()} />;
  }
  if (!load.data) {
    return <Skeleton shape="row" columns={4} />;
  }
  const { speakers, hidden } = load.data;
  const needle = q.trim().toLowerCase();
  const shown = speakers.filter((s) => (only === "all" || s.talks.some((t) => t.decision === "accepted")) && (!needle || `${s.name} ${s.company ?? ""} ${s.email ?? ""} ${s.talks.map((t) => t.title).join(" ")}`.toLowerCase().includes(needle)));
  const answer = async (t: SpeakerTalk, v: Confirmation | "") => {
    const before = t.confirmation ?? "";
    try {
      await formsApi.setConfirmation(t.submission_id, v);
      await load.reload();
      onChanged();
      toast.change(`${t.title}: ${v === "confirmed" ? "the speakers confirmed" : v === "declined" ? "the speakers declined" : "no answer yet"}`, async () => {
        await formsApi.setConfirmation(t.submission_id, before);
        await load.reload();
        onChanged();
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The answer was not saved: ${errorText(e)}` });
    }
  };
  return (
    <div className="cf-speakers">
      {hidden > 0 && (
        <p className="cf-note" role="status">
          <Icon name="eye-off" size={14} />
          <span>
            The speakers of {count(hidden, "talk")} are hidden{admin ? " until you close the review." : ": only the admins see them, after the review is closed."}
          </span>
        </p>
      )}
      {speakers.length === 0 && hidden === 0 && <EmptyState icon="people" text="Nobody has submitted a talk yet." />}
      {speakers.length > 0 && (
        <>
          <div className="cf-bar">
            <label className="ui-search-inline fm-search">
              <Icon name="search" size={14} />
              <input className="ui-input-bare" placeholder="Find a speaker or a talk" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Find a speaker or a talk" />
            </label>
            <Select label="Which speakers" value={only} options={[{ value: "all", label: "Everyone who submitted" }, { value: "accepted", label: "With an accepted talk" }]} onChange={(v) => setOnly(v === "accepted" ? "accepted" : "all")} />
            <span className="fm-muted ui-tnum">{count(shown.length, "speaker")}</span>
            <HelpTip id="conferences.confirmed" />
          </div>
          <div className="cfp-table-wrap">
            <table className="fm-table cf-speaker-table">
              <thead>
                <tr>
                  <th className="ui-micro">Speaker</th>
                  <th className="ui-micro">Talks</th>
                  <th className="ui-micro">Confirmed</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((s) => (
                  <SpeakerRow key={s.person_id ?? s.email ?? s.name} s={s} admin={admin} onAnswer={answer} navigate={navigate} />
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  );
}

function SpeakerRow({ s, admin, onAnswer, navigate }: { s: Speaker; admin: boolean; onAnswer: (t: SpeakerTalk, v: Confirmation | "") => Promise<void>; navigate: (h: string) => void }) {
  const state = speakerConfirmed(s);
  return (
    <tr>
      <td>
        {s.person_id ? (
          <a
            className="ui-link"
            href={personHref(s.person_id)}
            onClick={(e) => {
              if (!e.metaKey && !e.ctrlKey) {
                e.preventDefault();
                navigate(personHref(s.person_id as string));
              }
            }}
          >
            {s.name}
          </a>
        ) : (
          s.name
        )}
        <span className="cf-sub">{[s.company, s.email].filter(Boolean).join(" · ")}</span>
      </td>
      <td>
        <ul className="cf-talk-lines">
          {s.talks.map((t) => (
            <li key={t.submission_id}>
              <span>
                {t.title}
                {t.co_speaker ? <span className="ui-faint"> as a co-speaker</span> : null}
              </span>
              {t.decision && <Badge tone={t.decision === "accepted" ? "success" : t.decision === "waitlisted" ? "warning" : "neutral"}>{DECISION_LABEL[t.decision]}</Badge>}
              {admin && t.decision === "accepted" && (
                <Select
                  label={`Answer of the speakers of ${t.title}`}
                  value={t.confirmation ?? null}
                  clearable
                  placeholder="No answer yet"
                  options={[
                    { value: "confirmed", label: "Confirmed", color: "green" },
                    { value: "declined", label: "Declined", color: "red" },
                  ]}
                  onChange={(v) => void onAnswer(t, (v ?? "") as Confirmation | "")}
                />
              )}
            </li>
          ))}
        </ul>
      </td>
      <td>{state ? <Badge tone={CONFIRMED[state][1]}>{CONFIRMED[state][0]}</Badge> : <span className="ui-faint">–</span>}</td>
    </tr>
  );
}

// ---- create and edit ----

const zones: string[] = (() => {
  try {
    return (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
  } catch {
    return [];
  }
})();

function ConferenceDialog({ initial, onClose, onSaved, onDeleted }: { initial?: Conference; onClose: () => void; onSaved: (c: Conference) => void; onDeleted?: () => void }) {
  const toast = useToast();
  const forms = useLoad<FormView[]>(() => formsApi.forms(), []);
  const [f, setF] = useState<ConferenceFields>(() =>
    initial ?? { name: "", slug: "", status: "planned", form_ids: [], time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone },
  );
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  useEffect(() => setErr(""), [f]);
  const set = (patch: Partial<ConferenceFields>) => setF((x) => ({ ...x, ...patch }));
  const text = (key: "name" | "place" | "url", label: string, placeholder: string, type = "text") => (
    <label className="fm-field">
      <span className="fm-label">{label}</span>
      <input className="ui-input" type={type} value={f[key] ?? ""} placeholder={placeholder} data-autofocus={key === "name" ? true : undefined} onChange={(e) => set({ [key]: e.target.value })} />
    </label>
  );
  const day = (key: "starts" | "ends" | "decision_date", label: string) => (
    <label className="fm-field">
      <span className="fm-label">{label}</span>
      <input className="ui-input ui-tnum" type="date" value={f[key] ?? ""} onChange={(e) => set({ [key]: e.target.value })} />
    </label>
  );
  const save = async () => {
    if (!f.name.trim()) {
      setErr("Give the conference a name.");
      return;
    }
    setBusy(true);
    const body: Partial<ConferenceFields> = {
      name: f.name, starts: f.starts ?? "", ends: f.ends ?? "", time_zone: f.time_zone ?? "", online: !!f.online, place: f.place ?? "", url: f.url ?? "",
      status: f.status, form_ids: f.form_ids, decision_date: f.decision_date ?? "", notes: f.notes ?? "", ...(f.slug ? { slug: f.slug } : {}),
    };
    try {
      onSaved(initial ? await conferencesApi.update(initial.id, body) : await conferencesApi.create(body));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    if (!initial) {
      return;
    }
    try {
      await conferencesApi.remove(initial.id);
      toast.toast({ text: `${initial.name} is deleted. Its forms and their talks stay.` });
      onDeleted?.();
    } catch (e) {
      setAsking(false);
      setErr(errorText(e));
    }
  };
  if (asking) {
    return (
      <Modal
        open
        onClose={() => setAsking(false)}
        title={`Delete ${initial?.name}?`}
        footer={
          <>
            <button type="button" className="ui-btn" onClick={() => setAsking(false)}>
              Cancel
            </button>
            <button type="button" className="ui-btn ui-btn-danger" data-autofocus onClick={() => void remove()}>
              Delete the conference
            </button>
          </>
        }
      >
        <p>The conference and its schedule are deleted for good. The forms, the talks, the scores and the decisions stay under Forms.</p>
      </Modal>
    );
  }
  return (
    <Modal
      open
      onClose={onClose}
      width={600}
      title={initial ? "Edit the conference" : "New conference"}
      footer={
        <>
          {initial && (
            <button type="button" className="ui-btn ui-btn-ghost" onClick={() => setAsking(true)}>
              Delete
            </button>
          )}
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void save()}>
            {initial ? "Save" : "Create the conference"}
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        {text("name", "Name", "Cozy Summit 2027")}
        <div className="cf-pair">
          {day("starts", "First day")}
          {day("ends", "Last day")}
        </div>
        <div className="cf-pair">
          {text("place", "Place", "Prague")}
          <label className="fm-field">
            <span className="fm-label">Time zone</span>
            <input className="ui-input" list="cf-zones" value={f.time_zone ?? ""} placeholder="Europe/Prague" onChange={(e) => set({ time_zone: e.target.value })} />
            <datalist id="cf-zones">
              {zones.map((z) => (
                <option key={z} value={z} />
              ))}
            </datalist>
          </label>
        </div>
        <label className="fm-check">
          <input type="checkbox" checked={!!f.online} onChange={(e) => set({ online: e.target.checked })} />
          <span>Online, or streamed as well</span>
        </label>
        {text("url", "Site", "https://example.com/summit", "url")}
        <div className="cf-pair">
          <div className="fm-field">
            <span className="fm-label">Status</span>
            <Select label="Status" value={f.status} options={(Object.keys(CONFERENCE_STATUS) as ConferenceStatus[]).map((s) => ({ value: s, label: CONFERENCE_STATUS[s].label, color: CONFERENCE_STATUS[s].hue }))} onChange={(v) => v && set({ status: v as ConferenceStatus })} />
          </div>
          {day("decision_date", "Speakers hear from us by")}
        </div>
        <div className="fm-field">
          <span className="fm-label">Calls for papers</span>
          <MultiSelect label="Calls for papers" value={f.form_ids} placeholder="Choose its forms" options={(forms.data ?? []).filter((x) => x.review || f.form_ids.includes(x.id)).map((x) => ({ value: x.id, label: x.title }))} onChange={(v) => set({ form_ids: v })} />
          <span className="fm-hint">The forms whose submissions a program committee scores.</span>
        </div>
        <label className="fm-field">
          <span className="fm-label">Notes for the team</span>
          <textarea className="ui-input fm-textarea" rows={3} value={f.notes ?? ""} onChange={(e) => set({ notes: e.target.value })} />
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
