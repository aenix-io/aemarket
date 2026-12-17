// The composer (docs/design/content.md, "The composer"; modelled on
// Typefully and Buffer): the original text on the left, a tab per
// destination's version on the right with its fields, the thread builder,
// media with alt text and crop previews, the first comment, the time, the
// account, the X price, the checks and the approval; a live preview drawn
// like the destination. Every edit saves itself a moment after typing
// stops; an edit of approved text drops the approval.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { contentHref, type Route } from "../routes";
import { Badge, DatePicker, EmptyState, ErrorState, Icon, Select, Skeleton, Tabs, useToast } from "../ui";
import { contentApi } from "./api";
import { destMap, errorStatus, errorText, useAccounts, useDestinations, useLoad } from "./hooks";
import { cropsFor, DEST_SHORT, localDay, localTime, rescheduleTo, splitAt, splitParagraphs, STATUS_TONE, usd } from "./logic";
import { countPart, liveChecks, titleLimit, xCost } from "./measure";
import { Confirm, CropPreview, Uploader } from "./parts";
import { K8sBlogPanel } from "./K8sBlogPanel";
import { Preview } from "./Preview";
import { STATUS_LABEL, type AccountView, type Check, type DestInfo, type Destination, type Media, type Part, type VariantView } from "./types";

export interface ComposerProps {
  id: string;
  route: Route;
}

export default function Composer({ id }: ComposerProps) {
  if (id === "new") {
    return <NewPost />;
  }
  return <ComposerFor id={id} />;
}

// ---- a new standalone post ----

function NewPost() {
  const { navigate, canWrite } = useSales();
  const dests = useDestinations();
  const accounts = useAccounts();
  const [dest, setDest] = useState<Destination | null>(null);
  const [account, setAccount] = useState<string | null>(null);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (!canWrite) {
    return <EmptyState icon="lock" text="This account can read the posts but not write them." />;
  }
  const choices = (dests.data ?? []).filter((d) => d.group !== "video");
  const accts = (accounts.data ?? []).filter((a) => a.destination === dest);
  const create = async () => {
    if (!dest) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const v = await contentApi.createVariant({ destination: dest, account_id: account ?? undefined, original: text, parts: [{ text }] });
      navigate(contentHref("posts", v.id));
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <div className="sales-page cp-page cp-new" data-fb="content.posts.new">
      <a className="ui-link cp-back" href={contentHref("posts")}>
        <Icon name="arrow-left" size={14} /> Posts
      </a>
      <h1 className="cp-h1">New post</h1>
      <div className="crm-field">
        <span className="crm-label">Where</span>
        <Select label="Destination" placeholder="Choose where to publish" value={dest} options={choices.map((d) => ({ value: d.id, label: d.label }))} onChange={(v) => setDest(v as Destination | null)} />
      </div>
      {dest && (
        <div className="crm-field">
          <span className="crm-label">Account</span>
          {accts.length ? (
            <Select label="Account" placeholder="Choose the account" value={account} options={accts.map((a) => ({ value: a.id, label: a.name }))} onChange={setAccount} />
          ) : (
            <span className="ui-faint">No account of this destination is connected yet; you can choose it later.</span>
          )}
        </div>
      )}
      <label className="crm-field">
        <span className="crm-label">Text</span>
        <textarea className="ui-input crm-textarea cp-text" rows={8} value={text} onChange={(e) => setText(e.target.value)} placeholder="Write the post. The version for the network can differ; you edit it on the next screen." />
      </label>
      {error && (
        <p className="ui-danger-text" role="alert">
          The post was not created: {error}
        </p>
      )}
      <div className="crm-form-actions">
        <button type="button" className="ui-btn ui-btn-primary" disabled={!dest || busy} onClick={() => void create()}>
          Create the draft
        </button>
      </div>
    </div>
  );
}

// ---- the composer of a variant and its siblings ----

