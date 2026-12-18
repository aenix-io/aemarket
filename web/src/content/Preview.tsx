// Live previews drawn like each destination (docs/design/content.md, "The
// composer"): LinkedIn with its "…see more" cut, X and Bluesky thread cards
// with their counters, a Mastodon toot with its content warning, a
// Telegram bubble, a Facebook post, a YouTube watch page, a blog page and a
// Reddit or Hacker News submit link.

import { useState } from "react";

import { Avatar, Icon } from "../ui";
import { mediaUrl } from "./api";
import { chapterSeconds, handoffLink } from "./logic";
import { Markdown, inline } from "./Markdown";
import { countPart, seeMore } from "./measure";
import { hostOf, linkCard, nativeTokens, shownUrl } from "./native";
import type { AccountView, Destination, Media, Part, Variant, Video } from "./types";

export interface PreviewProps {
  variant: Pick<Variant, "destination" | "parts" | "title" | "fields" | "first_comment">;
  account?: AccountView;
  video?: Video;
}

function MediaGrid({ media, ratio }: { media: Media[] | undefined; ratio?: number }) {
  if (!media?.length) {
    return null;
  }
  return (
    <div className={`cp-pv-media cp-pv-media-${Math.min(media.length, 4)}`}>
      {media.slice(0, 4).map((m) =>
        m.type.startsWith("image/") ? (
          <img key={m.sha} src={mediaUrl(m.sha)} alt={m.alt ?? ""} style={ratio ? { aspectRatio: String(ratio) } : undefined} loading="lazy" />
        ) : (
          <div key={m.sha} className="cp-pv-file">
            <Icon name={m.type.startsWith("video/") ? "play" : "file"} size={20} />
            <span>{m.name ?? m.type}</span>
          </div>
        ),
      )}
      {media.length > 4 && <span className="cp-pv-more">+{media.length - 4}</span>}
    </div>
  );
}

function Who({ account, fallback, sub }: { account?: AccountView; fallback: string; sub?: string }) {
  const name = account?.name || fallback;
  return (
    <div className="cp-pv-who">
      <Avatar name={name} size={36} />
      <div>
        <div className="ui-strong">{name}</div>
        <div className="ui-faint cp-pv-sub">{sub ?? account?.handle ?? "now"}</div>
      </div>
    </div>
  );
}

function Lines({ text }: { text: string }) {
  return (
    <div className="cp-pv-text">
      {text.split("\n").map((l, i) => (
        <p key={i}>{l ? inline(l, `l${i}`) : "\u00a0"}</p>
      ))}
    </div>
  );
}

/** NativeLines: a post's text as the network shows it: the characters as
 *  typed, no Markdown, links, hashtags and mentions in the link colour. */
function NativeLines({ text, d }: { text: string; d: Destination }) {
  return (
    <div className="cp-pv-text cp-pv-native">
      {text.split("\n").map((l, i) => (
        <p key={i}>
          {l
            ? nativeTokens(l, d).map((t, j) =>
                t.kind === "text" ? (
                  <span key={j}>{t.text}</span>
                ) : t.kind === "url" ? (
                  <a key={j} href={t.text} target="_blank" rel="noreferrer noopener" title={t.text}>
                    {shownUrl(t.text, d)}
                  </a>
                ) : (
                  <span key={j} className="cp-pv-tag">
                    {t.text}
                  </span>
                ),
              )
            : "\u00a0"}
        </p>
      ))}
    </div>
  );
}

/** LinkCard: the card a network draws for a link: the host and the
 *  address (the page's own title and picture come from the page itself). */
function LinkCard({ url, title, description, ratio }: { url: string; title?: string; description?: string; ratio?: string }) {
  if (!url) {
    return null;
  }
  return (
    <a className="cp-pv-card cp-pv-linkcard" href={url} target="_blank" rel="noreferrer noopener" aria-label={`Link card: ${url}`}>
      <div className="cp-pv-card-img" style={ratio ? { aspectRatio: ratio } : undefined} aria-hidden="true">
        <Icon name="external" size={20} />
      </div>
      <div className="cp-pv-card-body">
        <div className="ui-faint">{hostOf(url)}</div>
        <div className="ui-strong">{title || url}</div>
        {description && <div className="ui-faint">{description}</div>}
      </div>
    </a>
  );
}

