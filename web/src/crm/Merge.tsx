// Possible duplicates and the merge of two companies or two people
// (docs/design/crm.md, "Duplicates and merging"; crm-ux.md 4.7): the list
// of pairs that may be one record (in CRM Settings and under Companies and
// People), the merge screen at /crm/accounts/merge?keep=&other= and
// /crm/contacts/merge?keep=&other=, the "Merge with…" dialog of a record
// card and the line a card shows when it has possible duplicates.

import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { Link, useSales } from "../context";
import { crmHref } from "../routes";
import { Icon } from "../ui/icons";
import { Modal } from "../ui/Overlay";
import { EmptyState, ErrorState, Skeleton } from "../ui/primitives";
import { useShortcut } from "../ui/Shortcuts";
import { useToast } from "../ui/Toast";
import { usePageTitle } from "../ui/AppShell";
import { count } from "../ui/format";
import { userName } from "../users";
import { searchRecords, type SearchHit } from "./commands";
import { conflictOf } from "./conflict";
import { useCompanyRefs, useCrmConfig } from "./hooks";
import {
  autoFields,
  changedKeys,
  carryChoices,
  defaultChoices,
  duplicatesHref,
  keyLabel,
  mergeApi,
  mergeBody,
  mergeHref,
  movesText,
  NOUN,
  reasonText,
  SOURCE,
  swapChoices,
  TAB_OF,
  valueText,
  type DuplicateCandidate,
  type MergeChoice,
  type MergeKind,
  type MergePreview,
  type MergeRecord,
  type PairRef,
} from "./mergeApi";
import { opsApi, revertText } from "./opsApi";
import { errorText, useLoad } from "./useLoad";

import "./merge.css";

const KIND_TITLE: Record<MergeKind, string> = { company: "Companies", person: "People" };

/** goBack: the page the user came from, or the list when the screen was
 *  opened from outside. */
function useGoBack(kind: MergeKind) {
  const { navigate } = useSales();
  return () => {
    if (window.history.length > 1) {
      window.history.back();
    } else {
      navigate(crmHref(TAB_OF[kind]));
    }
  };
}

// ---------------------------------------------------------------- the list

const pairKey = (d: Pick<DuplicateCandidate, "kind" | "id" | "of_id">) => `${d.kind}|${d.id}|${d.of_id}`;

/** DuplicatesList: the pairs that may be one record, of one kind or of
 *  both, or of one record; each opens the merge screen, and the chosen
 *  ones can be marked as different records. */
