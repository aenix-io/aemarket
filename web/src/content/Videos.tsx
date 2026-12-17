// The Videos tab (docs/design/content.md, "Video"): the uploads, a new
// video sent to the blob store in resumable chunks, its YouTube metadata,
// chapters, captions and thumbnail, and "Publish to YouTube", which makes
// the video's YouTube post and opens it in the composer.

import { useEffect, useRef, useState } from "react";

import { useSales } from "../context";
import { contentHref } from "../routes";
import { Badge, EmptyState, ErrorState, Icon, Select, Skeleton, useToast } from "../ui";
import { contentApi, mediaUrl, uploadFile } from "./api";
import { errorText, useAccounts, useLoad } from "./hooks";
import { chapterProblems, fromLocalInput, parseTags, tagsLength, toLocalInput, YT_CATEGORIES } from "./logic";
import { Confirm, Uploader } from "./parts";
import type { ContentScreenProps } from "./screens";
import type { Caption, Chapter, Video } from "./types";
import { formatDateTime } from "../ui/format";

export default function VideosScreen({ id }: ContentScreenProps) {
  if (id === "new") {
    return <NewVideo />;
  }
  if (id) {
    return <VideoEditor id={id} />;
  }
  return <VideoList />;
}

/** videoState: what the list says of a video. Pure. */
export function videoState(v: Pick<Video, "result">): { label: string; tone: "neutral" | "accent" | "success" | "danger" } {
  const p = v.result?.processing;
  if (p === "failed" || p === "terminated") {
    return { label: "Failed on YouTube", tone: "danger" };
  }
  if (v.result?.video_id && p && p !== "succeeded") {
    return { label: "Processing on YouTube", tone: "accent" };
  }
  if (v.result?.video_id) {
    return { label: "Published", tone: "success" };
  }
  return { label: "Uploaded", tone: "neutral" };
}

function VideoList() {
  const { navigate, canWrite } = useSales();
  const videos = useLoad(() => contentApi.videos(), []);
  if (videos.error) {
    return <ErrorState text={`The videos could not be loaded. ${videos.error}`} onRetry={videos.reload} />;
  }
  if (!videos.data) {
    return <Skeleton shape="row" />;
  }
  return (
    <div className="sales-page cp-page" data-fb="content.videos">
      <div className="crm-toolbar">
        <span className="ui-toolbar-gap" />
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-primary" onClick={() => navigate(contentHref("videos", "new"))}>
            <Icon name="plus" size={14} /> New video
          </button>
        )}
      </div>
      {videos.data.length === 0 ? (
        <EmptyState icon="play" text="No videos yet. Upload one to prepare its YouTube page and announce it in the networks." primary={canWrite ? { label: "New video", run: () => navigate(contentHref("videos", "new")) } : undefined} />
      ) : (
        <ul className="cp-rows">
          {[...videos.data]
            .sort((a, b) => b.created_at.localeCompare(a.created_at))
            .map((v) => {
              const st = videoState(v);
              return (
                <li key={v.id} className="cp-row">
                  <a className="cp-row-main cp-video-row" href={contentHref("videos", v.id)} onClick={(e) => (e.preventDefault(), navigate(contentHref("videos", v.id)))}>
                    {v.thumbnail ? <img className="cp-thumb" src={mediaUrl(v.thumbnail.sha)} alt="" /> : <span className="cp-thumb cp-thumb-empty"><Icon name="play" size={16} /></span>}
                    <span className="cp-row-text ui-ellipsis">{v.title || v.file.name || "Untitled video"}</span>
                    <span className="ui-faint ui-tnum">{formatDateTime(v.created_at)}</span>
                    <Badge tone={st.tone}>{st.label}</Badge>
                  </a>
                  {v.result?.url && (
                    <div className="cp-row-extra">
                      <a className="ui-link" href={v.result.url} target="_blank" rel="noreferrer">
                        {v.result.url}
                      </a>
                    </div>
                  )}
                </li>
              );
            })}
        </ul>
      )}
    </div>
  );
}

/** uploadKey: where a file's unfinished upload id is kept between reloads. */
export function uploadKey(f: { name: string; size: number; lastModified?: number }): string {
  return `aemarket.upload:${f.name}:${f.size}:${f.lastModified ?? 0}`;
}

