// Mailboxes: the Google Workspace mailboxes the sequences send from. A
// mailbox is connected through Google's consent in a popup that returns
// here; each row shows today's cap (it ramps for a new mailbox), what it
// sent today, its warm-up state and score, and pauses, resumes or removes
// it. The server says whether a mailbox can be connected at all.

import { useEffect, useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, ConfirmButton, Empty, RelDate } from "../components";
import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import type { MailboxView } from "../types";
import { dayOf } from "../ui/format";
import { userName } from "../users";

/** MAILBOX_MESSAGE: what the sign-in popup posts back when it is done. */
export const MAILBOX_MESSAGE = "aemarket-mailbox";

function WarmupCell({ m, floor }: { m: MailboxView; floor: number }) {
  if (!m.warmup_id && m.warmup_score === undefined) {
    return <span className="sales-muted">{m.warmup_state || "Not in warm-up"}</span>;
  }
  const score = m.warmup_score ?? 0;
  return (
    <div className="sales-mb-warmup">
      <div className="sales-mb-meter" role="meter" aria-valuemin={0} aria-valuemax={100} aria-valuenow={score} aria-label={`Warm-up score ${Math.round(score)}`}>
        <span className={score >= floor ? "sales-mb-meter-ok" : "sales-mb-meter-low"} style={{ width: `${Math.max(2, Math.min(100, score))}%` }} />
        <i style={{ left: `${floor}%` }} title={`The floor: ${floor}`} />
      </div>
      <span>
        <strong>{Math.round(score)}</strong> <span className="sales-muted">{m.warmup_state}</span>
      </span>
    </div>
  );
}

/** manages: whether the visitor may change a mailbox: an admin any, an
 *  editor their own (internal/service ownMailbox). */
export function manages(state: { can_write: boolean; can_admin?: boolean; me: string }, m: MailboxView): boolean {
  return state.can_write && (!!state.can_admin || (m.owner || m.connected_by) === state.me);
}

function CapCell({ m }: { m: MailboxView }) {
  const { state, run } = useSales();
  const canWrite = manages(state, m);
  const [cap, setCap] = useState(m.daily_cap ? String(m.daily_cap) : "");
  const share = m.cap_today > 0 ? Math.min(100, (m.sent_today / m.cap_today) * 100) : 0;
  return (
    <div className="sales-mb-cap">
      <div>
        <strong>{m.sent_today}</strong> <span className="sales-muted">of {m.cap_today} today</span>
      </div>
      <div className="sales-mb-bar" aria-hidden="true">
        <span style={{ width: `${share}%` }} />
      </div>
      {canWrite && (
        <label className="sales-mb-own">
          <span className="sales-muted">Own cap</span>
          <input
            type="number"
            min={0}
            max={500}
            placeholder="settings'"
            value={cap}
            onChange={(e) => setCap(e.target.value)}
            onBlur={() => {
              const n = cap.trim() === "" ? 0 : Number(cap);
              if (Number.isFinite(n) && n !== (m.daily_cap ?? 0)) {
                void run(() => salesApi.updateMailbox(m.id, { daily_cap: n }));
              }
            }}
          />
        </label>
      )}
    </div>
  );
}