function Counter({ d, text, account, fields }: { d: Variant["destination"]; text: string; account?: AccountView; fields?: Record<string, string> }) {
  const c = countPart(d, text, account, fields);
  if (!c) {
    return null;
  }
  return (
    <span className={`cp-pv-count ui-tnum${c.n > c.limit ? " ui-danger-text" : ""}`} title={c.unit}>
      {c.n}/{c.limit}
    </span>
  );
}

function LinkedIn({ variant, account }: PreviewProps) {
  const [open, setOpen] = useState(false);
  const part = variant.parts[0] ?? { text: "" };
  const { shown, cut } = seeMore(part.text);
  const kind = variant.fields?.content ?? "none";
  return (
    <article className="cp-pv cp-pv-linkedin" aria-label="LinkedIn preview">
      <Who account={account} fallback={variant.destination === "linkedin_page" ? "Company page" : "Your profile"} sub="now · Public" />
      <NativeLines d={variant.destination} text={open || !cut ? part.text : shown} />
      {cut && !open && (
        <button type="button" className="ui-link-btn cp-pv-seemore" onClick={() => setOpen(true)}>
          …see more
        </button>
      )}
      {kind === "article" ? (
        <div className="cp-pv-card">
          {part.media?.[0] && <img src={mediaUrl(part.media[0].sha)} alt={part.media[0].alt ?? ""} style={{ aspectRatio: "1.91" }} />}
          <div className="cp-pv-card-body">
            <div className="ui-strong">{variant.fields?.article_title || "Link title"}</div>
            <div className="ui-faint">{hostOf(variant.fields?.article_url)}</div>
          </div>
        </div>
      ) : part.media?.length ? (
        <MediaGrid media={part.media} ratio={part.media.length === 1 ? 1.91 : undefined} />
      ) : (
        <LinkCard url={linkCard(variant.destination, part, variant.fields)} ratio="1.91" />
      )}
      <div className="cp-pv-actions ui-faint">Like · Comment · Repost · Send</div>
      {variant.first_comment && <Comment d={variant.destination} who={account?.name || "You"} text={variant.first_comment} />}
    </article>
  );
}

function Comment({ d, who, text }: { d: Destination; who: string; text: string }) {
  return (
    <div className="cp-pv-comment">
      <Avatar name={who} size={24} />
      <div className="cp-pv-comment-body">
        <div className="ui-strong">{who}</div>
        <NativeLines d={d} text={text} />
      </div>
    </div>
  );
}

function Thread({ variant, account, kind }: PreviewProps & { kind: "x" | "bluesky" | "mastodon" }) {
  const label = kind === "x" ? "X" : kind === "bluesky" ? "Bluesky" : "Mastodon";
  const parts: Part[] = variant.parts.length ? variant.parts : [{ text: "" }];
  const cw = kind === "mastodon" ? variant.fields?.spoiler_text : undefined;
  const [shown, setShown] = useState(false);
  return (
    <div className={`cp-pv cp-pv-thread cp-pv-${kind}`} aria-label={`${label} preview`}>
      {parts.map((p, i) => (
        <article key={i} className="cp-pv-post">
          <div className="cp-pv-rail">
            <Avatar name={account?.name || label} size={36} />
            {i < parts.length - 1 && <span className="cp-pv-line" aria-hidden="true" />}
          </div>
          <div className="cp-pv-post-body">
            <div className="cp-pv-head">
              <span className="ui-strong">{account?.name || "Your account"}</span>
              <span className="ui-faint">{account?.handle ? `@${account.handle.replace(/^@/, "")}` : ""}</span>
              <Counter d={variant.destination} text={p.text} account={account} fields={variant.fields} />
            </div>
            {cw && i === 0 && !shown ? (
              <div className="cp-pv-cw">
                <span>{cw}</span>
                <button type="button" className="ui-btn ui-btn-small" onClick={() => setShown(true)}>
                  Show more
                </button>
              </div>
            ) : (
              <>
                <NativeLines d={variant.destination} text={p.text} />
                <MediaGrid media={p.media} ratio={kind === "x" && p.media?.length === 1 ? 16 / 9 : undefined} />
                {kind !== "bluesky" && <LinkCard url={linkCard(variant.destination, p, variant.fields)} ratio={kind === "x" ? "1.91" : undefined} />}
                {p.poll && (
                  <ul className="cp-pv-poll">
                    {p.poll.options.map((o, j) => (
                      <li key={j}>{o}</li>
                    ))}
                  </ul>
                )}
              </>
            )}
            {i === 0 && kind === "bluesky" && <LinkCard url={linkCard("bluesky", p, variant.fields)} title={variant.fields?.card_title} description={variant.fields?.card_description} ratio="1.91" />}
          </div>
        </article>
      ))}
      {variant.first_comment && kind !== "mastodon" && (
        <article className="cp-pv-post cp-pv-reply">
          <div className="cp-pv-rail">
            <Avatar name={account?.name || label} size={28} />
          </div>
          <div className="cp-pv-post-body">
            <div className="ui-faint">Reply</div>
            <NativeLines d={variant.destination} text={variant.first_comment} />
          </div>
        </article>
      )}
    </div>
  );
}

