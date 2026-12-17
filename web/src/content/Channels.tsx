// The Channels tab (admins; docs/design/content.md, "Account"): every
// destination with its connected accounts, their state and expiry, and the
// way to connect one: a sign-in at the destination, pasted keys, a login
// in the service's browser, a GitHub token. The posting slots of each
// account feed the calendar.

import { useEffect, useState } from "react";

import { useSales } from "../context";
import { Badge, EmptyState, ErrorState, Icon, Modal, Skeleton, useToast } from "../ui";
import { BROWSER_VIEW_URL, contentApi, mediaUrl } from "./api";
import { errorText, useAccounts, useDestinations, useLoad } from "./hooks";
import { accountState, DEST_ICON, needsReconnect } from "./logic";
import { Confirm } from "./parts";
import type { ContentScreenProps } from "./screens";
import { GROUP_LABEL, GROUPS, type AccountView, type DestInfo, type Slot } from "./types";
import { dayOf, formatDay } from "../ui/format";

const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

export default function ChannelsScreen({ route }: ContentScreenProps) {
  const { state } = useSales();
  const toast = useToast();
  const dests = useDestinations();
  const accounts = useAccounts();
  const [view, setView] = useState(false);
  useEffect(() => {
    if (route.query.connected) {
      toast.toast({ text: "The account is connected.", tone: "success" });
    } else if (route.query.error) {
      toast.toast({ text: `The account was not connected: ${route.query.error}`, tone: "error" });
    }
  }, []);
  if (!state.can_admin) {
    return <EmptyState icon="lock" text="Only admins connect channels. Ask an admin to connect the account you need." />;
  }
  if (dests.error || accounts.error) {
    return <ErrorState text={`The channels could not be loaded. ${dests.error ?? accounts.error}`} onRetry={() => (dests.reload(), accounts.reload())} />;
  }
  if (!dests.data || !accounts.data) {
    return <Skeleton shape="row" />;
  }
  const hasBrowser = dests.data.some((d) => d.auth === "browser");
  return (
    <div className="sales-page cp-page cp-channels" data-fb="content.channels">
      {hasBrowser && (
        <div className="crm-toolbar">
          <span className="ui-toolbar-gap" />
          <button type="button" className="ui-btn" onClick={() => setView(true)}>
            <Icon name="globe" size={14} /> Open the browser view
          </button>
        </div>
      )}
      {GROUPS.map((g) => {
        const ds = dests.data!.filter((d) => d.group === g);
        if (!ds.length) {
          return null;
        }
        return (
          <section key={g} className="cp-chan-group" aria-label={GROUP_LABEL[g]}>
            <h2 className="cp-h2">{GROUP_LABEL[g]}</h2>
            {ds.map((d) => (
              <Destination key={d.id} d={d} accounts={accounts.data!.filter((a) => a.destination === d.id)} onChanged={accounts.reload} onBrowser={() => setView(true)} />
            ))}
          </section>
        );
      })}
      <Modal open={view} onClose={() => setView(false)} title="Browser view" width={1100}>
        <iframe className="cp-vnc" title="The service's browser" src={BROWSER_VIEW_URL} />
        <p>
          <a className="ui-link" href={BROWSER_VIEW_URL} target="_blank" rel="noreferrer">
            Open it in a new tab
          </a>
        </p>
      </Modal>
    </div>
  );
}

function Destination({ d, accounts, onChanged, onBrowser }: { d: DestInfo; accounts: AccountView[]; onChanged: () => void; onBrowser: () => void }) {
  const [connecting, setConnecting] = useState(false);
  return (
    <article className="cp-chan" aria-label={d.label}>
      <header className="cp-chan-head">
        <Icon name={DEST_ICON[d.id]} size={16} />
        <h3 className="cp-h3">{d.label}</h3>
        <span className="ui-toolbar-gap" />
        {d.auth !== "none" && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => setConnecting(true)}>
            <Icon name="plus" size={14} /> Connect
          </button>
        )}
      </header>
      <p className="ui-faint cp-chan-action">{d.auth === "none" ? "Nothing to connect. " : ""}{d.owner_action}</p>
      {accounts.map((a) => (
        <AccountRow key={a.id} a={a} d={d} onChanged={onChanged} onReconnect={() => setConnecting(true)} onBrowser={onBrowser} />
      ))}
      {connecting && <Connect d={d} onClose={() => setConnecting(false)} onDone={onChanged} onBrowser={onBrowser} />}
    </article>
  );
}

