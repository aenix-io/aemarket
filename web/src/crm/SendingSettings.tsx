// Sending settings (R7-9): the campaigns part of the settings on one
// screen. Admins edit and save it through PATCH /api/settings; everyone
// else reads it. The values come normalized from the deliverability report.

import { useEffect, useState, type ReactNode } from "react";

import { useSales } from "../context";
import { ErrorState, Skeleton, useToast } from "../ui";
import { campaignsApi, type CampaignSettings } from "./campaignsApi";
import { listLines, postalAddressHint } from "./campaignlogic";
import { errorText, useLoad } from "./useLoad";

const DEFAULT_OPT_OUT = 'If you would rather not hear from us, reply "unsubscribe" or open {{unsubscribe_url}}.';

const PROVIDERS: { key: string; label: string }[] = [
  { key: "gmail", label: "Gmail" },
  { key: "microsoft", label: "Outlook and Microsoft 365" },
  { key: "yahoo", label: "Yahoo" },
];

/** percent: a rate (0–1) as the number of percent shown in an input. */
const percent = (r: number | undefined) => (r === undefined ? "" : String(Number((r * 100).toFixed(3))));
/** rate: a typed percent back to a rate; undefined when empty or not a number. */
const rate = (v: string): number | undefined => {
  const n = Number(v.replace(",", "."));
  return v.trim() === "" || !Number.isFinite(n) ? undefined : n / 100;
};
const int = (v: string): number => {
  const n = Number.parseInt(v, 10);
  return Number.isFinite(n) ? n : 0;
};

function Field({ label, hint, children, wide }: { label: string; hint?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <label className="fm-field" style={wide ? { gridColumn: "1 / -1" } : undefined}>
      <span className="fm-label">{label}</span>
      {children}
      {hint && <span className="fm-hint">{hint}</span>}
    </label>
  );
}

export function SendingSettings() {
  const { state } = useSales();
  const admin = !!state.can_admin;
  const dlv = useLoad(() => campaignsApi.deliverability(), []);
  if (dlv.error && !dlv.data) {
    return <ErrorState text={`The sending settings could not be loaded: ${dlv.error.detail}`} code={dlv.error.code} onRetry={() => void dlv.reload()} />;
  }
  if (!dlv.data) {
    return <Skeleton shape="text" count={10} />;
  }
  if (!dlv.data.settings) {
    return <ErrorState text="The server did not send the sending settings. Reload the page after the server is updated." onRetry={() => void dlv.reload()} />;
  }
  return <SettingsForm initial={dlv.data.settings} admin={admin} onSaved={() => void dlv.reload()} />;
}