function Telegram({ variant, account }: PreviewProps) {
  const mode = variant.fields?.mode || "message";
  const part = variant.parts[0] ?? { text: "" };
  return (
    <div className="cp-pv cp-pv-telegram" aria-label="Telegram preview">
      <div className="cp-pv-tg-channel ui-strong">{account?.name || "Channel"}</div>
      <div className="cp-pv-bubble">
        {(mode === "photo" || mode === "album") && <MediaGrid media={part.media} />}
        {mode === "rich" ? <Markdown text={part.text} /> : variant.fields?.parse_mode === "MarkdownV2" || variant.fields?.parse_mode === "HTML" ? <Lines text={telegramMarkup(part.text, variant.fields.parse_mode)} /> : <NativeLines d="telegram" text={part.text} />}
        <LinkCard url={linkCard("telegram", part, variant.fields)} />
        <div className="cp-pv-tg-meta ui-faint">
          {variant.fields?.silent === "yes" && <Icon name="eye-off" size={12} label="Without sound" />} now
        </div>
      </div>
    </div>
  );
}

function Facebook({ variant, account }: PreviewProps) {
  const part = variant.parts[0] ?? { text: "" };
  return (
    <article className="cp-pv cp-pv-facebook" aria-label="Facebook preview">
      <Who account={account} fallback="Page" sub="Just now · Public" />
      <NativeLines d="facebook_page" text={part.text} />
      {part.media?.length ? <MediaGrid media={part.media} /> : <LinkCard url={linkCard("facebook_page", part, variant.fields)} ratio="1.91" />}
      <div className="cp-pv-actions ui-faint">Like · Comment · Share</div>
      {variant.first_comment && <Comment d="facebook_page" who={account?.name || "Page"} text={variant.first_comment} />}
    </article>
  );
}

function YouTube({ account, video }: PreviewProps) {
  if (!video) {
    return <p className="ui-faint">This post has no video. Open it from the Videos tab.</p>;
  }
  const desc = descriptionWithChapters(video);
  return (
    <article className="cp-pv cp-pv-youtube" aria-label="YouTube preview">
      <div className="cp-pv-yt-player" style={{ aspectRatio: video.shorts ? "9 / 16" : "16 / 9" }}>
        {video.thumbnail ? <img src={mediaUrl(video.thumbnail.sha)} alt="Thumbnail" /> : <Icon name="play" size={40} />}
      </div>
      <h3 className="cp-pv-yt-title">{video.title || "Untitled video"}</h3>
      <div className="cp-pv-who">
        <Avatar name={account?.name || "Channel"} size={32} />
        <span className="ui-strong">{account?.name || "Channel"}</span>
      </div>
      <div className="cp-pv-yt-desc">
        {desc.map((l, i) =>
          l.chapter !== undefined ? (
            <p key={i}>
              <a href={`#t=${l.chapter}`} onClick={(e) => e.preventDefault()}>
                {l.at}
              </a>{" "}
              {l.text}
            </p>
          ) : (
            <p key={i}>{l.text || "\u00a0"}</p>
          ),
        )}
      </div>
      {video.tags?.length ? <div className="ui-faint">{video.tags.map((t) => `#${t.replace(/\s+/g, "")}`).join(" ")}</div> : null}
    </article>
  );
}

/** descriptionWithChapters: the description lines and the chapter lines
 *  YouTube turns into links. Pure. */
export function descriptionWithChapters(v: Pick<Video, "description" | "chapters">): { text: string; at?: string; chapter?: number }[] {
  const out: { text: string; at?: string; chapter?: number }[] = (v.description ?? "").split("\n").map((text) => ({ text }));
  if (v.chapters?.length) {
    out.push({ text: "" });
    for (const c of v.chapters) {
      const s = chapterSeconds(c.at);
      out.push({ text: c.title, at: c.at, chapter: s ?? undefined });
    }
  }
  return out;
}