function AccountRow({ a, d, onChanged, onReconnect, onBrowser }: { a: AccountView; d: DestInfo; onChanged: () => void; onReconnect: () => void; onBrowser: () => void }) {
  const toast = useToast();
  const [remove, setRemove] = useState(false);
  const [slots, setSlots] = useState(false);
  const st = accountState(a);
  const refresh = async () => {
    try {
      await contentApi.refreshAccount(a.id);
      toast.toast({ text: `${a.name} is checked and renewed.`, tone: "success" });
      onChanged();
    } catch (e) {
      toast.toast({ text: `${a.name} was not renewed: ${errorText(e)}`, tone: "error" });
    }
  };
  return (
    <div className="cp-acct">
      <div className="cp-acct-main">
        <span className="ui-strong">{a.name}</span>
        {a.handle && <span className="ui-faint">{a.handle}</span>}
        {a.url && (
          <a className="ui-link" href={a.url} target="_blank" rel="noreferrer" aria-label={`Open ${a.name}`}>
            <Icon name="external" size={12} />
          </a>
        )}
        <Badge tone={st.tone}>{st.label}</Badge>
        {a.expires_at && <span className="ui-faint ui-tnum">until {formatDay(dayOf(a.expires_at), undefined, { year: true })}</span>}
        <span className="ui-faint">connected by {a.connected_by}</span>
      </div>
      {a.state_note && <p className="ui-faint">{a.state_note}</p>}
      {a.state_now === "login" && <LoginJob account={a} onBrowser={onBrowser} />}
      <div className="cp-acct-actions">
        {(needsReconnect(a) || a.state_now === "expiring") && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={onReconnect}>
            Reconnect
          </button>
        )}
        {d.auth === "oauth" && !needsReconnect(a) && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void refresh()}>
            Refresh
          </button>
        )}
        {d.auth === "browser" && (
          <button type="button" className="ui-btn ui-btn-small" onClick={onBrowser}>
            Open the browser view
          </button>
        )}
        <button type="button" className="ui-btn ui-btn-small" aria-expanded={slots} onClick={() => setSlots((x) => !x)}>
          Posting times{a.slots?.length ? ` (${a.slots.length})` : ""}
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost cp-danger" onClick={() => setRemove(true)}>
          Remove
        </button>
      </div>
      {slots && <Slots a={a} onSaved={onChanged} />}
      <Confirm
        open={remove}
        title={`Remove ${a.name}`}
        text="The account and its stored keys are removed from aemarket. Posts already published stay where they are."
        confirm="Remove"
        danger
        onClose={() => setRemove(false)}
        onConfirm={() =>
          void contentApi.deleteAccount(a.id).then(
            () => onChanged(),
            (e) => toast.toast({ text: errorText(e), tone: "error" }),
          )
        }
      />
    </div>
  );
}

/** sortSlots: by weekday (Monday first), then time. Pure. */
export function sortSlots(s: readonly Slot[]): Slot[] {
  return [...s].sort((a, b) => ((a.weekday + 6) % 7) - ((b.weekday + 6) % 7) || a.time.localeCompare(b.time));
}

function Slots({ a, onSaved }: { a: AccountView; onSaved: () => void }) {
  const toast = useToast();
  const [rows, setRows] = useState<Slot[]>(sortSlots(a.slots ?? []));
  const save = async () => {
    try {
      await contentApi.patchAccount(a.id, { slots: sortSlots(rows.filter((r) => /^\d{2}:\d{2}$/.test(r.time))) });
      toast.toast({ text: "The posting times are saved.", tone: "success" });
      onSaved();
    } catch (e) {
      toast.toast({ text: errorText(e), tone: "error" });
    }
  };
  return (
    <div className="cp-slots">
      {rows.map((r, i) => (
        <div key={i} className="cp-chapter">
          <select className="ui-input ui-input-small" aria-label="Weekday" value={r.weekday} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, weekday: Number(e.target.value) } : x)))}>
            {[1, 2, 3, 4, 5, 6, 0].map((w) => (
              <option key={w} value={w}>
                {WEEKDAYS[w]}
              </option>
            ))}
          </select>
          <input className="ui-input ui-input-small" type="time" aria-label="Time" value={r.time} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, time: e.target.value } : x)))} />
          <button type="button" className="ui-icon-btn" aria-label="Remove this time" onClick={() => setRows(rows.filter((_, j) => j !== i))}>
            <Icon name="x" size={14} />
          </button>
        </div>
      ))}
      <div className="crm-form-actions">
        <button type="button" className="ui-btn ui-btn-small" onClick={() => setRows([...rows, { weekday: 1, time: "09:00" }])}>
          <Icon name="plus" size={14} /> Add a time
        </button>
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => void save()}>
          Save
        </button>
      </div>
    </div>
  );
}