type SaveState = "saved" | "saving" | "dirty" | "error";

function ComposerFor({ id }: { id: string }) {
  const { navigate } = useSales();
  const first = useLoad(() => contentApi.variant(id), [id]);
  const v = first.data;
  const siblings = useLoad(
    () => (v?.article_id ? contentApi.variants({ article_id: v.article_id }) : v?.video_id ? contentApi.variants({ video_id: v.video_id }) : Promise.resolve(v ? [v] : [])),
    [v?.article_id, v?.video_id, v?.id],
  );
  const video = useLoad(() => (v?.video_id ? contentApi.video(v.video_id) : Promise.resolve(null)), [v?.video_id]);
  const dests = useDestinations();
  const accounts = useAccounts();
  if (first.error) {
    return <ErrorState text={`The post could not be loaded. ${first.error}`} onRetry={first.reload} />;
  }
  if (!v || !dests.data) {
    return <Skeleton shape="text" />;
  }
  const list = siblings.data?.some((x) => x.id === id) ? siblings.data : [v];
  const byDest = destMap(dests.data);
  return (
    <div className="sales-page cp-page cp-composer" data-fb="content.composer">
      <div className="cp-composer-head">
        <a className="ui-link cp-back" href={contentHref("posts")}>
          <Icon name="arrow-left" size={14} /> Posts
        </a>
        {list.length > 1 && (
          <Tabs
            label="Versions"
            value={id}
            items={list.map((x) => ({ id: x.id, label: `${DEST_SHORT[x.destination]}${x.account_name ? ` · ${x.account_name}` : ""}`, icon: x.checks.some((c) => c.level === "error") ? "alert" : undefined }))}
            onChange={(x) => navigate(contentHref("posts", x))}
          />
        )}
      </div>
      <Editor
        key={`${id}:${v.updated_at ?? ""}:${v.status}`}
        initial={v}
        siblings={list}
        dest={byDest.get(v.destination)}
        accounts={accounts.data ?? []}
        video={video.data ?? undefined}
        onReload={() => {
          first.reload();
          siblings.reload();
        }}
      />
    </div>
  );
}

interface EditorProps {
  initial: VariantView;
  siblings: VariantView[];
  dest?: DestInfo;
  accounts: AccountView[];
  video?: import("./types").Video;
  onReload: () => void;
}

type Editable = Pick<VariantView, "title" | "parts" | "fields" | "first_comment" | "scheduled_at" | "account_id" | "original">;

const SAVE_MS = 800;