function Blog({ variant, account }: PreviewProps) {
  const part = variant.parts[0] ?? { text: "" };
  const byName = new Map<string, Media>();
  for (const p of variant.parts) {
    for (const m of p.media ?? []) {
      if (m.name) {
        byName.set(m.name, m);
        byName.set(m.name.split("/").pop()!, m);
      }
    }
  }
  const title = variant.title || variant.fields?.title || "";
  const tags = (variant.fields?.tags ?? "").split(",").map((t) => t.trim()).filter(Boolean);
  return (
    <article className="cp-pv cp-pv-blog" aria-label="Blog preview">
      <div className="ui-faint cp-pv-site">{SITE[variant.destination] ?? variant.destination}</div>
      {title && <h2 className="cp-pv-blog-title">{title}</h2>}
      {variant.fields?.subtitle && <p className="ui-faint">{variant.fields.subtitle}</p>}
      <div className="ui-faint">{account?.name ?? variant.fields?.author ?? ""}</div>
      {tags.length > 0 && (
        <div className="ui-chips">
          {tags.map((t) => (
            <span key={t} className="ui-chip">
              <span className="ui-chip-label">#{t}</span>
            </span>
          ))}
        </div>
      )}
      <Markdown
        text={part.text}
        image={(src) => {
          const m = byName.get(src) ?? byName.get(src.split("/").pop() ?? "");
          return m ? mediaUrl(m.sha) : undefined;
        }}
      />
    </article>
  );
}

const SITE: Partial<Record<Variant["destination"], string>> = {
  devto: "dev.to",
  hashnode: "Hashnode",
  medium: "Medium",
  habr: "Habr",
  aenix_blog: "aenix.io/blog",
  cozystack_blog: "cozystack.io/blog",
  k8s_blog: "kubernetes.io/blog",
  linkedin_article: "LinkedIn article",
  opennet: "OpenNet",
};

function Handoff({ variant }: PreviewProps) {
  const text = variant.parts[0]?.text ?? "";
  const link = handoffLink(variant.destination, variant.fields, text);
  return (
    <div className="cp-pv cp-pv-handoff" aria-label="Submit preview">
      <div className="ui-strong">{variant.fields?.title || "No title yet"}</div>
      <div className="ui-faint">{variant.fields?.url || (variant.destination === "reddit" ? "Text post" : "No link yet")}</div>
      {variant.destination === "reddit" && !variant.fields?.url && <Lines text={text} />}
      {link && (
        <a className="ui-btn" href={link} target="_blank" rel="noreferrer noopener">
          <Icon name="external" size={14} /> Open the prefilled form
        </a>
      )}
    </div>
  );
}

/** telegramMarkup: the text of a Telegram message with HTML or
 *  MarkdownV2 markup, in the Markdown the preview draws (bold, italic,
 *  code and links). Pure. */
export function telegramMarkup(text: string, mode: string): string {
  if (mode === "HTML") {
    return text
      .replace(/<(b|strong)>([\s\S]*?)<\/\1>/g, "**$2**")
      .replace(/<(i|em)>([\s\S]*?)<\/\1>/g, "*$2*")
      .replace(/<code>([\s\S]*?)<\/code>/g, "`$1`")
      .replace(/<a href="([^"]+)">([\s\S]*?)<\/a>/g, "[$2]($1)")
      .replace(/<[^>]+>/g, "");
  }
  // MarkdownV2: *bold*, _italic_, escaped characters.
  return text
    .replace(/(^|[^\\])\*([^*\n]+)\*/g, "$1**$2**")
    .replace(/(^|[^\\])_([^_\n]+)_/g, "$1*$2*")
    .replace(/\\([_*[\]()~`>#+\-=|{}.!])/g, "$1");
}

export function Preview(p: PreviewProps) {
  switch (p.variant.destination) {
    case "linkedin_page":
    case "linkedin_profile":
      return <LinkedIn {...p} />;
    case "x":
      return <Thread {...p} kind="x" />;
    case "bluesky":
      return <Thread {...p} kind="bluesky" />;
    case "mastodon":
      return <Thread {...p} kind="mastodon" />;
    case "telegram":
      return <Telegram {...p} />;
    case "facebook_page":
      return <Facebook {...p} />;
    case "youtube":
      return <YouTube {...p} />;
    case "reddit":
    case "hn":
      return <Handoff {...p} />;
    default:
      return <Blog {...p} />;
  }
}