function LoginJob({ account, onBrowser }: { account: AccountView; onBrowser: () => void }) {
  const [tick, setTick] = useState(0);
  const jobs = useLoad(() => contentApi.browserJobs({ account_id: account.id }), [account.id, tick]);
  useEffect(() => {
    const t = window.setInterval(() => setTick((x) => x + 1), 5000);
    return () => window.clearInterval(t);
  }, []);
  const job = [...(jobs.data ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at))[0];
  return (
    <div className="cp-login">
      <p>
        Log in to {account.name} in the browser view; the session then stays with the service.{" "}
        <button type="button" className="ui-link-btn" onClick={onBrowser}>
          Open the browser view
        </button>
      </p>
      {job && (
        <p className="ui-faint">
          The login page is {job.status === "queued" ? "waiting for the browser" : job.status === "taken" ? "open in the browser" : job.status === "failed" ? `not open: ${job.error ?? "the browser failed"}` : "done"}.
        </p>
      )}
      {job?.steps?.length ? (
        <div className="cp-shots">
          {job.steps.map((s) => (
            <figure key={s.sha}>
              <img src={mediaUrl(s.sha)} alt={`Browser step: ${s.step}`} loading="lazy" />
              <figcaption className="ui-faint">{s.step}</figcaption>
            </figure>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function Connect({ d, onClose, onDone, onBrowser }: { d: DestInfo; onClose: () => void; onDone: () => void; onBrowser: () => void }) {
  const toast = useToast();
  const [values, setValues] = useState<Record<string, string>>({});
  const [instance, setInstance] = useState("");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const tokenFields = d.auth === "git" && !d.token_fields?.length ? [{ key: "token", label: "GitHub token", secret: true, help: "A fine-grained token with contents and pull requests on the site's repository or your fork" }] : (d.token_fields ?? []);
  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      if (d.auth === "oauth") {
        const r = await contentApi.connect(d.id, d.id === "mastodon" ? instance.trim() : undefined);
        window.location.assign(r.url);
        return;
      }
      if (d.auth === "browser") {
        await contentApi.connectBrowser(d.id, name.trim() || d.label);
        toast.toast({ text: "The login page is opening in the browser view.", tone: "success" });
        onDone();
        onClose();
        onBrowser();
        return;
      }
      await contentApi.connectToken(d.id, values);
      toast.toast({ text: `${d.label} is connected.`, tone: "success" });
      onDone();
      onClose();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const ready =
    d.auth === "oauth" ? d.id !== "mastodon" || /\S+\.\S+/.test(instance) : d.auth === "browser" ? true : tokenFields.filter((f) => f.secret || f.key === "chat_id" || f.key === "handle" || f.key === "publication_id").every((f) => (values[f.key] ?? "").trim());
  return (
    <Modal
      open
      onClose={onClose}
      title={`Connect ${d.label}`}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || !ready} onClick={() => void submit()}>
            {d.auth === "oauth" ? `Sign in at ${d.label}` : d.auth === "browser" ? "Open the login page" : "Connect"}
          </button>
        </>
      }
    >
      <form
        className="cp-connect"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready && !busy) {
            void submit();
          }
        }}
      >
        <p className="ui-faint">{d.owner_action}</p>
        {d.auth === "oauth" && d.id === "mastodon" && (
          <label className="crm-field">
            <span className="crm-label">Instance</span>
            <input className="ui-input" data-autofocus placeholder="mastodon.social" value={instance} onChange={(e) => setInstance(e.target.value)} />
          </label>
        )}
        {d.auth === "browser" && (
          <label className="crm-field">
            <span className="crm-label">Name of the account</span>
            <input className="ui-input" data-autofocus placeholder={d.label} value={name} onChange={(e) => setName(e.target.value)} />
          </label>
        )}
        {(d.auth === "token" || d.auth === "git") &&
          tokenFields.map((f, i) => (
            <label key={f.key} className="crm-field">
              <span className="crm-label">{f.label}</span>
              <input
                className="ui-input"
                type={f.secret ? "password" : "text"}
                autoComplete="off"
                data-autofocus={i === 0 ? true : undefined}
                placeholder={f.help}
                value={values[f.key] ?? ""}
                onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
              />
            </label>
          ))}
        {error && (
          <p className="ui-danger-text" role="alert">
            {error}
          </p>
        )}
      </form>
    </Modal>
  );
}