function Editor({ initial, siblings, dest, accounts, video, onReload }: EditorProps) {
  const { today, navigate, canWrite } = useSales();
  const toast = useToast();
  const [v, setV] = useState<VariantView>(initial);
  const [save, setSave] = useState<SaveState>("saved");
  const [saveError, setSaveError] = useState("");
  const [droppedApproval, setDroppedApproval] = useState(false);
  const [confirm, setConfirm] = useState<"reset" | "delete" | null>(null);
  const [busy, setBusy] = useState(false);
  const edits = useRef(0);
  const timer = useRef<number | undefined>(undefined);
  const pending = useRef<Partial<Editable>>({});
  const readOnly = !canWrite || v.status === "published" || v.status === "publishing";

  const flush = useCallback(async () => {
    window.clearTimeout(timer.current);
    const body = pending.current;
    if (Object.keys(body).length === 0) {
      return true;
    }
    pending.current = {};
    const mark = edits.current;
    setSave("saving");
    try {
      const next = await contentApi.patchVariant(initial.id, body);
      if (edits.current === mark) {
        setV((cur) => ({ ...next, parts: cur.parts, title: cur.title, fields: cur.fields, first_comment: cur.first_comment }));
        setSave("saved");
      }
      setV((cur) => ({ ...cur, status: next.status, checks: next.checks, hash: next.hash, approved_hash: next.approved_hash, x_cost_usd: next.x_cost_usd, edited: next.edited }));
      if (initial.approved_hash && !next.approved_hash) {
        setDroppedApproval(true);
      }
      return true;
    } catch (e) {
      pending.current = { ...body, ...pending.current };
      setSave("error");
      setSaveError(errorText(e));
      return false;
    }
  }, [initial.id, initial.approved_hash]);

  useEffect(() => () => window.clearTimeout(timer.current), []);
  // Save what is pending when leaving the post.
  useEffect(
    () => () => {
      if (Object.keys(pending.current).length) {
        void contentApi.patchVariant(initial.id, pending.current).catch(() => undefined);
      }
    },
    [initial.id],
  );

  const edit = (patch: Partial<Editable>) => {
    if (readOnly) {
      return;
    }
    edits.current++;
    setV((cur) => ({ ...cur, ...patch }));
    pending.current = { ...pending.current, ...patch };
    setSave("dirty");
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void flush(), SAVE_MS);
  };

  const account = accounts.find((a) => a.id === v.account_id);
  const live = useMemo(() => liveChecks(v, account), [v.parts, v.first_comment, v.fields, v.destination, account]);
  const LIVE_CODES = new Set(["too_long", "too_long_bytes"]);
  const checks: Check[] = [...live, ...(v.checks ?? []).filter((c) => !LIVE_CODES.has(c.code))];
  const errors = checks.filter((c) => c.level === "error");
  const approved = !!v.approved_hash && (v.status === "approved" || v.status === "scheduled");

  const setPart = (i: number, p: Partial<Part>) => edit({ parts: v.parts.map((x, j) => (j === i ? { ...x, ...p } : x)) });
  const parts = v.parts.length ? v.parts : [{ text: "" }];

  const act = async (label: string, fn: () => Promise<VariantView | void>, after?: () => void) => {
    if (!(await flush())) {
      return;
    }
    setBusy(true);
    try {
      const next = await fn();
      if (next) {
        setV(next);
      }
      if (label) {
        toast.toast({ text: label, tone: "success" });
      }
      after?.();
    } catch (e) {
      if (errorStatus(e) === 409) {
        toast.toast({ text: "The text changed since you opened it: it is reloaded, read it again and approve.", tone: "error" });
        onReload();
      } else {
        toast.toast({ text: errorText(e), tone: "error" });
      }
    } finally {
      setBusy(false);
    }
  };

  const approve = () => act("Approved. It goes out at its time.", () => contentApi.approve(v.id, v.hash ?? ""));
  const writePosts = async () => {
    if (!v.article_id) {
      return;
    }
    try {
      const r = await contentApi.write(v.article_id, siblings.map((x) => x.id));
      toast.toast(r.hook ? { text: "Sent to Claude: the posts come back as edits you can review.", tone: "success" } : { text: "The Claude task queue is not connected yet, so nobody received the task. Write the posts here for now.", tone: "info" });
    } catch (e) {
      toast.toast({ text: `The task was not created: ${errorText(e)}`, tone: "error" });
    }
  };

  const day = v.scheduled_at ? localDay(v.scheduled_at) : null;
  const time = v.scheduled_at ? localTime(v.scheduled_at) : "09:00";
  const tl = titleLimit(v.destination);
  const showTitle = !!dest?.long || tl !== null;
  const acctOptions = accounts.filter((a) => a.destination === v.destination).map((a) => ({ value: a.id, label: `${a.name}${a.state_now !== "ok" ? ` (${a.state_now})` : ""}` }));
  const crops = cropsFor(v.destination);
  const isK8s = v.destination === "k8s_blog";

  return (
    <div className="cp-cols">
      <section className="cp-col cp-original" aria-label="Original">
        <h2 className="cp-h2">Original</h2>
        {v.article_id ? (
          <>
            <pre className="cp-original-text">{v.original || "The article's text was not attached to this post."}</pre>
          </>
        ) : (
          <textarea
            className="ui-input crm-textarea cp-text"
            rows={14}
            aria-label="Original text"
            readOnly={readOnly}
            value={v.original ?? ""}
            onChange={(e) => edit({ original: e.target.value })}
            placeholder="The text the versions start from."
          />
        )}
        {canWrite && v.original && !readOnly && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => (v.edited ? setConfirm("reset") : void act("Rewritten from the original.", () => contentApi.reset(v.id)))}>
            <Icon name="undo" size={14} /> Reset from the original
          </button>
        )}
        {canWrite && v.article_id && (
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void writePosts()}>
            <Icon name="sparkle" size={14} /> Write the posts
          </button>
        )}
      </section>

      <section className="cp-col cp-edit" aria-label={`${DEST_SHORT[v.destination]} version`}>
        <div className="cp-edit-head">
          <h2 className="cp-h2">{dest?.label ?? v.destination}</h2>
          <Badge tone={STATUS_TONE[v.status]}>{STATUS_LABEL[v.status]}</Badge>
          <span className={`cp-save ui-faint${save === "error" ? " ui-danger-text" : ""}`} role="status" aria-live="polite">
            {save === "saving" ? "Saving…" : save === "dirty" ? "Editing" : save === "error" ? `Not saved: ${saveError}` : "Saved"}
          </span>
        </div>
        {v.stale && (
          <div className="cp-banner" role="status">
            The article changed since this was written.
            {canWrite && !readOnly && (
              <button type="button" className="ui-btn ui-btn-small" onClick={() => setConfirm("reset")}>
                Rewrite from the article
              </button>
            )}
          </div>
        )}
        {droppedApproval && !approved && (
          <div className="cp-banner" role="status">
            The approval was dropped because the text changed. Approve it again when it is ready.
          </div>
        )}
        {v.status === "failed" && v.result?.error && (
          <div className="cp-banner cp-banner-danger" role="alert">
            The last attempt failed: {v.result.error}
          </div>
        )}
        {v.result?.url && (
          <p>
            Published:{" "}
            <a className="ui-link" href={v.result.url} target="_blank" rel="noreferrer">
              {v.result.url}
            </a>
          </p>
        )}

        <div className="cp-fields">
          <div className="crm-field">
            <span className="crm-label">Account</span>
            {acctOptions.length ? (
              <Select label="Account" value={v.account_id ?? null} options={acctOptions} disabled={readOnly} onChange={(x) => edit({ account_id: x ?? "" })} />
            ) : (
              <span className="ui-faint">
                No {dest?.label ?? "account"} is connected. <a href={contentHref("channels")}>Connect one in Channels</a>.
              </span>
            )}
          </div>
          {showTitle && (
            <label className="crm-field">
              <span className="crm-label">
                Title {tl !== null && <span className={`ui-tnum ${(v.title ?? "").length > tl ? "ui-danger-text" : "ui-faint"}`}>{(v.title ?? "").length}/{tl}</span>}
              </span>
              <input className="ui-input" value={v.title ?? ""} readOnly={readOnly} onChange={(e) => edit({ title: e.target.value })} />
            </label>
          )}
          {(dest?.fields ?? []).filter((f) => !(isK8s && K8S_PANEL_FIELDS.has(f.key))).map((f) => (
            <div key={f.key} className="crm-field">
              <span className="crm-label">{f.label}</span>
              {f.options ? (
                <Select label={f.label} value={v.fields?.[f.key] || f.options[0]} options={f.options.map((o) => ({ value: o, label: o.replace(/_/g, " ") }))} disabled={readOnly} onChange={(x) => edit({ fields: { ...(v.fields ?? {}), [f.key]: x ?? "" } })} />
              ) : (
                <input className="ui-input" aria-label={f.label} value={v.fields?.[f.key] ?? ""} readOnly={readOnly} placeholder={f.help} onChange={(e) => edit({ fields: { ...(v.fields ?? {}), [f.key]: e.target.value } })} />
              )}
              {f.help && f.options && <span className="ui-faint cp-help">{f.help}</span>}
            </div>
          ))}
        </div>

        <div className="cp-parts" aria-label="Text">
          {dest?.thread && !readOnly && (
            <div className="cp-thread-tools">
              <button
                type="button"
                className="ui-btn ui-btn-small"
                onClick={() => {
                  const ps = splitParagraphs(parts.map((p) => p.text).join("\n\n"));
                  edit({ parts: ps.map((t, i) => ({ text: t, media: i === 0 ? parts.flatMap((p) => p.media ?? []) : undefined })) });
                }}
              >
                <Icon name="split" size={14} /> Split by paragraph
              </button>
              <button type="button" className="ui-btn ui-btn-small" onClick={() => edit({ parts: [...parts, { text: "" }] })}>
                <Icon name="plus" size={14} /> Add a post
              </button>
            </div>
          )}
          {parts.map((p, i) => (
            <PartEditor
              key={i}
              index={i}
              count={parts.length}
              part={p}
              dest={dest}
              destination={v.destination}
              account={account}
              fields={v.fields}
              crops={crops}
              readOnly={readOnly}
              onChange={(x) => setPart(i, x)}
              onSplit={(at) => {
                const [a, b] = splitAt(p.text, at);
                const next = [...parts];
                next.splice(i, 1, { ...p, text: a }, { text: b });
                edit({ parts: next });
              }}
              onMerge={() => {
                const next = [...parts];
                const n = next[i + 1];
                next.splice(i, 2, { ...p, text: `${p.text}\n\n${n.text}`.trim(), media: [...(p.media ?? []), ...(n.media ?? [])] });
                edit({ parts: next });
              }}
              onMove={(d) => {
                const next = [...parts];
                const [x] = next.splice(i, 1);
                next.splice(i + d, 0, x);
                edit({ parts: next });
              }}
              onRemove={() => edit({ parts: parts.filter((_, j) => j !== i) })}
              checks={checks.filter((c) => c.part === i + 1)}
            />
          ))}
        </div>

        {dest?.first_comment && (
          <label className="crm-field">
            <span className="crm-label">First comment</span>
            <textarea className="ui-input crm-textarea" rows={2} readOnly={readOnly} value={v.first_comment ?? ""} onChange={(e) => edit({ first_comment: e.target.value })} placeholder="Posted right after the post: the link usually goes here." />
          </label>
        )}

        <div className="crm-field cp-when">
          <span className="crm-label">When</span>
          <div className="ui-seg crm-seg" role="group" aria-label="When to publish">
            <button type="button" aria-pressed={!v.scheduled_at} className={!v.scheduled_at ? "ui-pill-on" : ""} disabled={readOnly} onClick={() => edit({ scheduled_at: "" })}>
              When approved
            </button>
            <button
              type="button"
              aria-pressed={!!v.scheduled_at}
              className={v.scheduled_at ? "ui-pill-on" : ""}
              disabled={readOnly}
              onClick={() => !v.scheduled_at && edit({ scheduled_at: rescheduleTo(`slot:${today}:${nextHour()}`, undefined) ?? "" })}
            >
              At a time
            </button>
          </div>
          {v.scheduled_at && (
            <span className="cp-when-pick">
              <DatePicker label="Day" value={day} today={today} disabled={readOnly} onChange={(d) => d && edit({ scheduled_at: rescheduleTo(`slot:${d}:${time}`, undefined) ?? v.scheduled_at })} />
              <input
                className="ui-input ui-input-small"
                type="time"
                aria-label="Time"
                value={time}
                readOnly={readOnly}
                onChange={(e) => day && /^\d{2}:\d{2}$/.test(e.target.value) && edit({ scheduled_at: rescheduleTo(`slot:${day}:${e.target.value}`, undefined) ?? v.scheduled_at })}
              />
            </span>
          )}
        </div>

        {v.destination === "x" && (
          <p className="cp-cost">
            X charges <span className="ui-strong ui-tnum">{usd(xCost(v))}</span> for this thread. A post with a link costs $0.200, a post without one $0.015.
          </p>
        )}

        <Checks checks={checks} />

        {canWrite && (
          <div className="crm-form-actions cp-actions">
            {!readOnly && !approved && v.status !== "handed_off" && (
              <button type="button" className="ui-btn ui-btn-primary" disabled={busy || save === "saving" || errors.length > 0} onClick={() => void approve()} title={errors.length ? "Fix the problems above first" : "Approve this exact text"}>
                <Icon name="check" size={14} /> Approve
              </button>
            )}
            {approved && (
              <button type="button" className="ui-btn" disabled={busy} onClick={() => void act("The approval is withdrawn.", () => contentApi.unapprove(v.id))}>
                Withdraw the approval
              </button>
            )}
            {v.status === "draft" && !readOnly && (
              <button type="button" className="ui-btn" disabled={busy} onClick={() => void act("Marked as ready for approval.", () => contentApi.submit(v.id))}>
                Ready for approval
              </button>
            )}
            {v.status === "failed" && (
              <button type="button" className="ui-btn" disabled={busy} onClick={() => void act("It will be tried again.", () => contentApi.retry(v.id))}>
                Retry
              </button>
            )}
            {dest?.connector === "git" && !isK8s && !readOnly && (
              <button type="button" className="ui-btn" disabled={busy} onClick={() => void act("The branch is pushed for a preview.", () => contentApi.prepare(v.id))}>
                <Icon name="branch" size={14} /> Push the branch for a preview
              </button>
            )}
            {v.result?.handoff && (
              <a className="ui-btn" href={v.result.handoff} target="_blank" rel="noreferrer">
                <Icon name="external" size={14} /> {dest?.connector === "git" ? "Open the pull request" : "Open where you finish"}
              </a>
            )}
            <span className="ui-toolbar-gap" />
            {!readOnly && (
              <button type="button" className="ui-btn ui-btn-ghost cp-danger" disabled={busy} onClick={() => setConfirm("delete")}>
                <Icon name="trash" size={14} /> Delete
              </button>
            )}
          </div>
        )}
      </section>

      {isK8s ? (
        <section className="cp-col cp-preview" aria-label="Kubernetes blog">
          <K8sSection
            variant={v}
            readOnly={readOnly}
            onFields={(patch) => edit({ fields: { ...(v.fields ?? {}), ...patch } })}
          />
        </section>
      ) : (
        <section className="cp-col cp-preview" aria-label="Preview">
          <h2 className="cp-h2">Preview</h2>
          <Preview variant={v} account={account} video={video} />
        </section>
      )}

      <Confirm
        open={confirm === "reset"}
        title="Rewrite from the original"
        text="The version will be rewritten from the original text, and your edits to it will be lost."
        confirm="Rewrite"
        onClose={() => setConfirm(null)}
        onConfirm={() => void act("Rewritten from the original.", () => contentApi.reset(v.id))}
      />
      <Confirm
        open={confirm === "delete"}
        title="Delete this post"
        text={`The ${dest?.label ?? ""} version will be deleted. The other versions stay.`}
        confirm="Delete"
        danger
        onClose={() => setConfirm(null)}
        onConfirm={() =>
          void act(
            "The post is deleted.",
            () => contentApi.deleteVariant(v.id),
            () => navigate(contentHref("posts", siblings.find((s) => s.id !== v.id)?.id)),
          )
        }
      />
    </div>
  );
}

