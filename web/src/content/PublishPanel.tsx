// The publish panel the editor opens (docs/design/content.md,
// "Publishing"): the destinations grouped as Networks, Blogs and sites,
// Video and By hand, a checkbox and an account each. "Create drafts" makes
// a draft variant per chosen destination; "Write the posts" also sends
// Claude one task to write them in each destination's native format.

import { useMemo, useState } from "react";

import { useSales } from "../context";
import { contentHref } from "../routes";
import { ErrorState, Icon, Select, Skeleton } from "../ui";
import { contentApi } from "./api";
import { errorText, useAccounts, useDestinations } from "./hooks";
import { DEST_ICON } from "./logic";
import { GROUP_LABEL, GROUPS, type AccountView, type DestInfo, type Destination, type VariantView } from "./types";

export interface PublishPanelProps {
  articleId: string;
  lang: string;
  original: string;
  sourceHash: string;
  onClose: () => void;
  /** onCreated: called with the drafts made (the editor may refresh). */
  onCreated?: (vs: VariantView[]) => void;
}

interface Choice {
  on: boolean;
  account: string | null;
}

/** defaultAccount: the only usable account of a destination, if there is one. */
export function defaultAccount(d: Destination, accounts: readonly AccountView[]): string | null {
  const usable = accounts.filter((a) => a.destination === d && (a.state_now === "ok" || a.state_now === "expiring"));
  return usable.length === 1 ? usable[0].id : null;
}

export function PublishPanel({ articleId, lang, original, sourceHash, onClose, onCreated }: PublishPanelProps) {
  const { state, navigate } = useSales();
  const dests = useDestinations();
  const accounts = useAccounts();
  const [choices, setChoices] = useState<Partial<Record<Destination, Choice>>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<{ variants: VariantView[]; note: string } | null>(null);

  const grouped = useMemo(() => {
    const m = new Map<string, DestInfo[]>();
    for (const d of dests.data ?? []) {
      m.set(d.group, [...(m.get(d.group) ?? []), d]);
    }
    return m;
  }, [dests.data]);

  if (dests.error || accounts.error) {
    return <ErrorState text={`The destinations could not be loaded. ${dests.error ?? accounts.error}`} onRetry={() => (dests.reload(), accounts.reload())} />;
  }
  if (!dests.data || !accounts.data) {
    return <Skeleton shape="row" count={6} />;
  }
  const accts = accounts.data;
  const chosen = (Object.entries(choices) as [Destination, Choice][]).filter(([, c]) => c.on);
  const toggle = (d: Destination) =>
    setChoices((m) => {
      const cur = m[d];
      return { ...m, [d]: cur ? { ...cur, on: !cur.on } : { on: true, account: defaultAccount(d, accts) } };
    });

  const run = async (write: boolean) => {
    setBusy(true);
    setError(null);
    try {
      const vs = await contentApi.batch({
        article_id: articleId,
        lang,
        original,
        source_hash: sourceHash,
        targets: chosen.map(([destination, c]) => ({ destination, account_id: c.account ?? undefined })),
      });
      let note = `${vs.length} ${vs.length === 1 ? "draft is" : "drafts are"} ready in the composer.`;
      if (write) {
        // The drafts exist from here on: a refused task must not read as
        // if nothing was made, or a second press would make them twice.
        try {
          const r = await contentApi.write(articleId, vs.map((v) => v.id));
          note = r.hook
            ? `${vs.length} ${vs.length === 1 ? "draft was" : "drafts were"} created and sent to Claude to write in each network's format.`
            : `${vs.length} ${vs.length === 1 ? "draft was" : "drafts were"} created. The Claude task queue is not connected yet, so write them in the composer for now.`;
        } catch (e) {
          note = `${vs.length} ${vs.length === 1 ? "draft was" : "drafts were"} created, but not sent to Claude: ${errorText(e)} Each draft already starts in its network's format; press Write the posts in the composer later.`;
        }
      }
      setDone({ variants: vs, note });
      onCreated?.(vs);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <div className="cp-panel" role="region" aria-label="Publish">
        <p>{done.note}</p>
        <div className="crm-form-actions">
          {done.variants[0] && (
            <button type="button" className="ui-btn ui-btn-primary" onClick={() => navigate(contentHref("posts", done.variants[0].id))}>
              Open the composer
            </button>
          )}
          <button type="button" className="ui-btn" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="cp-panel" role="region" aria-label="Publish">
      {GROUPS.filter((g) => grouped.has(g)).map((g) => (
        <fieldset key={g} className="cp-panel-group">
          <legend className="cp-h3">{GROUP_LABEL[g]}</legend>
          {grouped.get(g)!.map((d) => {
            const c = choices[d.id];
            const own = accts.filter((a) => a.destination === d.id);
            const needsAccount = d.auth !== "none";
            return (
              <div key={d.id} className={`cp-panel-row${c?.on ? " cp-panel-row-on" : ""}`}>
                <label className="cp-panel-check">
                  <input type="checkbox" checked={!!c?.on} onChange={() => toggle(d.id)} />
                  <Icon name={DEST_ICON[d.id]} size={14} />
                  <span>{d.label}</span>
                </label>
                {needsAccount &&
                  (own.length ? (
                    c?.on && (
                      <Select
                        label={`${d.label} account`}
                        placeholder="Choose the account"
                        value={c.account}
                        options={own.map((a) => ({ value: a.id, label: `${a.name}${a.state_now === "ok" ? "" : ` (${a.state_now})`}` }))}
                        onChange={(v) => setChoices((m) => ({ ...m, [d.id]: { on: true, account: v } }))}
                      />
                    )
                  ) : state.can_admin ? (
                    <a className="ui-faint cp-panel-connect" href={contentHref("channels")}>
                      Connect in Channels
                    </a>
                  ) : (
                    <span className="ui-faint">No account connected</span>
                  ))}
              </div>
            );
          })}
        </fieldset>
      ))}
      {error && (
        <p className="ui-danger-text" role="alert">
          The drafts were not created: {error}
        </p>
      )}
      <div className="crm-form-actions">
        <button type="button" className="ui-btn ui-btn-primary" disabled={busy || chosen.length === 0} onClick={() => void run(true)}>
          <Icon name="sparkle" size={14} /> Write the posts
        </button>
        <button type="button" className="ui-btn" disabled={busy || chosen.length === 0} onClick={() => void run(false)}>
          Create drafts
        </button>
        <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
          Cancel
        </button>
        <span className="ui-faint">{chosen.length ? `${chosen.length} chosen` : "Choose where to publish"}</span>
      </div>
    </div>
  );
}