export function MailboxesScreen() {
  const { state, canWrite, run, toast } = useSales();
  const [email, setEmail] = useState("");
  const caps = state.connectors.mail;
  const floor = state.settings.mail.warmup_floor;

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== window.location.origin || (e.data as { type?: string })?.type !== MAILBOX_MESSAGE) {
        return;
      }
      const d = e.data as { ok: boolean; email?: string; detail?: string };
      toast(d.ok ? { text: `Connected ${d.email}` } : { text: d.detail || "The mailbox was not connected.", tone: "error" });
      void run(() => Promise.resolve());
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [run, toast]);

  const connect = async () => {
    // Opened before the request so the browser lets the popup through.
    const win = window.open("", "aemarket-mailbox", "width=520,height=680");
    const r = await run(() => salesApi.connectMailbox(email.trim()));
    if (r.ok) {
      setEmail("");
    }
    if (r.ok && win) {
      win.location.href = r.value.url;
    } else if (r.ok) {
      window.location.href = r.value.url;
    } else {
      win?.close();
    }
  };

  return (
    <div className="sales-page sales-mailboxes" data-fb="mailboxes">
      <section className="sales-section" data-fb="mailboxes.connect">
        <div className="sales-section-head">
          <h2 className="sales-h2">
            Mailboxes
            <HelpTip id="nav.mailboxes" />
          </h2>
          <span className="sales-muted">
            Sequence emails go from these Google Workspace mailboxes, only after approval and within each mailbox's daily cap.
            {canWrite && !state.can_admin && " You connect and manage your own mailbox; an admin manages the others."}
          </span>
        </div>
        {canWrite && caps.can_connect && (
          <form
            className="sales-mb-connect"
            onSubmit={(e) => {
              e.preventDefault();
              void connect();
            }}
          >
            <input type="email" aria-label="Mailbox address" placeholder="name@aenix.io (optional)" value={email} onChange={(e) => setEmail(e.target.value)} />
            <AsyncButton className="btn btn-primary" onClick={connect} fb="mailboxes.connect.button">
              Connect a Google mailbox
            </AsyncButton>
            <HelpTip id="mailboxes.connect" />
          </form>
        )}
        {!caps.can_connect && <p className="sales-note">{caps.why || "Mailboxes cannot be connected on this server."}</p>}
        {state.connectors.fake && <p className="sales-note">Local demo: Google, MailReach and the enrichers are stand-ins and no email leaves this computer.</p>}
      </section>

      {state.mailboxes.length === 0 ? (
        <Empty>No mailbox is connected yet.</Empty>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-mb-table">
            <thead>
              <tr>
                <th scope="col" data-fb="mailboxes.col.mailbox">Mailbox</th>
                <th scope="col" data-fb="mailboxes.col.cap">
                  Sent today
                  <HelpTip id="mailboxes.col.cap" />
                </th>
                <th scope="col" data-fb="mailboxes.col.warmup">
                  Warm-up
                  <HelpTip id="mailboxes.col.warmup" />
                </th>
                <th scope="col" data-fb="mailboxes.col.state">
                  State
                  <HelpTip id="mailboxes.col.state" />
                </th>
                <th scope="col" aria-label="Actions">
                  <HelpTip id="mailboxes.col.actions" />
                </th>
              </tr>
            </thead>
            <tbody>
              {state.mailboxes.map((m) => (
                <tr key={m.id} data-paused={m.paused || undefined}>
                  <th scope="row">
                    <div className="sales-strong">{m.email}</div>
                    <div className="sales-muted">
                      connected <RelDate at={dayOf(m.connected_at)} />
                      {m.owner || m.connected_by ? ` by ${userName(m.owner || m.connected_by)}` : ""}
                    </div>
                  </th>
                  <td>
                    <CapCell m={m} />
                  </td>
                  <td>
                    <WarmupCell m={m} floor={floor} />
                  </td>
                  <td>
                    {m.ready ? <span className="sales-mb-ready">Sending</span> : <span className="sales-mb-held">{m.not_ready}</span>}
                    {m.health_error && <div className="sales-mb-error">{m.health_error}</div>}
                  </td>
                  <td className="sales-mb-actions">
                    {manages(state, m) && (
                      <>
                        <AsyncButton className="btn sales-btn-sm" onClick={() => run(() => salesApi.updateMailbox(m.id, { paused: !m.paused }))}>
                          {m.paused ? "Resume" : "Pause"}
                        </AsyncButton>
                        <ConfirmButton
                          className="btn sales-btn-sm"
                          label="Remove"
                          confirmLabel="Remove?"
                          title={`Remove ${m.email}`}
                          onConfirm={() => run(() => salesApi.removeMailbox(m.id))}
                        />
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="sales-muted sales-mb-rule" data-fb="mailboxes.rule">
        A company's email goes from the mailbox that wrote to it before, else from the least used one today whose warm-up score is at least {floor}. A new
        mailbox starts at {state.settings.mail.ramp_start} a day and adds {state.settings.mail.ramp_per_day} a day up to {state.settings.mail.daily_cap}.
        <HelpTip id="mailboxes.rule" />
      </p>
      {state.can_admin && state.mailboxes.length > 0 && state.connectors.warmup.configured && (
        <AsyncButton className="btn sales-btn-sm" onClick={() => run(() => salesApi.refreshMailboxes())}>
          Read warm-up scores now
        </AsyncButton>
      )}
      {state.can_admin && state.mailboxes.length > 0 && state.connectors.warmup.configured && <HelpTip id="mailboxes.read_scores" />}
    </div>
  );
}
