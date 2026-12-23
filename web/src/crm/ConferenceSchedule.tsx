// The Schedule tab of a conference: the accepted talks placed in tracks and
// time slots, day by day, with breaks of their own titles. Each change is
// saved at once and can be undone; the server says which slots clash. The
// exports are the same reads as links: JSON and iCalendar.

import { useMemo, useState } from "react";

import { useSales } from "../context";
import { Badge, EmptyState, ErrorState, Icon, Modal, Segmented, Select, Skeleton, useToast } from "../ui";
import { HelpTip } from "../HelpTip";
import { formatDay, formatDayLong } from "../ui/format";
import { conferencesApi, schedulePath, type Clash, type Conference, type ScheduleView, type Session, type Slot, type Track } from "./conferencesApi";
import { conferenceDays, endOf, freshId, nextStart, slotOf, trackColumns } from "./conflogic";
import { formsApi, type FormView } from "./formsApi";
import { talkFacet, talkMinutes, titleOf } from "./formlogic";
import { errorText, useLoad } from "./useLoad";

interface Unplaced {
  id: string;
  title: string;
  minutes: number;
  track: string;
}

export default function ConferenceSchedule({ c, forms }: { c: Conference; forms: FormView[] }) {
  const { state, today, route, setQuery } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const load = useLoad(() => conferencesApi.schedule(c.id), [c.id]);
  const subs = useLoad(() => formsApi.submissions({ conference: c.id, limit: 1000 }), [c.id]);
  const [editing, setEditing] = useState<Slot | null>(null);
  const [tracksOpen, setTracksOpen] = useState(false);
  const view = load.data;
  const days = useMemo(() => conferenceDays(c, view?.sessions ?? []), [c, view]);
  const day = days.includes(route.query.day ?? "") ? (route.query.day as string) : (days[0] ?? "");
  const unplaced = useMemo<Unplaced[]>(() => {
    const placed = new Set((view?.sessions ?? []).map((s) => s.submission_id));
    return (subs.data ?? [])
      .filter((s) => s.decision === "accepted" && !placed.has(s.id))
      .flatMap((s) => {
        const f = forms.find((x) => x.id === s.form_id);
        return f ? [{ id: s.id, title: titleOf(f, s), minutes: talkMinutes(talkFacet(f, s, "format")), track: talkFacet(f, s, "track") }] : [];
      });
  }, [view, subs.data, forms]);

  if (load.error && !view) {
    return <ErrorState text={`The schedule could not be loaded. ${load.error.detail}`} code={load.error.code} onRetry={() => void load.reload()} />;
  }
  if (!view) {
    return <Skeleton shape="text" count={6} />;
  }

  // put saves the whole schedule over the one shown; undo saves the former one back.
  const put = async (tracks: Track[], slots: Slot[], what: string): Promise<boolean> => {
    const before = { tracks: view.tracks, slots: view.sessions.map(slotOf) };
    try {
      const saved = await conferencesApi.setSchedule(c.id, { tracks, slots, updated_at: view.updated_at });
      load.set(() => saved);
      toast.change(what, async () => {
        const back = await conferencesApi.setSchedule(c.id, { ...before, updated_at: saved.updated_at });
        load.set(() => back);
      });
      return true;
    } catch (e) {
      toast.toast({ tone: "error", text: `The schedule was not saved: ${errorText(e)}`, actions: [{ label: "Reload it", run: () => void load.reload() }] });
      return false;
    }
  };
  const slots = view.sessions.map(slotOf);
  const add = (t?: Unplaced) => {
    const track = view.tracks.find((x) => t && x.name.toLowerCase() === t.track.toLowerCase())?.id ?? view.tracks[0]?.id;
    setEditing({ id: "", track_id: t ? track : undefined, day, start: nextStart(slots, day, (t && track) || ""), minutes: t?.minutes ?? 30, submission_id: t?.id });
  };
  const save = async (s: Slot) => {
    const next = s.id ? slots.map((x) => (x.id === s.id ? s : x)) : [...slots, { ...s, id: freshId(slots, "s") }];
    if (await put(view.tracks, next, s.id ? "Slot changed" : "Slot added")) {
      setEditing(null);
      setQuery({ day: s.day });
    }
  };
  const remove = async (s: Slot) => {
    if (await put(view.tracks, slots.filter((x) => x.id !== s.id), "Slot removed from the schedule")) {
      setEditing(null);
    }
  };
  const clashes = new Map<string, Clash[]>();
  for (const x of view.clashes) {
    for (const id of x.slot_ids) {
      clashes.set(id, [...(clashes.get(id) ?? []), x]);
    }
  }
  const columns = trackColumns(view.sessions, view.tracks, day);
  const titles = new Map(view.sessions.map((s) => [s.id, s.title ?? ""]));
  return (
    <div className="cf-schedule">
      <div className="cf-bar">
        {days.length > 1 && <Segmented label="Day" value={day} onChange={(d) => setQuery({ day: d })} items={days.map((d) => ({ id: d, label: formatDay(d, today) }))} />}
        {days.length === 1 && <strong>{formatDayLong(day)}</strong>}
        <span className="fm-muted">{view.time_zone}</span>
        <HelpTip id="conferences.schedule" />
        <span className="ui-toolbar-gap" />
        {admin && days.length > 0 && (
          <>
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setTracksOpen(true)}>
              Tracks
            </button>
            <button type="button" className="ui-btn ui-btn-small" onClick={() => add()}>
              <Icon name="plus" size={14} /> Add a slot
            </button>
          </>
        )}
        {view.sessions.length > 0 && (
          <>
            <a className="ui-btn ui-btn-small" href={schedulePath(c.id, true)} download>
              <Icon name="calendar" size={14} /> iCalendar
            </a>
            <a className="ui-btn ui-btn-small" href={schedulePath(c.id)} download={`${c.slug}-schedule.json`}>
              <Icon name="file" size={14} /> JSON
            </a>
          </>
        )}
      </div>
      {view.clashes.length > 0 && (
        <div className="cf-clashes" role="status">
          <Icon name="alert" size={14} />
          <ul>
            {view.clashes.map((x) => (
              <li key={`${x.kind}:${x.slot_ids.join()}:${x.speaker ?? ""}`}>{clashText(x, view)}</li>
            ))}
          </ul>
        </div>
      )}
      {days.length === 0 && <EmptyState icon="calendar" text="The conference has no dates yet. Give it a first and a last day with Edit, then place the accepted talks." />}
      {days.length > 0 && (
        <div className="cf-schedule-grid">
          <div className="cf-tracks" style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(200px, 1fr))` }}>
            {columns.map(({ track, sessions }) => (
              <section key={track?.id ?? "all"} className="cf-track" aria-label={track?.name ?? "The program"}>
                <h3 className="ui-micro">{track?.name ?? "The program"}</h3>
                {sessions.length === 0 && <p className="ui-faint">Nothing on this day yet.</p>}
                <ol>
                  {sessions.map((s) => (
                    <li key={s.id}>
                      <SessionCard s={s} clash={clashes.get(s.id)?.length ? "Clashes with another slot" : ""} onOpen={admin ? () => setEditing(slotOf(s)) : undefined} />
                    </li>
                  ))}
                </ol>
              </section>
            ))}
          </div>
          <aside className="cf-unplaced" aria-label="Accepted talks without a place">
            <h3 className="ui-micro">Not placed yet</h3>
            {unplaced.length === 0 && <p className="ui-faint">{subs.data?.some((s) => s.decision === "accepted") ? "Every accepted talk has its place." : "No talk is accepted yet. Accepted talks wait here for a place."}</p>}
            <ul>
              {unplaced.map((t) => (
                <li key={t.id}>
                  <span>{t.title}</span>
                  <span className="fm-muted">{[t.track, `${t.minutes} min`].filter(Boolean).join(" · ")}</span>
                  {admin && (
                    <button type="button" className="ui-btn ui-btn-small" onClick={() => add(t)}>
                      Place
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </aside>
        </div>
      )}
      {editing && <SlotDialog key={editing.id || "new"} slot={editing} title={editing.submission_id ? (titles.get(editing.id) || unplaced.find((t) => t.id === editing.submission_id)?.title || "A talk") : ""} days={days} tracks={view.tracks} onClose={() => setEditing(null)} onSave={save} onRemove={editing.id ? remove : undefined} />}
      {tracksOpen && (
        <TracksDialog
          tracks={view.tracks}
          used={new Set(slots.map((s) => s.track_id ?? ""))}
          onClose={() => setTracksOpen(false)}
          onSave={async (ts) => {
            if (await put(ts, slots, "Tracks changed")) {
              setTracksOpen(false);
            }
          }}
        />
      )}
    </div>
  );
}

/** clashText says which slots clash and why, by their titles and times. */
export function clashText(x: Clash, view: Pick<ScheduleView, "sessions">): string {
  const [a, b] = x.slot_ids.map((id) => view.sessions.find((s) => s.id === id));
  if (!a || !b) {
    return "";
  }
  const pair = `“${a.title}” (${a.start}) and “${b.title}” (${b.start})`;
  const on = formatDay(a.day);
  return x.kind === "speaker" ? `${on}: ${x.speaker} speaks in ${pair} at the same time.` : `${on}: ${pair} overlap${a.track && a.track === b.track ? ` in ${a.track}` : ""}.`;
}

function SessionCard({ s, clash, onOpen }: { s: Session; clash: string; onOpen?: () => void }) {
  const body = (
    <>
      <span className="cf-time ui-tnum">
        {s.start}–{s.end}
      </span>
      <span className="cf-session-title">{s.title}</span>
      {(s.speakers ?? []).length > 0 && <span className="fm-muted">{(s.speakers ?? []).join(", ")}</span>}
      {s.problem && <Badge tone="danger">{s.problem}</Badge>}
      {clash && <Badge tone="warning">{clash}</Badge>}
    </>
  );
  const cls = `cf-session${s.submission_id ? "" : " cf-break"}`;
  return onOpen ? (
    <button type="button" className={cls} onClick={onOpen}>
      {body}
    </button>
  ) : (
    <div className={cls}>{body}</div>
  );
}

function SlotDialog({ slot, title, days, tracks, onClose, onSave, onRemove }: { slot: Slot; title: string; days: string[]; tracks: Track[]; onClose: () => void; onSave: (s: Slot) => Promise<void>; onRemove?: (s: Slot) => Promise<void> }) {
  const [s, setS] = useState<Slot>(slot);
  const [minutes, setMinutes] = useState(String(slot.minutes));
  const [busy, setBusy] = useState(false);
  const n = Number(minutes);
  const ok = /^\d\d:\d\d$/.test(s.start) && n >= 1 && (!!s.submission_id || !!s.title?.trim());
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    await fn();
    setBusy(false);
  };
  const submit = () => ok && !busy && void run(() => onSave({ ...s, minutes: n }));
  return (
    <Modal
      open
      onClose={onClose}
      width={460}
      title={slot.id ? "Change the slot" : slot.submission_id ? "Place the talk" : "Add a slot"}
      footer={
        <>
          {onRemove && (
            <button type="button" className="ui-btn ui-btn-danger" disabled={busy} onClick={() => void run(() => onRemove(slot))}>
              Remove
            </button>
          )}
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={!ok || busy} onClick={submit}>
            {slot.id ? "Save" : slot.submission_id ? "Place" : "Add"}
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {s.submission_id ? (
          <p className="cf-session-title">{title}</p>
        ) : (
          <label className="fm-field">
            <span className="fm-label">Title</span>
            <input className="ui-input" data-autofocus value={s.title ?? ""} placeholder="Lunch" onChange={(e) => setS({ ...s, title: e.target.value })} />
          </label>
        )}
        <div className="cf-pair">
          <div className="fm-field">
            <span className="fm-label">Day</span>
            <Select label="Day" value={s.day} options={days.map((d) => ({ value: d, label: formatDay(d) }))} onChange={(d) => d && setS({ ...s, day: d })} />
          </div>
          <div className="fm-field">
            <span className="fm-label">Track</span>
            <Select label="Track" value={s.track_id ?? null} clearable placeholder="All tracks" options={tracks.map((t) => ({ value: t.id, label: t.name }))} onChange={(t) => setS({ ...s, track_id: t ?? undefined })} />
          </div>
        </div>
        <div className="cf-pair">
          <label className="fm-field">
            <span className="fm-label">Starts at</span>
            <input className="ui-input ui-tnum" type="time" value={s.start} onChange={(e) => setS({ ...s, start: e.target.value })} />
          </label>
          <label className="fm-field">
            <span className="fm-label">Minutes{ok ? `, until ${endOf(s.start, n)}` : ""}</span>
            <input className="ui-input ui-tnum" inputMode="numeric" value={minutes} onChange={(e) => setMinutes(e.target.value.replace(/\D/g, ""))} />
          </label>
        </div>
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

function TracksDialog({ tracks, used, onClose, onSave }: { tracks: Track[]; used: Set<string>; onClose: () => void; onSave: (ts: Track[]) => Promise<void> }) {
  const [list, setList] = useState<Track[]>(tracks.length ? tracks : [{ id: "t1", name: "" }]);
  const [busy, setBusy] = useState(false);
  const named = list.filter((t) => t.name.trim());
  const save = async () => {
    setBusy(true);
    await onSave(named);
    setBusy(false);
  };
  const blank = list.some((t) => !t.name.trim() && used.has(t.id));
  return (
    <Modal
      open
      onClose={onClose}
      width={440}
      title="Tracks"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || blank} onClick={() => void save()}>
            Save the tracks
          </button>
        </>
      }
    >
      <div className="fm-dialog">
        <p className="fm-hint">A track is a room or a stream of its own. A slot without a track is for everybody.</p>
        {list.map((t, i) => (
          <div key={t.id} className="cf-track-row">
            <input className="ui-input" data-autofocus={i === 0 ? true : undefined} aria-label={`Track ${i + 1}`} value={t.name} placeholder="Main hall" onChange={(e) => setList(list.map((x) => (x.id === t.id ? { ...x, name: e.target.value } : x)))} />
            <button type="button" className="ui-icon-btn" aria-label={`Remove ${t.name || `track ${i + 1}`}`} disabled={used.has(t.id)} title={used.has(t.id) ? "Move its slots to another track first" : undefined} onClick={() => setList(list.filter((x) => x.id !== t.id))}>
              <Icon name="trash" size={14} />
            </button>
          </div>
        ))}
        <button type="button" className="ui-link-btn" onClick={() => setList([...list, { id: freshId([...tracks, ...list], "t"), name: "" }])}>
          <Icon name="plus" size={14} /> Add a track
        </button>
        {blank && <p className="ui-field-error">A track with slots needs a name.</p>}
      </div>
    </Modal>
  );
}