// The fields the Kubernetes blog panel edits itself.
const K8S_PANEL_FIELDS = new Set(["commit_message", "pr_title", "pr_body", "pitch_url"]);

/** K8sSection: the Kubernetes blog panel of a k8s_blog variant, built by
 *  the server from the saved text, so it shows the checks the publish
 *  runs. It reloads after each save. */
function K8sSection({ variant, readOnly, onFields }: { variant: VariantView; readOnly: boolean; onFields: (patch: Record<string, string>) => void }) {
  const pv = useLoad(() => contentApi.k8sPreview(variant.id), [variant.id, variant.hash]);
  const f = variant.fields ?? {};
  if (pv.error) {
    return <ErrorState text={`The Kubernetes blog panel could not be built. ${pv.error}`} onRetry={pv.reload} />;
  }
  if (!pv.data) {
    return <Skeleton shape="text" />;
  }
  const hold = pv.data.hold;
  // The panel shows the generated PR text until the owner edits it; what
  // he typed is kept in the variant's fields.
  const preview = {
    ...pv.data.preview,
    commit_message: f.commit_message ?? "",
    pr_title: f.pr_title || pv.data.preview.pr_title,
    pr_body: f.pr_body || pv.data.preview.pr_body,
  };
  return (
    <>
      {hold.pending && !hold.published_url && (
        <div className="cp-banner" role="status">
          The article's other full-text posts wait until the Kubernetes blog publishes it{hold.pr ? <>: <a className="ui-link" href={hold.pr} target="_blank" rel="noreferrer">the pull request</a></> : null}.
        </div>
      )}
      {hold.published_url && (
        <p>
          The Kubernetes blog published it at{" "}
          <a className="ui-link" href={hold.published_url} target="_blank" rel="noreferrer">
            {hold.published_url}
          </a>
          ; the other posts link to it as the original.
        </p>
      )}
      <K8sBlogPanel
        preview={preview}
        commitMessage={f.commit_message ?? ""}
        onCommitMessageChange={(m) => !readOnly && onFields({ commit_message: m })}
        onPRChange={readOnly ? undefined : (title, body) => onFields({ pr_title: title, pr_body: body })}
        pitchThreadURL={f.pitch_url ?? ""}
        onPitchURLChange={readOnly ? undefined : (u) => onFields({ pitch_url: u })}
      />
    </>
  );
}