export function SettingsForm({ initial, admin, onSaved }: { initial: CampaignSettings; admin: boolean; onSaved: () => void }) {
  const toast = useToast();
  const [s, setS] = useState<CampaignSettings>(initial);
  const [selectors, setSelectors] = useState((initial.dkim_selectors ?? []).join(", "));
  const [seeds, setSeeds] = useState((initial.seed_addresses ?? []).join("\n"));
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setS(initial);
    setSelectors((initial.dkim_selectors ?? []).join(", "));
    setSeeds((initial.seed_addresses ?? []).join("\n"));
  }, [initial]);
  const set = (p: Partial<CampaignSettings>) => setS((x) => ({ ...x, ...p }));
  const hold = s.hold ?? {};
  const setHold = (p: Partial<NonNullable<CampaignSettings["hold"]>>) => set({ hold: { ...hold, ...p } });
  const ramp = s.ramp;
  const caps = s.provider_per_hour ?? {};
  const footerOn = s.sequence_footer !== false;
  const addrHint = postalAddressHint(s.postal_address ?? "");
  const ro = !admin;

  const save = async () => {
    setErr("");
    setBusy(true);
    const out: CampaignSettings = { ...s, dkim_selectors: listLines(selectors), seed_addresses: listLines(seeds), sequence_footer: footerOn };
    delete out.state;
    try {
      await campaignsApi.saveCampaignSettings(out);
      toast.toast({ tone: "success", text: "The sending settings are saved." });
      onSaved();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form
      className="cm-settings"
      data-fb="campaigns.sending"
      onSubmit={(e) => {
        e.preventDefault();
        if (admin) {
          void save();
        }
      }}
    >
      {!admin && <p className="fm-muted">Only admins change these settings; you see them as they are.</p>}

      <section className="fm-card" aria-labelledby="ss-domain-h">
        <h2 id="ss-domain-h" className="fm-h2">
          Domains and DNS
        </h2>
        <div className="cm-settings-grid">
          <Field label="Sending subdomain" hint="Campaigns go from this subdomain only.">
            <input className="ui-input" disabled={ro} value={s.sending_domain} onChange={(e) => set({ sending_domain: e.target.value.trim() })} placeholder="news.aenix.io" />
          </Field>
          <Field label="Main domain" hint="The domain of your own mail; campaigns never use it.">
            <input className="ui-input" disabled={ro} value={s.main_domain} onChange={(e) => set({ main_domain: e.target.value.trim() })} placeholder="aenix.io" />
          </Field>
          <Field label="Return-path domain" hint="Where bounces come back; empty is the sending subdomain.">
            <input className="ui-input" disabled={ro} value={s.return_path_domain ?? ""} onChange={(e) => set({ return_path_domain: e.target.value.trim() })} />
          </Field>
          <Field label="DKIM selectors" hint="The selectors the relay shows for its signing keys, separated by commas.">
            <input className="ui-input" disabled={ro} value={selectors} onChange={(e) => setSelectors(e.target.value)} placeholder="abc123, def456" />
          </Field>
          <Field label="SPF must include" hint="amazonses.com for Amazon SES.">
            <input className="ui-input" disabled={ro} value={s.relay_spf_include ?? ""} onChange={(e) => set({ relay_spf_include: e.target.value.trim() })} />
          </Field>
        </div>
      </section>

      <section className="fm-card" aria-labelledby="ss-footer-h">
        <h2 id="ss-footer-h" className="fm-h2">
          Footer and unsubscribe
        </h2>
        <div className="cm-settings-grid">
          <Field label="Postal address" hint={addrHint || "Street, city with postal code and country, each on its own line."} wide>
            <textarea className={`ui-input fm-textarea${addrHint && (s.postal_address ?? "").trim() ? " ui-invalid" : ""}`} disabled={ro} rows={4} value={s.postal_address ?? ""} onChange={(e) => set({ postal_address: e.target.value })} />
          </Field>
          <Field label="Privacy notice address" hint="Linked from the footer of every campaign.">
            <input className="ui-input" disabled={ro} value={s.privacy_url ?? ""} onChange={(e) => set({ privacy_url: e.target.value.trim() })} placeholder="https://aenix.io/privacy/" />
          </Field>
          <Field label="Unsubscribe page" hint="Empty is this server's own page.">
            <input className="ui-input" disabled={ro} value={s.unsubscribe_base_url ?? ""} onChange={(e) => set({ unsubscribe_base_url: e.target.value.trim() })} />
          </Field>
          <Field label="Unsubscribe mailbox" hint="The address of the mail unsubscribe header.">
            <input className="ui-input" disabled={ro} value={s.unsubscribe_mailbox ?? ""} onChange={(e) => set({ unsubscribe_mailbox: e.target.value.trim() })} />
          </Field>
        </div>
        <label className="fm-check">
          <input type="checkbox" disabled={ro} checked={footerOn} onChange={(e) => set({ sequence_footer: e.target.checked })} />
          <span>Add the opt-out line and the postal address to every sequence email</span>
        </label>
        {footerOn ? (
          <Field label="Opt-out line of sequence email" hint="{{unsubscribe_url}} becomes each person's own unsubscribe link.">
            <input className="ui-input" disabled={ro} value={s.sequence_opt_out_line ?? ""} onChange={(e) => set({ sequence_opt_out_line: e.target.value })} placeholder={DEFAULT_OPT_OUT} />
          </Field>
        ) : (
          <p className="fm-hint ui-warning-text">Sequence email then goes without an unsubscribe line; each template must say how to stop the emails.</p>
        )}
      </section>

      <section className="fm-card" aria-labelledby="ss-limits-h">
        <h2 id="ss-limits-h" className="fm-h2">
          Limits
        </h2>
        <div className="cm-settings-grid">
          <Field label="Warm-up: first day" hint="Emails on the first day of sending.">
            <input className="ui-input" type="number" min={1} disabled={ro} value={ramp.start} onChange={(e) => set({ ramp: { ...ramp, start: int(e.target.value) } })} />
          </Field>
          <Field label="Warm-up: growth per clean day" hint="1.5 means half as much again.">
            <input className="ui-input" type="number" step="0.1" min={1} disabled={ro} value={ramp.growth} onChange={(e) => set({ ramp: { ...ramp, growth: Number(e.target.value) } })} />
          </Field>
          <Field label="Warm-up: most a day" hint="0 is no cap.">
            <input className="ui-input" type="number" min={0} disabled={ro} value={ramp.max ?? 0} onChange={(e) => set({ ramp: { ...ramp, max: int(e.target.value) } })} />
          </Field>
          <Field label="Engaged recipients: days" hint="People who reacted within this many days get the email first.">
            <input className="ui-input" type="number" min={1} disabled={ro} value={s.engaged_days} onChange={(e) => set({ engaged_days: int(e.target.value) })} />
          </Field>
          {PROVIDERS.map((p) => (
            <Field key={p.key} label={`${p.label}: emails an hour`} hint="Empty or 0 is no cap.">
              <input
                className="ui-input"
                type="number"
                min={0}
                disabled={ro}
                value={caps[p.key] ?? ""}
                onChange={(e) => set({ provider_per_hour: { ...caps, [p.key]: int(e.target.value) } })}
              />
            </Field>
          ))}
        </div>
      </section>

      <section className="fm-card" aria-labelledby="ss-hold-h">
        <h2 id="ss-hold-h" className="fm-h2">
          Holding sending
        </h2>
        <p className="fm-hint">The sender looks at the latest sends. Over the warning rate the campaigns screens warn; over the hold rate every campaign stops until an admin resumes sending.</p>
        <div className="cm-settings-grid">
          <Field label="Sends to look at">
            <input className="ui-input" type="number" min={1} disabled={ro} value={hold.window_sends ?? ""} onChange={(e) => setHold({ window_sends: int(e.target.value) })} />
          </Field>
          <Field label="Bounces: warn at, %">
            <input className="ui-input" inputMode="decimal" disabled={ro} value={percent(hold.warn_bounce_rate)} onChange={(e) => setHold({ warn_bounce_rate: rate(e.target.value) })} />
          </Field>
          <Field label="Bounces: hold at, %">
            <input className="ui-input" inputMode="decimal" disabled={ro} value={percent(hold.hold_bounce_rate)} onChange={(e) => setHold({ hold_bounce_rate: rate(e.target.value) })} />
          </Field>
          <Field label="Complaints: warn at, %">
            <input className="ui-input" inputMode="decimal" disabled={ro} value={percent(hold.warn_complaint_rate)} onChange={(e) => setHold({ warn_complaint_rate: rate(e.target.value) })} />
          </Field>
          <Field label="Complaints: hold at, %">
            <input className="ui-input" inputMode="decimal" disabled={ro} value={percent(hold.hold_complaint_rate)} onChange={(e) => setHold({ hold_complaint_rate: rate(e.target.value) })} />
          </Field>
          <Field label="Soft bounces before suppressing" hint="A full or unavailable mailbox this many times in a row.">
            <input className="ui-input" type="number" min={1} disabled={ro} value={s.soft_bounce_limit ?? ""} onChange={(e) => set({ soft_bounce_limit: int(e.target.value) })} />
          </Field>
        </div>
      </section>

      <section className="fm-card" aria-labelledby="ss-track-h">
        <h2 id="ss-track-h" className="fm-h2">
          Tracking and seed inboxes
        </h2>
        <label className="fm-check">
          <input type="checkbox" disabled={ro} checked={s.click_tracking} onChange={(e) => set({ click_tracking: e.target.checked })} />
          <span>Track link clicks in new campaigns (each campaign can turn it off)</span>
        </label>
        <div className="cm-settings-grid">
          <Field label="Seed inboxes" hint="Your own test inboxes at Gmail, Outlook, Yahoo and Microsoft 365, one per line. A seed test sends the campaign to them." wide>
            <textarea className="ui-input fm-textarea" disabled={ro} rows={4} value={seeds} onChange={(e) => setSeeds(e.target.value)} placeholder={"seed.test@gmail.com\nseed.test@outlook.com"} />
          </Field>
        </div>
      </section>

      {err && (
        <p className="ui-field-error" role="alert">
          The settings were not saved: {err}
        </p>
      )}
      {admin && (
        <div className="cm-settings-actions">
          <button type="submit" className="ui-btn ui-btn-primary" disabled={busy}>
            {busy ? "Saving…" : "Save the sending settings"}
          </button>
        </div>
      )}
    </form>
  );
}