export function DuplicatesList({ kind, record }: { kind?: MergeKind; record?: string }) {
  const { state, navigate } = useSales();
  const toast = useToast();
  const canWrite = state.can_write;
  const [showDismissed, setShowDismissed] = useState(false);
  const list = useLoad(() => mergeApi.duplicates({ kind, id: record, dismissed: showDismissed }), [kind, record, showDismissed]);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);

  const items = useMemo(() => list.data?.items ?? [], [list.data]);
  const open = items.filter((d) => !d.dismissed);
  // the choice keeps only pairs the list still shows
  useEffect(() => {
    setPicked((p) => {
      const shown = new Set(items.filter((d) => !d.dismissed).map(pairKey));
      const next = new Set([...p].filter((k) => shown.has(k)));
      return next.size === p.size ? p : next;
    });
  }, [items]);

  const dismiss = async () => {
    const pairs: PairRef[] = open.filter((d) => picked.has(pairKey(d))).map((d) => ({ kind: d.kind, id: d.id, of_id: d.of_id }));
    if (pairs.length === 0) {
      return;
    }
    setBusy(true);
    try {
      const r = await mergeApi.dismiss(pairs);
      setPicked(new Set());
      toast.toast({ tone: "success", text: `${count(r.dismissed, "pair")} marked as different records. They will not be offered as duplicates again.`, ms: 5000 });
      await list.reload();
    } catch (e) {
      toast.toast({ tone: "error", text: `Nothing was marked. ${errorText(e)}`, actions: [{ label: "Retry", run: () => void dismiss() }] });
      await list.reload();
    } finally {
      setBusy(false);
    }
  };

  if (list.error) {
    return <ErrorState text={`The possible duplicates could not be loaded. ${errorText(list.error)}`} onRetry={() => void list.reload()} />;
  }
  if (!list.data) {
    return <Skeleton shape="row" count={6} columns={4} delay={0} />;
  }

  const kinds: MergeKind[] = kind ? [kind] : ["company", "person"];
  const allOn = open.length > 0 && open.every((d) => picked.has(pairKey(d)));
  const toggle = (k: string, on: boolean) =>
    setPicked((p) => {
      const next = new Set(p);
      if (on) {
        next.add(k);
      } else {
        next.delete(k);
      }
      return next;
    });

  const toolbar = (
    <div className="mg-dup-bar">
      {canWrite && open.length > 0 && (
        <label className="ui-form-check">
          <input type="checkbox" checked={allOn} onChange={(e) => setPicked(e.target.checked ? new Set(open.map(pairKey)) : new Set())} />
          {picked.size > 0 ? `${count(picked.size, "pair")} chosen` : "Choose all"}
        </label>
      )}
      {canWrite && picked.size > 0 && (
        <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void dismiss()}>
          {busy ? "Marking…" : "Not a duplicate"}
        </button>
      )}
      <span className="ui-toolbar-gap" />
      <label className="ui-form-check">
        <input type="checkbox" checked={showDismissed} onChange={(e) => setShowDismissed(e.target.checked)} />
        Show pairs marked as different
      </label>
    </div>
  );

  if (items.length === 0) {
    return (
      <div className="mg-dups">
        {toolbar}
        <EmptyState
          icon={kind ?? "company"}
          text={
            record
              ? "No other record looks like this one."
              : kind
                ? `No two ${NOUN[kind][1]} look like the same ${NOUN[kind][0]}.`
                : "No two companies or people look like the same record."
          }
        />
      </div>
    );
  }

  return (
    <div className="mg-dups">
      {toolbar}
      {kinds.map((k) => {
        const rows = items.filter((d) => d.kind === k);
        if (rows.length === 0) {
          return null;
        }
        return (
          <section key={k} className="mg-dup-group" aria-label={KIND_TITLE[k]}>
            {!kind && (
              <h3 className="ui-micro crm-subhead">
                {KIND_TITLE[k]} <span className="ui-faint">{rows.length}</span>
              </h3>
            )}
            <ul className="mg-dup-list">
              {rows.map((d) => (
                <DuplicateRow key={pairKey(d)} d={d} canWrite={canWrite} on={picked.has(pairKey(d))} onToggle={(on) => toggle(pairKey(d), on)} onMerge={() => navigate(mergeHref(d.kind, d.of_id, d.id))} />
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

function DuplicateRow({ d, canWrite, on, onToggle, onMerge }: { d: DuplicateCandidate; canWrite: boolean; on: boolean; onToggle: (on: boolean) => void; onMerge: () => void }) {
  const tab = TAB_OF[d.kind];
  return (
    <li className={`mg-dup${on ? " mg-dup-on" : ""}${d.dismissed ? " mg-dup-off" : ""}`}>
      <span className="mg-dup-check">
        {canWrite && !d.dismissed && <input type="checkbox" checked={on} aria-label={`Choose ${d.name} and ${d.of_name}`} onChange={(e) => onToggle(e.target.checked)} />}
      </span>
      <span className="mg-dup-names">
        <Link href={crmHref(tab, d.id)} className="ui-link">
          {d.name}
        </Link>
        <span className="ui-faint" aria-hidden="true">
          {" "}
          and{" "}
        </span>
        <span className="ui-visually-hidden"> and </span>
        <Link href={crmHref(tab, d.of_id)} className="ui-link">
          {d.of_name}
        </Link>
      </span>
      <span className="mg-dup-why">{reasonText(d)}</span>
      <span className="mg-dup-src ui-faint">{d.dismissed ? "Marked as different" : (SOURCE[d.source] ?? d.source)}</span>
      <span className="mg-dup-act">
        {canWrite && !d.dismissed && (
          <button type="button" className="ui-btn ui-btn-small" onClick={onMerge} aria-label={`Merge ${d.name} and ${d.of_name}`}>
            Merge…
          </button>
        )}
      </span>
    </li>
  );
}

/** DuplicatesPage: /crm/accounts/duplicates and /crm/contacts/duplicates,
 *  with ?record= for the pairs of one record. */
export function DuplicatesPage({ kind }: { kind: MergeKind }) {
  const { route } = useSales();
  const record = route.query.record;
  usePageTitle(`Possible duplicates · ${KIND_TITLE[kind]}`);
  return (
    <div className="crm-page mg-page" data-fb={`crm.${TAB_OF[kind]}.duplicates`}>
      <header className="crm-rec-head">
        <Link href={crmHref(TAB_OF[kind])} className="crm-back">
          <Icon name="chevron-left" size={14} /> {KIND_TITLE[kind]}
        </Link>
        <div className="crm-rec-title">
          <h1>Possible duplicates</h1>
        </div>
        {record && (
          <Link href={duplicatesHref(kind)} className="ui-link">
            Show the possible duplicates of all {NOUN[kind][1]}
          </Link>
        )}
      </header>
      <DuplicatesList kind={kind} record={record} />
    </div>
  );
}

/** DuplicatesLink: "Possible duplicates (N)" for the list's toolbar,
 *  shown while there are any. */
export function DuplicatesLink({ kind }: { kind: MergeKind }) {
  const n = useLoad(() => mergeApi.duplicates({ kind }).then((d) => d.total), [kind]);
  if (!n.data) {
    return null;
  }
  return (
    <Link href={duplicatesHref(kind)} className="ui-btn ui-btn-small ui-btn-ghost">
      Possible duplicates ({n.data})
    </Link>
  );
}

/** DuplicatesHint: the line on a record card that has possible
 *  duplicates, leading to their review. */
export function DuplicatesHint({ kind, id }: { kind: MergeKind; id: string }) {
  const { state } = useSales();
  const dups = useLoad(() => (state.can_write ? mergeApi.duplicates({ kind, id }) : Promise.resolve({ items: [], total: 0 })), [kind, id, state.can_write]);
  const items = dups.data?.items ?? [];
  if (items.length === 0) {
    return null;
  }
  if (items.length === 1) {
    const d = items[0];
    const otherId = d.id === id ? d.of_id : d.id;
    const otherName = d.id === id ? d.of_name : d.name;
    return (
      <p className="mg-hint">
        <Icon name="copy" size={12} /> This may be the same {NOUN[kind][0]} as {otherName} ({reasonText(d).toLowerCase()}).{" "}
        <Link href={mergeHref(kind, id, otherId)} className="ui-link">
          Compare and merge
        </Link>
      </p>
    );
  }
  return (
    <p className="mg-hint">
      <Icon name="copy" size={12} /> {count(items.length, `other ${NOUN[kind][0]}`, `other ${NOUN[kind][1]}`)} may be the same as this one.{" "}
      <Link href={duplicatesHref(kind, id)} className="ui-link">
        Review them
      </Link>
    </p>
  );
}

// ---------------------------------------------------- "Merge with…" dialog

/** MergeWithDialog finds the record to fold into the open one, by the
 *  same search the palette uses, and opens the merge screen with the open
 *  record as the one that stays. */
export function MergeWithDialog({ kind, id, name, onClose }: { kind: MergeKind; id: string; name: string; onClose: () => void }) {
  const { navigate } = useSales();
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<SearchHit[] | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const listId = useId();
  useEffect(() => {
    if (!q.trim()) {
      setHits(null);
      setFailed(null);
      return;
    }
    const ctl = new AbortController();
    const t = window.setTimeout(() => {
      searchRecords(q.trim(), [kind], ctl.signal)
        .then((h) => {
          setHits((h ?? []).filter((x) => x.kind === kind && x.id !== id));
          setFailed(null);
          setActive(0);
        })
        .catch((e) => {
          if (!ctl.signal.aborted) {
            setFailed(errorText(e));
          }
        });
    }, 150);
    return () => {
      ctl.abort();
      window.clearTimeout(t);
    };
  }, [q, kind, id]);
  const pick = (h: SearchHit) => {
    onClose();
    navigate(mergeHref(kind, id, h.id));
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const n = hits?.length ?? 0;
    if (e.key === "ArrowDown" && n) {
      e.preventDefault();
      setActive((a) => (a + 1) % n);
    } else if (e.key === "ArrowUp" && n) {
      e.preventDefault();
      setActive((a) => (a - 1 + n) % n);
    } else if (e.key === "Enter" && hits?.[active]) {
      e.preventDefault();
      pick(hits[active]);
    }
  };
  return (
    <Modal open onClose={onClose} title={`Merge ${name} with…`} width={480}>
      <label className="ui-form-row">
        <span>{kind === "company" ? "The other company" : "The other person"}</span>
        <input
          className="ui-input"
          data-autofocus
          role="combobox"
          aria-expanded={!!hits?.length}
          aria-controls={listId}
          aria-activedescendant={hits?.length ? `${listId}-${active}` : undefined}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={onKey}
          placeholder={kind === "company" ? "Search by name or domain" : "Search by name or email"}
        />
      </label>
      <p className="ui-faint mg-pick-note">You see both side by side and choose the values before anything changes. {name} stays.</p>
      {failed && (
        <p className="ui-field-error" role="alert">
          The search did not work. {failed}
        </p>
      )}
      {hits && hits.length === 0 && !failed && <p className="ui-faint">Nothing found by “{q.trim()}”.</p>}
      {hits && hits.length > 0 && (
        <ul className="mg-pick" role="listbox" id={listId} aria-label="Found">
          {hits.map((h, i) => (
            <li key={h.id} id={`${listId}-${i}`} role="option" aria-selected={i === active} className={i === active ? "mg-pick-on" : ""} onMouseEnter={() => setActive(i)} onClick={() => pick(h)}>
              <span className="mg-pick-name">{h.label}</span>
              {h.detail && <span className="ui-faint"> {h.detail}</span>}
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}

// -------------------------------------------------------- the merge screen

/** MergeScreen is /crm/accounts/merge and /crm/contacts/merge. */
export function MergeScreen({ kind }: { kind: MergeKind }) {
  const { route, setQuery } = useSales();
  const keep = route.query.keep ?? "";
  const other = route.query.other ?? "";
  usePageTitle(kind === "company" ? "Merge two companies" : "Merge two people");
  if (!keep || !other || keep === other) {
    return (
      <div className="crm-page mg-page">
        <EmptyState icon={kind} text={`Choose two different ${NOUN[kind][1]} to merge: open one of them and use “Merge with…”, or start from the possible duplicates.`} />
      </div>
    );
  }
  return <MergeView kind={kind} keep={keep} other={other} onSwap={() => setQuery({ keep: other, other: keep })} />;
}

export interface MergeViewProps {
  kind: MergeKind;
  keep: string;
  other: string;
  onSwap: () => void;
}

/** MergeView: both records side by side, a choice for each field they
 *  fill differently, what is taken without a choice and what moves. */
export function MergeView({ kind, keep, other, onSwap }: MergeViewProps) {
  const { navigate, state } = useSales();
  const toast = useToast();
  const back = useGoBack(kind);
  const { cfg } = useCrmConfig();
  const refs = useCompanyRefs();
  const preview = useLoad(() => mergeApi.preview(kind, keep, other), [kind, keep, other]);
  const [choices, setChoices] = useState<Record<string, MergeChoice>>({});
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState<{ text: string } | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  // choices made before a swap, turned to the new sides
  const carried = useRef<Record<string, MergeChoice> | null>(null);
  const loaded = useRef<string>("");

  useShortcut("escape", () => !busy && back(), { label: "Leave without merging", group: "Merge", id: "merge:back" });

  const p = preview.data;
  useEffect(() => {
    if (!p) {
      return;
    }
    const key = `${p.keep.id}|${p.other.id}|${p.keep.version}|${p.other.version}`;
    if (loaded.current === key) {
      return;
    }
    loaded.current = key;
    setChoices((made) => {
      const from = carried.current ?? made;
      carried.current = null;
      return Object.keys(from).length ? carryChoices(p.fields, from) : defaultChoices(p.fields);
    });
  }, [p]);

  const custom = useMemo(() => Object.fromEntries((cfg?.config.fields ?? []).map((f) => [f.key, f.label])), [cfg]);
  const names = useMemo(() => {
    const m = new Map(refs.map((r) => [r.id, r.name]));
    return (v: string) => m.get(v);
  }, [refs]);

  const swap = () => {
    carried.current = swapChoices(choices);
    setConflict(null);
    setFailed(null);
    onSwap();
  };

  const reloadPreview = async () => {
    setConflict(null);
    setFailed(null);
    await preview.reload();
  };

  const run = async (pv: MergePreview) => {
    setBusy(true);
    setConflict(null);
    setFailed(null);
    try {
      const r = await mergeApi.merge(mergeBody(pv, choices));
      const tab = TAB_OF[kind];
      navigate(crmHref(tab, r.id));
      toast.change(
        `${pv.other.name} merged into ${pv.keep.name}`,
        async () => {
          try {
            const res = await opsApi.revert(r.undo_id);
            toast.toast({ tone: res.skipped.length ? "info" : "success", text: `The merge is undone. ${revertText(res, "Undone")}`, ms: res.skipped.length ? 10_000 : 4000 });
            navigate(crmHref(tab, pv.other.id));
          } catch (e) {
            toast.toast({ tone: "error", text: `The merge was not undone. ${errorText(e)} It stays in the Trash in CRM settings.` });
          }
        },
        { ms: 10_000 },
      );
    } catch (e) {
      const c = conflictOf<MergeRecord>(e);
      if (c) {
        const before = c.current?.id === pv.other.id ? pv.other : pv.keep;
        const keys = c.current ? changedKeys(before, c.current) : [];
        const fieldLabels = new Map(pv.fields.map((f) => [f.key, f.label]));
        const what = keys.length ? `: ${keys.map((k) => fieldLabels.get(k) ?? keyLabel(k, custom)).join(", ")}` : "";
        const who = c.by ? userName(c.by) : "Someone";
        setConflict({ text: `${who} changed ${before.name} after this comparison was loaded${what}. Nothing was merged. Reload the comparison to see the values as they are now.` });
      } else {
        setFailed(`Nothing was merged. ${errorText(e)}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const head = (
    <header className="crm-rec-head">
      <Link href={crmHref(TAB_OF[kind])} className="crm-back">
        <Icon name="chevron-left" size={14} /> {KIND_TITLE[kind]}
      </Link>
      <div className="crm-rec-title">
        <h1>{kind === "company" ? "Merge two companies" : "Merge two people"}</h1>
      </div>
    </header>
  );

  if (preview.error) {
    return (
      <div className="crm-page mg-page">
        {head}
        {preview.error.status === 404 ? (
          <EmptyState icon={kind} text={`One of these ${NOUN[kind][1]} was not found. It may have been merged or deleted already.`} primary={{ label: `Back to ${KIND_TITLE[kind].toLowerCase()}`, run: () => navigate(crmHref(TAB_OF[kind])) }} />
        ) : (
          <ErrorState text={`The comparison could not be loaded. ${errorText(preview.error)}`} onRetry={() => void preview.reload()} />
        )}
      </div>
    );
  }
  if (!p) {
    return (
      <div className="crm-page mg-page" aria-busy="true">
        {head}
        <Skeleton shape="row" count={6} columns={3} delay={0} />
      </div>
    );
  }

  const tab = TAB_OF[kind];
  const auto = autoFields(p);
  const canWrite = state.can_write;

  return (
    <div className="crm-page mg-page" data-fb={`crm.${tab}.merge`}>
      {head}
      <div className="mg-sides">
        <MergeSide role="Stays" rec={p.keep} tab={tab} />
        <button type="button" className="ui-btn ui-btn-small mg-swap" onClick={swap} disabled={busy} aria-label={`Swap: keep ${p.other.name} instead`}>
          <Icon name="sort" size={14} /> Swap
        </button>
        <MergeSide role="Merged into it and removed" rec={p.other} tab={tab} />
      </div>

      {p.fields.length > 0 ? (
        <section className="mg-section" aria-labelledby="mg-fields">
          <h2 id="mg-fields" className="mg-h2">
            Fields they fill differently
          </h2>
          <div className="mg-cols ui-micro" aria-hidden="true">
            <span />
            <span>{p.keep.name}</span>
            <span>{p.other.name}</span>
          </div>
          {p.fields.map((f) => (
            <fieldset key={f.key} className="mg-field">
              <legend className="mg-label">{f.label}</legend>
              <div className={`mg-opts${f.both ? " mg-opts-3" : ""}`}>
                <ChoiceOption name={`mg-${f.key}`} value="keep" checked={choices[f.key] === "keep"} onPick={(v) => setChoices((c) => ({ ...c, [f.key]: v }))} who={p.keep.name}>
                  {f.keep_text || <span className="ui-faint">Empty</span>}
                </ChoiceOption>
                <ChoiceOption name={`mg-${f.key}`} value="other" checked={choices[f.key] === "other"} onPick={(v) => setChoices((c) => ({ ...c, [f.key]: v }))} who={p.other.name}>
                  {f.other_text || <span className="ui-faint">Empty</span>}
                </ChoiceOption>
                {f.both && (
                  <ChoiceOption name={`mg-${f.key}`} value="both" checked={choices[f.key] === "both"} onPick={(v) => setChoices((c) => ({ ...c, [f.key]: v }))} who="">
                    Both, one after the other
                  </ChoiceOption>
                )}
              </div>
            </fieldset>
          ))}
        </section>
      ) : (
        <p className="mg-lead">The two {NOUN[kind][1]} fill no field with different values, so there is nothing to choose.</p>
      )}

      {auto.length > 0 && (
        <section className="mg-section" aria-labelledby="mg-auto">
          <h2 id="mg-auto" className="mg-h2">
            Taken without a choice
          </h2>
          <dl className="mg-auto">
            {auto.map((a) => {
              const text = valueText(a.value, names);
              return (
                <div key={a.key} className="mg-auto-row">
                  <dt>{keyLabel(a.key, custom)}</dt>
                  <dd>
                    {text !== null && <span className="mg-auto-value">{text}</span>}
                    <span className="ui-faint">{a.how === "joined" ? "both lists joined" : `only ${p.other.name} has it`}</span>
                  </dd>
                </div>
              );
            })}
          </dl>
        </section>
      )}

      <section className="mg-section" aria-labelledby="mg-moves">
        <h2 id="mg-moves" className="mg-h2">
          What else changes
        </h2>
        <p className="mg-lead">{movesText(p.moves, p.keep.name)}</p>
        <p className="mg-lead">
          {p.other.name} is removed, and its address opens {p.keep.name}.{p.pairs > 0 ? ` ${p.pairs === 1 ? "This settles the pair" : `This settles ${count(p.pairs, "pair")}`} in the possible duplicates.` : ""} The merge can be undone from the Trash in CRM settings for 30 days.
        </p>
      </section>

      {conflict && (
        <div className="mg-alert" role="alert">
          <p>{conflict.text}</p>
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void reloadPreview()}>
            Reload the comparison
          </button>
        </div>
      )}
      {failed && (
        <p className="ui-field-error" role="alert">
          {failed}
        </p>
      )}

      <div className="mg-foot">
        <button type="button" className="ui-btn" onClick={back}>
          Cancel
        </button>
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy || !!conflict} onClick={() => void run(p)}>
            {busy ? "Merging…" : `Merge into ${p.keep.name}`}
          </button>
        )}
      </div>
    </div>
  );
}

function MergeSide({ role, rec, tab }: { role: string; rec: MergeRecord; tab: "accounts" | "contacts" }) {
  const sub = [rec.domain, rec.email, rec.title, rec.country].filter((x): x is string => typeof x === "string" && x !== "");
  return (
    <div className="mg-side">
      <span className="ui-micro">{role}</span>
      <Link href={crmHref(tab, rec.id)} className="mg-side-name">
        {rec.name}
      </Link>
      {sub.length > 0 && <span className="ui-faint">{sub.join(" · ")}</span>}
    </div>
  );
}

function ChoiceOption({ name, value, checked, onPick, who, children }: { name: string; value: MergeChoice; checked: boolean; onPick: (v: MergeChoice) => void; who: string; children: ReactNode }) {
  return (
    <label className={`mg-opt${checked ? " mg-opt-on" : ""}`}>
      <input type="radio" name={name} value={value} checked={checked} onChange={() => onPick(value)} />
      <span className="mg-opt-body">
        {who && <span className="mg-opt-who ui-micro">{who}</span>}
        <span className="mg-opt-text">{children}</span>
      </span>
    </label>
  );
}
