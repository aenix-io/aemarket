// The pieces an assistant prepares the owner's day with: the inline form of
// the post to comment on, and the Ready mark of a row of today's Actions.

import { useState, type FormEvent } from "react";

import { salesApi } from "./api";
import { AsyncButton } from "./components";
import { useSales } from "./context";
import { POST_ABOUT_MAX, postProblem } from "./prep";
import type { PostPick, Prep, PrepItem } from "./types";

/** PostEditor: the post of a person to comment on next — its address and one line about it. */
export function PostEditor({ personId, post, onDone }: { personId: string; post?: PostPick; onDone: () => void }) {
  const { run } = useSales();
  const [url, setUrl] = useState(post?.url ?? "");
  const [about, setAbout] = useState(post?.about ?? "");
  const [problem, setProblem] = useState("");
  const save = async () => {
    const why = postProblem(url, about);
    setProblem(why);
    if (why) {
      return;
    }
    if ((await run(() => salesApi.setPost(personId, { url: url.trim(), about: about.trim() || undefined }))).ok) {
      onDone();
    }
  };
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    void save();
  };
  return (
    <form className="sales-post-form" onSubmit={onSubmit} aria-label="The post to comment on">
      <input type="url" required placeholder="https://www.linkedin.com/posts/…" aria-label="The post's address" value={url} onChange={(e) => setUrl(e.target.value)} autoFocus />
      <input placeholder="About: one line" aria-label="About" maxLength={POST_ABOUT_MAX} value={about} onChange={(e) => setAbout(e.target.value)} />
      <AsyncButton className="btn btn-primary sales-btn-sm" onClick={save}>
        Save
      </AsyncButton>
      <button type="button" className="btn sales-btn-sm" onClick={onDone}>
        Cancel
      </button>
      <button type="submit" hidden />
      {problem && (
        <span className="sales-post-problem" role="alert">
          {problem}
        </span>
      )}
    </form>
  );
}

/** ReadyToggle: marks a row as prepared for someone today ("" = the row's owner, else tym83), or takes the mark off. */
export function ReadyToggle({ target, prepared, forWho }: { target: PrepItem; prepared?: Prep; forWho: string }) {
  const { run } = useSales();
  const on = !!prepared;
  return (
    <AsyncButton
      className={`btn sales-btn-sm sales-ready${on ? " sales-ready-on" : ""}`}
      pressed={on}
      title={prepared ? `Prepared for ${prepared.for} by ${prepared.by ?? "someone"}: click to take the mark off` : "Mark as prepared for today"}
      onClick={async () => {
        await run(() => (on ? salesApi.unprepare([target]) : salesApi.prepare(forWho, [target])));
      }}
    >
      {prepared ? `✓ Ready for ${prepared.for}` : "Ready"}
    </AsyncButton>
  );
}
