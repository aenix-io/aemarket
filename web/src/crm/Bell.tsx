// The bell in the header (crm-ux.md 7): the reminders due now (tasks and
// next steps, overdue first) and the notifications (a lead from a form, a
// failed send, a deal handed over). The count is what is due plus what is
// unseen; opening the bell marks the notifications seen.

import { useCallback, useEffect, useRef, useState } from "react";

import { Bell } from "../ui/AppShell";
import { relativeDate } from "../ui/dates";
import { Icon } from "../ui/icons";
import { EmptyState } from "../ui/primitives";
import { useToast } from "../ui/Toast";
import { crmApi, type Notification, type Reminder } from "./dealsApi";
import { crmHref } from "../routes";
import "./deals.css";
import { dayOf } from "../ui/format";

const POLL_MS = 60_000;

export interface BellData {
  reminders: Reminder[];
  notifications: Notification[];
  unseen: number;
}

/** bellCount: what the badge shows: reminders not yet seen plus unseen
 *  notifications. */
export function bellCount(d: BellData): number {
  return d.reminders.filter((r) => !r.seen).length + d.unseen;
}

/** hrefOf: where a notification leads, "" for none. */
function hrefOf(n: Notification): string {
  if (n.kind === "portal" && n.company_id) {
    return `${crmHref("accounts", n.company_id)}?tab=portal`;
  }
  return n.deal_id ? crmHref("deals", n.deal_id) : "";
}

export function CrmBell({ navigate, today, initial }: { navigate: (href: string) => void; today: string; initial?: BellData }) {
  const toast = useToast();
  const [data, setData] = useState<BellData>(initial ?? { reminders: [], notifications: [], unseen: 0 });
  const [error, setError] = useState<string | null>(null);
  const live = useRef(true);

  const load = useCallback(async () => {
    try {
      const [reminders, n] = await Promise.all([crmApi.reminders(), crmApi.notifications()]);
      if (live.current) {
        setData({
          reminders,
          notifications: n.notifications,
          unseen: n.unseen,
        });
        setError(null);
      }
    } catch (e) {
      if (live.current) {
        setError(e instanceof Error ? e.message : String(e));
      }
    }
  }, []);

  useEffect(() => {
    live.current = true;
    if (!initial) {
      void load();
    }
    const t = window.setInterval(() => document.visibilityState === "visible" && void load(), POLL_MS);
    return () => {
      live.current = false;
      window.clearInterval(t);
    };
  }, [load]);

  const onOpen = (open: boolean) => {
    if (!open) {
      return;
    }
    const ids = data.notifications.filter((n) => !n.seen_at).map((n) => n.id);
    if (ids.length) {
      crmApi
        .seeNotifications(ids)
        .then(() =>
          setData((d) => ({
            ...d,
            unseen: 0,
            notifications: d.notifications.map((n) => (ids.includes(n.id) ? { ...n, seen_at: new Date().toISOString() } : n)),
          })),
        )
        .catch(() => undefined);
    }
  };

  const done = async (r: Reminder) => {
    if (!r.activity_id) {
      return;
    }
    try {
      await crmApi.completeActivity(r.activity_id, true);
      setData((d) => ({ ...d, reminders: d.reminders.filter((x) => x !== r) }));
      toast.change(`${r.subject} done`, async () => {
        await crmApi.completeActivity(r.activity_id!, false);
        await load();
      });
    } catch (e) {
      toast.toast({
        text: `The task was not marked done: ${e instanceof Error ? e.message : String(e)}`,
        tone: "error",
      });
    }
  };

  const dismiss = async (r: Reminder) => {
    if (!r.activity_id) {
      return;
    }
    setData((d) => ({
      ...d,
      reminders: d.reminders.map((x) => (x === r ? { ...x, seen: true } : x)),
    }));
    try {
      await crmApi.activityReminded(r.activity_id);
    } catch {
      void load();
    }
  };

  const count = bellCount(data);
  return (
    <Bell count={count} onOpenChange={onOpen}>
      <div className="dl-bell">
        {error && data.reminders.length === 0 && data.notifications.length === 0 ? (
          <p className="ui-danger-text">
            The reminders could not be loaded: {error}{" "}
            <button type="button" className="dl-link" onClick={() => void load()}>
              Retry
            </button>
          </p>
        ) : data.reminders.length === 0 && data.notifications.length === 0 ? (
          <EmptyState icon="bell" text="Nothing is due. Tasks with a reminder, next steps and new leads appear here." />
        ) : (
          <>
            {data.reminders.length > 0 && (
              <section aria-label="Due">
                <h3 className="ui-micro">Due</h3>
                <ul className="dl-bell-list">
                  {data.reminders.map((r, i) => (
                    <li key={`${r.kind}-${r.activity_id ?? r.deal_id}-${i}`} className={`dl-bell-item${r.seen ? "" : " dl-bell-new"}`}>
                      <Icon name={r.kind === "next_step" ? "arrow-right" : "check"} size={14} />
                      <div className="dl-bell-main">
                        <button type="button" className="dl-link" onClick={() => r.deal_id && navigate(crmHref("deals", r.deal_id))} disabled={!r.deal_id}>
                          {r.subject}
                        </button>
                        <span className="ui-faint ui-ellipsis">{[r.deal_title, r.due ? relativeDate(r.due, today) : "", r.due_time].filter(Boolean).join(" · ")}</span>
                        {r.overdue && <span className="ui-danger-text">Overdue</span>}
                      </div>
                      {r.activity_id && (
                        <>
                          <button type="button" className="ui-btn ui-btn-small" onClick={() => void done(r)}>
                            Done
                          </button>
                          {!r.seen && (
                            <button type="button" className="ui-icon-btn" aria-label={`Hide the reminder of ${r.subject}`} onClick={() => void dismiss(r)}>
                              <Icon name="x" size={12} />
                            </button>
                          )}
                        </>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {data.notifications.length > 0 && (
              <section aria-label="Notifications">
                <h3 className="ui-micro">Notifications</h3>
                <ul className="dl-bell-list">
                  {data.notifications.map((n) => (
                    <li key={n.id} className={`dl-bell-item${n.seen_at ? "" : " dl-bell-new"}`}>
                      <Icon name={n.mail_error ? "alert" : n.form_id ? "inbox" : "bell"} size={14} />
                      <div className="dl-bell-main">
                        <button type="button" className="dl-link" disabled={!hrefOf(n)} onClick={() => navigate(hrefOf(n))}>
                          {n.subject}
                        </button>
                        {(n.body || n.mail_error) && <span className={n.mail_error ? "ui-danger-text" : "ui-faint"}>{n.mail_error ?? n.body}</span>}
                        <span className="ui-faint">{relativeDate(dayOf(n.at), today)}</span>
                      </div>
                    </li>
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
      </div>
    </Bell>
  );
}
