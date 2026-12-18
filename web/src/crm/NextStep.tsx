// Planning a deal's next step in one move: what (call, meeting, email,
// task), a few words, the day in one click and an optional time. The same
// form sits on the deal card, opens from a board card that has no next
// step, and from the morning list of deals to plan.

import { useEffect, useRef, useState, type RefObject } from "react";

import { DatePicker, Icon, Popover, useToast } from "../ui";
import { formatDate, relativeDate } from "../ui/dates";
import { crmApi, type Activity, type ActivityKind } from "./api";
import { dayChoices, STEP_KINDS, stepActivity, stepError, type StepDraft, type StepLinks } from "./nextstep";

export interface NextStepFormProps {
  today: string;
  links: StepLinks;
  /** subject: the words to start from, such as a deal's old next step. */
  subject?: string;
  /** compact: no heading, for a popover. */
  compact?: boolean;
  autoFocus?: boolean;
  onSaved: (a: Activity) => void;
  onCancel?: () => void;
}

/** NextStepForm: the form; Enter in the subject saves. */
export function NextStepForm({ today, links, subject = "", autoFocus, onSaved, onCancel }: NextStepFormProps) {
  const toast = useToast();
  const [d, setD] = useState<StepDraft>({ kind: "call", subject, day: dayChoices(today)[1].day, time: "" });
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (autoFocus) {
      input.current?.focus();
    }
  }, [autoFocus]);
  const set = (p: Partial<StepDraft>) => {
    setD((x) => ({ ...x, ...p }));
    setErr("");
  };
  const save = async () => {
    const e = stepError(d);
    if (e) {
      setErr(e);
      return;
    }
    setBusy(true);
    try {
      const a = await crmApi.createActivity(stepActivity(d, links));
      toast.toast({ text: `Planned: ${a.subject}, ${relativeDate(a.due ?? d.day, today).toLowerCase()}${a.due_time ? ` at ${a.due_time}` : ""}.` });
      onSaved(a);
    } catch (x) {
      setErr(`The next step was not saved: ${x instanceof Error ? x.message : String(x)}`);
    } finally {
      setBusy(false);
    }
  };
  const kindName = STEP_KINDS.find((k) => k.kind === d.kind)?.label ?? "Task";
  return (
    <form
      className="ns-form"
      aria-label="Plan the next step"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape" && onCancel) {
          e.stopPropagation();
          onCancel();
        }
      }}
    >
      <div className="ui-seg ui-seg-inline ns-kinds" role="group" aria-label="What the next step is">
        {STEP_KINDS.map((k) => (
          <button key={k.kind} type="button" className={k.kind === d.kind ? "ui-seg-on" : ""} aria-pressed={k.kind === d.kind} onClick={() => set({ kind: k.kind as ActivityKind })}>
            {k.label}
          </button>
        ))}
      </div>
      <input
        ref={input}
        className="ui-input"
        aria-label="What happens next"
        placeholder={`${kindName}: what about, e.g. ${d.kind === "email" ? "send the proposal" : "agree on the pilot"}`}
        value={d.subject}
        onChange={(e) => set({ subject: e.target.value })}
      />
      <div className="ns-days" role="group" aria-label="When">
        {dayChoices(today).map((c) => (
          <button key={c.label} type="button" className={`ns-day${c.day === d.day ? " ns-day-on" : ""}`} aria-pressed={c.day === d.day} title={formatDate(c.day, today)} onClick={() => set({ day: c.day })}>
            {c.label}
          </button>
        ))}
      </div>
      <div className="ns-when">
        <DatePicker value={d.day || null} today={today} label="Day of the next step" placeholder="Day" onChange={(v) => set({ day: v ?? "" })} />
        <label className="ns-time">
          <Icon name="clock" size={14} />
          <span className="ui-visually-hidden">Time</span>
          <input className="ui-input ui-input-small" type="time" value={d.time} onChange={(e) => set({ time: e.target.value })} />
        </label>
      </div>
      {err && (
        <p className="ui-field-error" role="alert">
          {err}
        </p>
      )}
      <div className="ns-actions">
        {onCancel && (
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onCancel}>
            Cancel
          </button>
        )}
        <button type="submit" className="ui-btn ui-btn-primary" disabled={busy}>
          {busy ? "Saving…" : "Plan"}
        </button>
      </div>
    </form>
  );
}

/** NextStepPopover: the form next to what opened it. */
export function NextStepPopover({
  open,
  anchor,
  title,
  today,
  links,
  subject,
  onClose,
  onSaved,
}: {
  open: boolean;
  anchor: RefObject<HTMLElement | null>;
  title: string;
  today: string;
  links: StepLinks;
  subject?: string;
  onClose: () => void;
  onSaved: (a: Activity) => void;
}) {
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} label={`Next step for ${title}`} width={360} className="ns-pop">
      <div className="ns-pop-head">
        <span className="ui-micro">Next step</span>
        <span className="ui-ellipsis ns-pop-title">{title}</span>
      </div>
      <NextStepForm
        today={today}
        links={links}
        subject={subject}
        compact
        autoFocus
        onCancel={onClose}
        onSaved={(a) => {
          onSaved(a);
          onClose();
        }}
      />
    </Popover>
  );
}