function NewVideo() {
  const { navigate, canWrite } = useSales();
  const [file, setFile] = useState<File | null>(null);
  const [sent, setSent] = useState(0);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const abort = useRef<AbortController | null>(null);
  useEffect(() => () => abort.current?.abort(), []);
  if (!canWrite) {
    return <EmptyState icon="lock" text="This account can read the videos but not add them." />;
  }
  const start = async (f: File) => {
    setError(null);
    setRunning(true);
    const ctl = new AbortController();
    abort.current = ctl;
    const key = uploadKey(f);
    try {
      const m = await uploadFile(f, {
        resumeId: sessionStorage.getItem(key) ?? undefined,
        onStart: (id) => sessionStorage.setItem(key, id),
        onProgress: (n) => setSent(n),
        signal: ctl.signal,
      });
      sessionStorage.removeItem(key);
      const v = await contentApi.createVideo({ file: { ...m, name: m.name || f.name, type: m.type || f.type }, title: f.name.replace(/\.[^.]+$/, "").slice(0, 100), privacy: "private" });
      navigate(contentHref("videos", v.id));
    } catch (e) {
      if (!(e instanceof DOMException && e.name === "AbortError")) {
        setError(`The upload stopped: ${errorText(e)}. Press Resume to go on from where it stopped.`);
      }
    } finally {
      setRunning(false);
    }
  };
  const pct = file ? Math.round((sent / (file.size || 1)) * 100) : 0;
  return (
    <div className="sales-page cp-page cp-new" data-fb="content.videos.new">
      <a className="ui-link cp-back" href={contentHref("videos")}>
        <Icon name="arrow-left" size={14} /> Videos
      </a>
      <h1 className="cp-h1">New video</h1>
      <label className="crm-field">
        <span className="crm-label">Video file</span>
        <input
          type="file"
          accept="video/*"
          disabled={running}
          onChange={(e) => {
            const f = e.target.files?.[0] ?? null;
            setFile(f);
            setSent(0);
            if (f) {
              void start(f);
            }
          }}
        />
      </label>
      {file && (
        <div className="cp-upload" role="status">
          <progress max={file.size || 1} value={sent} aria-label="Upload progress" />
          <span className="ui-tnum">
            {pct}% of {(file.size / 1048576).toFixed(1)} MB
          </span>
          {running ? (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => abort.current?.abort()}>
              <Icon name="pause" size={14} /> Pause
            </button>
          ) : (
            pct < 100 && (
              <button type="button" className="ui-btn ui-btn-small" onClick={() => void start(file)}>
                <Icon name="play" size={14} /> Resume
              </button>
            )
          )}
        </div>
      )}
      {error && (
        <p className="ui-danger-text" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

function VideoEditor({ id }: { id: string }) {
  const { navigate, canWrite } = useSales();
  const toast = useToast();
  const loaded = useLoad(() => contentApi.video(id), [id]);
  const accounts = useAccounts();
  const [v, setV] = useState<Video | null>(null);
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [account, setAccount] = useState<string | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [tagLine, setTagLine] = useState("");
  useEffect(() => {
    if (loaded.data) {
      setV(loaded.data);
      setTagLine((loaded.data.tags ?? []).join(", "));
      setDirty(false);
    }
  }, [loaded.data]);
  if (loaded.error) {
    return <ErrorState text={`The video could not be loaded. ${loaded.error}`} onRetry={loaded.reload} />;
  }
  if (!v) {
    return <Skeleton shape="text" />;
  }
  const ro = !canWrite;
  const set = (patch: Partial<Video>) => {
    setV({ ...v, ...patch });
    setDirty(true);
  };
  const chapters = v.chapters ?? [];
  const problems = chapterProblems(chapters, v.file.duration);
  const tags = parseTags(tagLine);
  const tagLen = tagsLength(tags);
  const yt = (accounts.data ?? []).filter((a) => a.destination === "youtube");
  const save = async () => {
    setBusy(true);
    try {
      const next = await contentApi.patchVideo(v.id, { ...v, tags });
      setV(next);
      setDirty(false);
      toast.toast({ text: "Saved.", tone: "success" });
      return true;
    } catch (e) {
      toast.toast({ text: `Not saved: ${errorText(e)}`, tone: "error" });
      return false;
    } finally {
      setBusy(false);
    }
  };
  const publish = async () => {
    if (!account || (dirty && !(await save()))) {
      return;
    }
    setBusy(true);
    try {
      const pv = await contentApi.publishVideo(v.id, account, v.publish_at || undefined);
      navigate(contentHref("posts", pv.id));
    } catch (e) {
      toast.toast({ text: errorText(e), tone: "error" });
      setBusy(false);
    }
  };
  const setChapter = (i: number, c: Partial<Chapter>) => set({ chapters: chapters.map((x, j) => (j === i ? { ...x, ...c } : x)) });
  return (
    <div className="sales-page cp-page cp-video" data-fb="content.video">
      <a className="ui-link cp-back" href={contentHref("videos")}>
        <Icon name="arrow-left" size={14} /> Videos
      </a>
      <div className="cp-video-cols">
        <div className="cp-col">
          <label className="crm-field">
            <span className="crm-label">
              Title <span className={`ui-tnum ${v.title.length > 100 ? "ui-danger-text" : "ui-faint"}`}>{v.title.length}/100</span>
            </span>
            <input className="ui-input" value={v.title} readOnly={ro} onChange={(e) => set({ title: e.target.value })} />
          </label>
          <label className="crm-field">
            <span className="crm-label">
              Description <span className={`ui-tnum ${(v.description ?? "").length > 5000 ? "ui-danger-text" : "ui-faint"}`}>{(v.description ?? "").length}/5000</span>
            </span>
            <textarea className="ui-input crm-textarea" rows={8} value={v.description ?? ""} readOnly={ro} onChange={(e) => set({ description: e.target.value })} />
          </label>
          {/[<>]/.test(v.title + (v.description ?? "")) && <p className="ui-danger-text">YouTube does not take the characters &lt; and &gt; in the title or the description.</p>}
          <label className="crm-field">
            <span className="crm-label">
              Tags <span className={`ui-tnum ${tagLen > 500 ? "ui-danger-text" : "ui-faint"}`}>{tagLen}/500</span>
            </span>
            <input
              className="ui-input"
              value={tagLine}
              readOnly={ro}
              placeholder="kubernetes, cozystack, platform engineering"
              onChange={(e) => {
                setTagLine(e.target.value);
                setDirty(true);
              }}
            />
          </label>

          <fieldset className="cp-fieldset">
            <legend className="cp-h3">Chapters</legend>
            {chapters.map((c, i) => (
              <div key={i} className="cp-chapter">
                <input className="ui-input ui-input-small cp-chapter-at ui-tnum" aria-label={`Chapter ${i + 1} start`} placeholder="00:00" value={c.at} readOnly={ro} onChange={(e) => setChapter(i, { at: e.target.value })} />
                <input className="ui-input ui-input-small" aria-label={`Chapter ${i + 1} title`} placeholder="Title" value={c.title} readOnly={ro} onChange={(e) => setChapter(i, { title: e.target.value })} />
                {!ro && (
                  <button type="button" className="ui-icon-btn" aria-label={`Remove chapter ${i + 1}`} onClick={() => set({ chapters: chapters.filter((_, j) => j !== i) })}>
                    <Icon name="x" size={14} />
                  </button>
                )}
              </div>
            ))}
            {!ro && (
              <button type="button" className="ui-btn ui-btn-small" onClick={() => set({ chapters: [...chapters, { at: chapters.length ? "" : "00:00", title: "" }] })}>
                <Icon name="plus" size={14} /> Add a chapter
              </button>
            )}
            {problems.length > 0 && (
              <ul className="cp-checks">
                {problems.map((p) => (
                  <li key={p} className="ui-warning-text">
                    {p}
                  </li>
                ))}
              </ul>
            )}
          </fieldset>

          <fieldset className="cp-fieldset">
            <legend className="cp-h3">Captions</legend>
            {(v.captions ?? []).map((c, i) => (
              <div key={c.sha} className="cp-chapter">
                <input className="ui-input ui-input-small cp-chapter-at" aria-label="Caption language" placeholder="en" value={c.lang} readOnly={ro} onChange={(e) => set({ captions: (v.captions ?? []).map((x, j) => (j === i ? { ...x, lang: e.target.value } : x)) })} />
                <span className="ui-ellipsis">{c.name ?? c.sha.slice(0, 12)}</span>
                {!ro && (
                  <button type="button" className="ui-icon-btn" aria-label={`Remove the ${c.lang} captions`} onClick={() => set({ captions: (v.captions ?? []).filter((_, j) => j !== i) })}>
                    <Icon name="x" size={14} />
                  </button>
                )}
              </div>
            ))}
            {!ro && (
              <Uploader
                label="Add a caption file (SRT or VTT)"
                accept=".srt,.vtt,text/vtt,application/x-subrip"
                onDone={(m) => {
                  const name = m.name ?? "";
                  const type = name.endsWith(".vtt") ? "text/vtt" : "application/x-subrip";
                  const lang = /[._-]([a-z]{2})(?:[._-][A-Z]{2})?\.(srt|vtt)$/.exec(name)?.[1] ?? v.lang ?? "en";
                  const c: Caption = { lang, name, sha: m.sha, type };
                  set({ captions: [...(v.captions ?? []), c] });
                }}
              />
            )}
          </fieldset>
        </div>

        <div className="cp-col">
          <div className="crm-field">
            <span className="crm-label">Thumbnail</span>
            {v.thumbnail && <img className="cp-thumb-big" src={mediaUrl(v.thumbnail.sha)} alt="Thumbnail" />}
            {!ro && <Uploader label={v.thumbnail ? "Replace the thumbnail" : "Upload a thumbnail"} accept="image/png,image/jpeg" onDone={(m) => set({ thumbnail: m })} />}
          </div>
          <div className="crm-field">
            <span className="crm-label">Category</span>
            <Select label="Category" value={v.category || "28"} options={YT_CATEGORIES.map((c) => ({ value: c.value, label: c.label }))} disabled={ro} onChange={(x) => set({ category: x ?? "" })} />
          </div>
          <label className="crm-field">
            <span className="crm-label">Language</span>
            <input className="ui-input ui-input-small" value={v.lang ?? ""} placeholder="en" readOnly={ro} onChange={(e) => set({ lang: e.target.value })} />
          </label>
          <div className="crm-field">
            <span className="crm-label">Privacy</span>
            <Select
              label="Privacy"
              value={v.privacy || "private"}
              options={[
                { value: "public", label: "Public" },
                { value: "unlisted", label: "Unlisted" },
                { value: "private", label: "Private" },
              ]}
              disabled={ro}
              onChange={(x) => set({ privacy: x ?? "private", publish_at: x === "private" ? v.publish_at : "" })}
            />
          </div>
          {(v.privacy || "private") === "private" && (
            <label className="crm-field">
              <span className="crm-label">Make public at</span>
              <input className="ui-input ui-input-small" type="datetime-local" value={toLocalInput(v.publish_at)} readOnly={ro} onChange={(e) => set({ publish_at: fromLocalInput(e.target.value) })} />
            </label>
          )}
          <label className="ui-form-check">
            <input type="checkbox" checked={v.for_kids} disabled={ro} onChange={(e) => set({ for_kids: e.target.checked })} /> Made for kids
          </label>
          <label className="ui-form-check">
            <input type="checkbox" checked={v.synthetic} disabled={ro} onChange={(e) => set({ synthetic: e.target.checked })} /> Contains realistic altered or synthetic media
          </label>
          <label className="ui-form-check">
            <input type="checkbox" checked={v.shorts} disabled={ro} onChange={(e) => set({ shorts: e.target.checked })} /> Shorts (vertical or square, up to three minutes)
          </label>
          <label className="crm-field">
            <span className="crm-label">Playlist id</span>
            <input className="ui-input ui-input-small" value={v.playlist ?? ""} readOnly={ro} onChange={(e) => set({ playlist: e.target.value })} />
          </label>

          {canWrite && (
            <div className="crm-form-actions">
              <button type="button" className="ui-btn" disabled={busy || !dirty} onClick={() => void save()}>
                {dirty ? "Save" : "Saved"}
              </button>
              <button type="button" className="ui-btn ui-btn-ghost cp-danger" onClick={() => setConfirm(true)}>
                <Icon name="trash" size={14} /> Delete
              </button>
            </div>
          )}
          {canWrite && (
            <div className="cp-fieldset">
              <h3 className="cp-h3">Publish to YouTube</h3>
              {yt.length ? (
                <>
                  <Select label="YouTube channel" placeholder="Choose the channel" value={account} options={yt.map((a) => ({ value: a.id, label: a.name }))} onChange={setAccount} />
                  <button type="button" className="ui-btn ui-btn-primary" disabled={busy || !account} onClick={() => void publish()}>
                    Prepare the YouTube post
                  </button>
                </>
              ) : (
                <p className="ui-faint">
                  No YouTube channel is connected. <a href={contentHref("channels")}>Connect it in Channels</a>.
                </p>
              )}
            </div>
          )}
        </div>
      </div>
      <Confirm
        open={confirm}
        title="Delete this video"
        text="The video and its metadata are deleted from aemarket. A video already on YouTube stays there."
        confirm="Delete"
        danger
        onClose={() => setConfirm(false)}
        onConfirm={() =>
          void contentApi.deleteVideo(v.id).then(
            () => navigate(contentHref("videos")),
            (e) => toast.toast({ text: errorText(e), tone: "error" }),
          )
        }
      />
    </div>
  );
}