function nextHour(): string {
  const d = new Date();
  return `${String((d.getHours() + 1) % 24).padStart(2, "0")}:00`;
}

export function Checks({ checks }: { checks: Check[] }) {
  if (checks.length === 0) {
    return <p className="cp-checks-ok ui-faint">No problems found for this destination.</p>;
  }
  const sorted = [...checks].sort((a, b) => (a.level === b.level ? (a.part ?? 0) - (b.part ?? 0) : a.level === "error" ? -1 : 1));
  return (
    <ul className="cp-checks" aria-label="Problems">
      {sorted.map((c, i) => (
        <li key={`${c.code}-${c.part ?? 0}-${i}`} className={c.level === "error" ? "ui-danger-text" : "ui-warning-text"}>
          <Icon name={c.level === "error" ? "alert" : "info"} size={14} /> {c.part ? <span className="ui-faint">Post {c.part}: </span> : null}
          {c.message}
        </li>
      ))}
    </ul>
  );
}

interface PartEditorProps {
  index: number;
  count: number;
  part: Part;
  dest?: DestInfo;
  destination: Destination;
  account?: AccountView;
  fields?: Record<string, string>;
  crops: ReturnType<typeof cropsFor>;
  readOnly: boolean;
  checks: Check[];
  onChange: (p: Partial<Part>) => void;
  onSplit: (at: number) => void;
  onMerge: () => void;
  onMove: (d: -1 | 1) => void;
  onRemove: () => void;
}

function PartEditor({ index, count, part, dest, destination, account, fields, crops, readOnly, checks, onChange, onSplit, onMerge, onMove, onRemove }: PartEditorProps) {
  const ta = useRef<HTMLTextAreaElement>(null);
  const c = countPart(destination, part.text, account, fields);
  const thread = !!dest?.thread;
  const setMedia = (ms: Media[]) => onChange({ media: ms });
  return (
    <div className="cp-part">
      <div className="cp-part-head">
        {thread && <span className="ui-faint ui-tnum">Post {index + 1}</span>}
        {c && (
          <span className={`cp-count ui-tnum${c.n > c.limit ? " ui-danger-text" : ""}`} title={c.unit} aria-label={`${c.n} of ${c.limit} ${c.unit}`}>
            {c.n}/{c.limit}
          </span>
        )}
        <span className="ui-toolbar-gap" />
        {thread && !readOnly && (
          <>
            <button type="button" className="ui-icon-btn" aria-label={`Split post ${index + 1} at the cursor`} title="Split at the cursor" onClick={() => onSplit(ta.current?.selectionStart ?? part.text.length)}>
              <Icon name="split" size={14} />
            </button>
            {index < count - 1 && (
              <button type="button" className="ui-icon-btn" aria-label={`Join post ${index + 1} with the next`} title="Join with the next" onClick={onMerge}>
                <Icon name="minus" size={14} />
              </button>
            )}
            {index > 0 && (
              <button type="button" className="ui-icon-btn" aria-label={`Move post ${index + 1} up`} onClick={() => onMove(-1)}>
                <Icon name="arrow-up" size={14} />
              </button>
            )}
            {index < count - 1 && (
              <button type="button" className="ui-icon-btn" aria-label={`Move post ${index + 1} down`} onClick={() => onMove(1)}>
                <Icon name="arrow-down" size={14} />
              </button>
            )}
            {count > 1 && (
              <button type="button" className="ui-icon-btn" aria-label={`Remove post ${index + 1}`} onClick={onRemove}>
                <Icon name="trash" size={14} />
              </button>
            )}
          </>
        )}
      </div>
      <textarea
        ref={ta}
        className="ui-input crm-textarea cp-text"
        rows={dest?.long ? 18 : 5}
        aria-label={thread ? `Post ${index + 1}` : "Text"}
        readOnly={readOnly}
        value={part.text}
        onChange={(e) => onChange({ text: e.target.value })}
      />
      {checks.length > 0 && <Checks checks={checks} />}
      <div className="cp-media">
        {(part.media ?? []).map((m, j) => (
          <div key={`${m.sha}-${j}`} className="cp-media-item">
            <div className="cp-media-row">
              <span className="ui-ellipsis">{m.name ?? m.type}</span>
              {!readOnly && (
                <button type="button" className="ui-icon-btn" aria-label={`Remove ${m.name ?? "the file"}`} onClick={() => setMedia((part.media ?? []).filter((_, k) => k !== j))}>
                  <Icon name="x" size={14} />
                </button>
              )}
            </div>
            <label className="cp-alt">
              <span className="crm-label">Alt text{m.type.startsWith("image/") && <span className="ui-required"> *</span>}</span>
              <input
                className={`ui-input ui-input-small${m.type.startsWith("image/") && !m.alt?.trim() ? " cp-missing" : ""}`}
                value={m.alt ?? ""}
                readOnly={readOnly}
                required={m.type.startsWith("image/")}
                placeholder="What the image shows, for people who cannot see it"
                onChange={(e) => setMedia((part.media ?? []).map((x, k) => (k === j ? { ...x, alt: e.target.value } : x)))}
              />
            </label>
            {m.type.startsWith("image/") && crops.length > 0 && (
              <div className="cp-crops">
                {crops.map((cr) => (
                  <CropPreview key={cr.label} media={m} crop={cr} />
                ))}
              </div>
            )}
          </div>
        ))}
        {!readOnly && (
          <Uploader
            label={dest?.long ? "Add an image" : "Add media"}
            accept={destination === "habr" ? "image/png,image/gif" : "image/*,video/*,application/pdf"}
            multiple
            onDone={(m) => setMedia([...(part.media ?? []), m])}
          />
        )}
      </div>
    </div>
  );
}
