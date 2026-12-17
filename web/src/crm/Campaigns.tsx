// Campaigns (crm-ux.md section 11): the list with results; the editor with
// the block sheet next to the server's rendering, Claude over MCP, the
// audience with who is left out and why, the pre-send checklist, test send,
// scheduling and the results per recipient; the sending setup (senders,
// DNS records with their live state, the warm-up); the suppression list.

import { useCreateCommand } from "./commands";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { useSales } from "../context";
import { personHref, sectionHref, type Route } from "../routes";
import {
  Badge,
  Chip,
  CopyButton,
  CopyField,
  copyText,
  EmptyState,
  ErrorState,
  Icon,
  IconButton,
  Kbd,
  measureTargets,
  Modal,
  MultiSelect,
  Popover,
  SandboxFrame,
  Segmented,
  Select,
  Skeleton,
  StatusDot,
  Tabs,
  useDrag,
  useShortcut,
  usePageTitle,
  usePendingDeletes,
  useToast,
} from "../ui";
import { campaignsApi, type Audience, type AudiencePreview, type Block, type BlockType, type Campaign, type CampaignCheck, type CampaignPreview, type Deliverability, type Recipient, type SeedResult, type Sender, type SkipReason, type TestSendResult } from "./campaignsApi";
import { formsApi } from "./formsApi";
import {
  BLOCK_KINDS,
  blockLabel,
  blocked,
  blocksKey,
  blockSummary,
  checklist,
  claudePrompt,
  consentRequired,
  dnsRows,
  dnsSummary,
  emailDoc,
  filterBlockKinds,
  moveBlock,
  newBlock,
  pct,
  rampPlan,
  ratePct,
  rates,
  RECIPIENT_LABEL,
  removable,
  SKIP_LABEL,
  SKIP_ORDER,
  STATUS_LABEL,
  subjectPrompt,
  SUPPRESSION_REASON,
  suppressionRows,
  zoneFile,
  type SuppressionView,
  type ChecklistLine,
} from "./campaignlogic";
import { SendingSettings } from "./SendingSettings";
import type { Suppression } from "./types";
import { errorText, useLoad } from "./useLoad";

import "./forms.css";
import "./campaigns.css";
import { count, formatDateTime, formatDayLong, formatNumber, fromZoneInput, noun, todayHere, toZoneInput, withZone, zoneName } from "../ui/format";
import { userName } from "../users";

const SEGMENTS = ["dream100", "integrator", "foundation", "community", "industry", "science", "other"];
const segLabel = (s: string) => (s === "dream100" ? "Dream 100" : s.charAt(0).toUpperCase() + s.slice(1));

function campaignsHref(sub?: string): string {
  return sectionHref("campaigns", sub);
}
function campaignHref(id: string, tab?: string): string {
  return sectionHref("campaigns", undefined, id, tab ? { tab } : {});
}

function when(iso?: string): string {
  if (!iso) {
    return "";
  }
  return formatDateTime(iso, todayHere());
}

export default function Campaigns({ route }: { route: Route }) {
  if (route.id) {
    return <CampaignEditor key={route.id} id={route.id} route={route} />;
  }
  return <CampaignsHome route={route} />;
}

// ---- the list, the setup and the suppressions ----

function CampaignsHome({ route }: { route: Route }) {
  const { state } = useSales();
  const view = route.sub || "campaigns";
  const title = { campaigns: "Campaigns", deliverability: "Deliverability", sending: "Sending settings", suppressions: "Suppressions" }[view] ?? "Campaigns";
  return (
    <div className="sales-page cm-page" data-fb={`campaigns.${view}`}>
      <header className="fm-head">
        <h1 className="fm-h1">{title}</h1>
        <span className="ui-toolbar-gap" />
      </header>
      <div className="cm-body">
        <HoldBanner />
        {view === "campaigns" && <CampaignList />}
        {view === "deliverability" && <SendingSetup />}
        {view === "sending" && <SendingSettings />}
        {view === "suppressions" && (state.can_admin ? <Suppressions /> : <EmptyState icon="lock" text="Only admins see and change the suppression list." />)}
      </div>
    </div>
  );
}

/** HoldBanner: the sender loop holds every campaign while the bounce or
 *  complaint rate of the recent sends is over its limit; only an admin's
 *  explicit resume, with a reason, lets it send again. */
export function HoldBanner() {
  const { state } = useSales();
  const toast = useToast();
  const dlv = useLoad(() => campaignsApi.deliverability(), []);
  const [open, setOpen] = useState(false);
  const h = dlv.data?.hold;
  if (!h || (!h.held && !h.warn)) {
    return null;
  }
  const w = h.window;
  const rateLine = w ? `The last ${w.sent} sends: bounce rate ${ratePct(w.bounce_rate)}, complaint rate ${ratePct(w.complaint_rate)}.` : "";
  if (!h.held) {
    return (
      <p className="cm-warnline ui-warning-text" role="status">
        <Icon name="alert" size={14} /> {h.warn_reason || "The bounce or complaint rate is close to its limit."} {rateLine}
      </p>
    );
  }
  return (
    <div className="cm-banner cm-banner-hold" role="alert">
      <Icon name="alert" size={14} />
      <span>
        Sending is on hold{h.held_at ? ` since ${when(h.held_at)}` : ""}: {h.reason || "the bounce or complaint rate passed its limit"}. {rateLine} No campaign is sent until an admin resumes sending.
      </span>
      {state.can_admin && (
        <button type="button" className="ui-btn ui-btn-small" onClick={() => setOpen(true)}>
          Resume sending
        </button>
      )}
      {open && (
        <ResumeDialog
          onClose={() => setOpen(false)}
          onDone={(d) => {
            dlv.set(() => d);
            setOpen(false);
            toast.toast({ tone: "success", text: "Sending is resumed. Rates count again from now." });
          }}
        />
      )}
    </div>
  );
}

function ResumeDialog({ onClose, onDone }: { onClose: () => void; onDone: (d: Deliverability) => void }) {
  const [reason, setReason] = useState("");
  const [sure, setSure] = useState(false);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (!reason.trim() || !sure) {
      setErr("Write why sending may go on, and confirm.");
      return;
    }
    setBusy(true);
    try {
      onDone(await campaignsApi.resumeSending(reason.trim()));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title="Resume sending"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-danger" disabled={busy || !reason.trim() || !sure} onClick={() => void save()}>
            Resume sending
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="fm-field">
          <span className="fm-label">What was fixed</span>
          <textarea className="ui-input fm-textarea" rows={3} data-autofocus value={reason} onChange={(e) => setReason(e.target.value)} placeholder="The bounced list was cleaned; the complaint came from a test address" />
        </label>
        <label className="fm-check">
          <input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} />
          <span>I checked the cause; the rates count again from now</span>
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

function CampaignList() {
  const { navigate, canWrite } = useSales();
  const toast = useToast();
  const list = useLoad(() => campaignsApi.campaigns(), []);
  const dlv = useLoad(() => campaignsApi.deliverability(), []);
  const [busy, setBusy] = useState(false);
  const create = async () => {
    setBusy(true);
    try {
      const c = await campaignsApi.createCampaign({ name: `Campaign ${formatDayLong(todayHere())}` });
      navigate(campaignHref(c.id));
    } catch (e) {
      toast.toast({ tone: "error", text: `The campaign was not created: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  useCreateCommand("campaign", "New campaign", () => void create(), canWrite, "send");
  const pending = usePendingDeletes();
  const rows = [...(list.data ?? [])].filter((c) => !pending.has(`campaign:${c.id}`)).sort((a, b) => ((b.sent_at || b.scheduled_at || b.updated_at || "") > (a.sent_at || a.scheduled_at || a.updated_at || "") ? 1 : -1));
  return (
    <>
      {dlv.data?.blocking && (
        <div className="cm-banner" role="status">
          <Icon name="alert" size={14} />
          <span>Sending is blocked until the sending domain {dlv.data.sending_domain} passes its DNS checks and a relay is connected.</span>
          <a
            href={campaignsHref("deliverability")}
            className="ui-link"
            onClick={(e) => {
              e.preventDefault();
              navigate(campaignsHref("deliverability"));
            }}
          >
            Open Deliverability
          </a>
        </div>
      )}
      <div className="cm-toolbar">
        <span className="fm-muted">{list.data ? `${list.data.length} ${list.data.length === 1 ? "campaign" : "campaigns"}` : ""}</span>
        <span className="ui-toolbar-gap" />
        {canWrite && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void create()} title="New campaign (C)">
            <Icon name="plus" size={14} /> New campaign
          </button>
        )}
      </div>
      {list.error && !list.data && <ErrorState text={`The campaigns could not be loaded. ${list.error.detail}`} code={list.error.code} details={list.error.debug || list.error.raw} onRetry={() => void list.reload()} />}
      {!list.data && !list.error && <Skeleton shape="row" columns={7} />}
      {list.data && list.data.length === 0 && (
        <EmptyState icon="send" text="There are no campaigns yet. A campaign is one email to a chosen audience, written as blocks and sent through the warm-up." primary={canWrite ? { label: "New campaign", run: () => void create() } : undefined} />
      )}
      {rows.length > 0 && (
        <table className="fm-table cm-table">
          <thead>
            <tr>
              <th className="ui-micro">Campaign</th>
              <th className="ui-micro">Status</th>
              <th className="ui-micro">Sender</th>
              <th className="ui-micro fm-num">Recipients</th>
              <th className="ui-micro fm-num">Delivered</th>
              <th className="ui-micro fm-num">Clicked</th>
              <th className="ui-micro fm-num">Replied</th>
              <th className="ui-micro fm-num">Bounced</th>
              <th className="ui-micro fm-num">Unsubscribed</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((c) => {
              const s = c.stats;
              return (
                <tr key={c.id}>
                  <td>
                    <a
                      href={campaignHref(c.id)}
                      className="fm-title"
                      onClick={(e) => {
                        if (!e.metaKey && !e.ctrlKey) {
                          e.preventDefault();
                          navigate(campaignHref(c.id));
                        }
                      }}
                    >
                      {c.name}
                    </a>
                    <span className="fm-slug">{c.subject || "No subject yet"}</span>
                  </td>
                  <td>
                    <StatusChip c={c} />
                  </td>
                  <td className="fm-muted">{c.sender_name || <span className="ui-faint">Not chosen</span>}</td>
                  <td className="fm-num ui-tnum">{s.recipients || "–"}</td>
                  <td className="fm-num ui-tnum">{pct(s.delivered, s.sent)}</td>
                  <td className="fm-num ui-tnum">{pct(s.clicked, s.delivered)}</td>
                  <td className="fm-num ui-tnum">{s.replied || "–"}</td>
                  <td className="fm-num ui-tnum">{pct(s.bounced_hard + s.bounced_soft, s.sent)}</td>
                  <td className="fm-num ui-tnum">{s.unsubscribed || "–"}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </>
  );
}

function StatusChip({ c }: { c: Campaign }) {
  const hue = c.status === "sent" ? "green" : c.status === "sending" || c.status === "scheduled" ? "blue" : c.status === "cancelled" ? "gray" : "yellow";
  const extra = c.status === "scheduled" && c.scheduled_at ? ` for ${when(c.scheduled_at)}` : c.status === "sent" && c.sent_at ? ` ${when(c.sent_at)}` : "";
  return (
    <Chip hue={hue}>
      {STATUS_LABEL[c.status] ?? c.status}
      {extra}
    </Chip>
  );
}

// ---- the editor ----

type EditTab = "content" | "audience" | "send" | "results";

function CampaignEditor({ id, route }: { id: string; route: Route }) {
  const { navigate, setQuery, canWrite, state } = useSales();
  const toast = useToast();
  const camp = useLoad(() => campaignsApi.campaign(id), [id]);
  const senders = useLoad(() => campaignsApi.senders(), []);
  const [aiOpen, setAiOpen] = useState(false);
  const c = camp.data;
  usePageTitle(c?.name);
  const editable = canWrite && !!c && (c.status === "draft" || c.status === "test" || c.status === "cancelled");
  const defaultTab: EditTab = c && (c.status === "sent" || c.status === "sending") ? "results" : "content";
  const tab = (route.query.tab as EditTab) || defaultTab;

  useShortcut("mod+j", () => setAiOpen((o) => !o), { label: "Ask Claude to write", group: "Campaign", allowInInput: true });

  const patch = async (p: Parameters<typeof campaignsApi.updateCampaign>[1], what: string) => {
    if (!c) {
      return;
    }
    try {
      const v = await campaignsApi.updateCampaign(c.id, p);
      camp.set(() => v);
    } catch (e) {
      toast.toast({ tone: "error", text: `The ${what} was not saved: ${errorText(e)}`, actions: [{ label: "Retry", run: () => void patch(p, what) }] });
    }
  };

  const remove = () => {
    if (!c) {
      return;
    }
    toast.remove({
      name: c.name,
      key: `campaign:${c.id}`,
      hide: () => navigate(campaignsHref()),
      restore: () => navigate(campaignHref(c.id)),
      commit: () => campaignsApi.deleteCampaign(c.id),
    });
  };

  if (camp.error && !c) {
    return (
      <div className="sales-page">
        {camp.error.status === 404 ? (
          <ErrorState text="This campaign was not found. It may have been deleted, or the address is wrong." back={{ label: "Back to campaigns", href: sectionHref("campaigns"), onClick: (e) => { e.preventDefault(); navigate(sectionHref("campaigns")); } }} />
        ) : (
          <ErrorState text={`The campaign could not be loaded. ${camp.error.detail}`} code={camp.error.code} details={camp.error.debug || camp.error.raw} onRetry={() => void camp.reload()} />
        )}
      </div>
    );
  }
  if (!c) {
    return (
      <div className="sales-page">
        <Skeleton shape="text" count={6} />
      </div>
    );
  }
  const tabs = [
    { id: "content", label: "Content" },
    { id: "audience", label: "Audience" },
    { id: "send", label: c.status === "scheduled" ? "Scheduled" : "Check and send" },
    ...(c.status === "sent" || c.status === "sending" || c.stats.sent > 0 ? [{ id: "results", label: "Results" }] : []),
  ];
  return (
    <div className="fm-work cm-work" data-fb="campaigns.campaign">
      <header className="fm-work-head">
        <a
          href={campaignsHref()}
          className="fm-back"
          onClick={(e) => {
            e.preventDefault();
            navigate(campaignsHref());
          }}
        >
          <Icon name="chevron-left" size={14} /> Campaigns
        </a>
        <NameField value={c.name} disabled={!editable} onSave={(name) => void patch({ name }, "name")} />
        <StatusChip c={c} />
        <span className="ui-toolbar-gap" />
        {editable && (
          <button type="button" className="ui-btn" onClick={() => setAiOpen(true)} title="Ask Claude (⌘J)">
            <Icon name="sparkle" size={14} /> Ask Claude
          </button>
        )}
        {editable && c.status !== "cancelled" && (
          <button type="button" className="ui-btn ui-btn-ghost" onClick={remove}>
            Delete
          </button>
        )}
      </header>
      <div className="fm-work-tabs">
        <Tabs items={tabs} value={tab} onChange={(t) => setQuery({ tab: t === defaultTab ? undefined : t })} label="Campaign" idBase="cme" />
      </div>
      <div className="fm-work-body">
        {tab === "content" && <ContentTab c={c} editable={editable} senders={senders.data ?? []} onCampaign={(v) => camp.set(() => v)} onPatch={patch} aiOpen={aiOpen} />}
        {tab === "audience" && <AudienceTab c={c} editable={editable} onSave={(audience) => patch({ audience }, "audience")} />}
        {tab === "send" && <SendTab c={c} senders={senders.data ?? []} me={state.me} onCampaign={(v) => camp.set(() => v)} reload={() => void camp.reload()} />}
        {tab === "results" && <ResultsTab c={c} />}
      </div>
      {aiOpen && <ClaudeDrawer c={c} onClose={() => setAiOpen(false)} />}
    </div>
  );
}

function NameField({ value, onSave, disabled }: { value: string; onSave: (v: string) => void; disabled: boolean }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  return (
    <input
      className="cm-name"
      aria-label="Campaign name"
      value={v}
      disabled={disabled}
      onChange={(e) => setV(e.target.value)}
      onBlur={() => v.trim() && v !== value && onSave(v.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          (e.target as HTMLInputElement).blur();
        } else if (e.key === "Escape") {
          setV(value);
          (e.target as HTMLInputElement).blur();
        }
      }}
    />
  );
}

// ---- content: the block sheet and the preview ----

type Device = "desktop" | "phone";

function ContentTab({ c, editable, senders, onCampaign, onPatch, aiOpen }: { c: Campaign; editable: boolean; senders: Sender[]; onCampaign: (c: Campaign) => void; onPatch: (p: Parameters<typeof campaignsApi.updateCampaign>[1], what: string) => Promise<void>; aiOpen: boolean }) {
  const toast = useToast();
  const [blocks, setBlocks] = useState<Block[]>(c.blocks ?? []);
  const [subject, setSubject] = useState(c.subject);
  const [preheader, setPreheader] = useState(c.preheader ?? "");
  const [preview, setPreview] = useState<CampaignPreview | null>(null);
  const [previewErr, setPreviewErr] = useState("");
  const [device, setDevice] = useState<Device>("desktop");
  const [dark, setDark] = useState(false);
  const [images, setImages] = useState(true);
  const [sel, setSel] = useState<number | null>(null);
  const [saving, setSaving] = useState<"idle" | "pending" | "saving" | "saved" | "error">("idle");
  const savedKey = useRef(blocksKey(c.blocks, c.subject, c.preheader));
  const pending = useRef(false);
  const listRef = useRef<HTMLOListElement>(null);

  // The first preview: the stored rendering.
  useEffect(() => {
    if (!c.blocks?.length) {
      return;
    }
    campaignsApi.campaignPreview(c.id)
      .then(setPreview)
      .catch((e) => setPreviewErr(errorText(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [c.id]);

  // Edits save 600 ms after the last change and come back as the new rendering.
  const key = blocksKey(blocks, subject, preheader);
  useEffect(() => {
    if (key === savedKey.current || !editable) {
      return;
    }
    // A new image or button starts with a bare "https://"; the server refuses
    // that, so the editor waits for the link instead of showing its error.
    const unfinished = blocks.findIndex((b) => (b.type === "button" || b.type === "image") && (b.url ?? "").trim() === "https://");
    if (unfinished >= 0) {
      setSaving("pending");
      setPreviewErr(`block ${unfinished + 1} needs its link before the email can be saved`);
      return;
    }
    pending.current = true;
    setSaving("pending");
    const t = window.setTimeout(async () => {
      setSaving("saving");
      try {
        if (blocks.length === 0) {
          // An email without blocks has no rendering; the envelope still saves.
          onCampaign(await campaignsApi.updateCampaign(c.id, { subject, preheader, blocks: [] }));
          setPreview(null);
        } else {
          setPreview(await campaignsApi.setBlocks(c.id, blocks, subject, preheader));
        }
        savedKey.current = key;
        setPreviewErr("");
        setSaving("saved");
      } catch (e) {
        setSaving("error");
        setPreviewErr(errorText(e));
      } finally {
        pending.current = false;
      }
    }, 600);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, editable]);

  // Claude stores blocks over MCP: the editor checks the campaign and takes
  // them when they differ from what it saved last and nothing is pending.
  useEffect(() => {
    const every = aiOpen ? 3000 : 15000;
    const t = window.setInterval(async () => {
      if (document.hidden || pending.current) {
        return;
      }
      try {
        const fresh = await campaignsApi.campaign(c.id);
        const k = blocksKey(fresh.blocks, fresh.subject, fresh.preheader);
        if (k !== savedKey.current && !pending.current) {
          const before = { blocks, subject, preheader };
          savedKey.current = k;
          setBlocks(fresh.blocks ?? []);
          setSubject(fresh.subject);
          setPreheader(fresh.preheader ?? "");
          onCampaign(fresh);
          setPreview(fresh.blocks?.length ? await campaignsApi.campaignPreview(c.id) : null);
          toast.change("Claude changed the email", async () => {
            const p = await campaignsApi.setBlocks(c.id, before.blocks, before.subject, before.preheader);
            savedKey.current = blocksKey(before.blocks, before.subject, before.preheader);
            setBlocks(before.blocks);
            setSubject(before.subject);
            setPreheader(before.preheader);
            setPreview(p);
          });
        }
      } catch {
        // the next round tries again; a lasting failure shows on save
      }
    }, every);
    return () => window.clearInterval(t);
  }, [aiOpen, c.id, blocks, subject, preheader, onCampaign, toast]);

  const update = (i: number, b: Block) => setBlocks((xs) => xs.map((x, j) => (j === i ? b : x)));
  const insert = (t: BlockType, after: number | null) => {
    const at = after === null ? blocks.length : after + 1;
    setBlocks((xs) => [...xs.slice(0, at), newBlock(t), ...xs.slice(at)]);
    setSel(at);
  };
  const remove = (i: number) => {
    const gone = blocks[i];
    setBlocks((xs) => xs.filter((_, j) => j !== i));
    setSel(null);
    toast.change(`${blockLabel(gone.type)} removed`, () => setBlocks((xs) => [...xs.slice(0, i), gone, ...xs.slice(i)]));
  };
  const move = (i: number, d: number) => {
    const j = i + d;
    if (j < 0 || j >= blocks.length) {
      return;
    }
    setBlocks((xs) => moveBlock(xs, i, j));
    setSel(j);
  };

  const drag = useDrag({
    getTargets: (item) => measureTargets(listRef.current?.closest<HTMLElement>(".cm-sheet") ?? null, item, "y"),
    onClick: (item) => setSel(Number(item.slice(2))),
    onDrop: (item, hit) => {
      if (!hit) {
        return;
      }
      const from = Number(item.slice(2));
      setBlocks((xs) => moveBlock(xs, from, hit.index));
      setSel(hit.index);
    },
  });

  const sender = senders.find((s) => s.id === c.sender_id);
  const html = preview ? emailDoc(preview.html, { dark, images }) : "";
  const saveText = { idle: "", pending: "Unsaved", saving: "Saving…", saved: "Saved", error: "Not saved" }[saving];
  return (
    <div className="cm-content">
      <section className="cm-sheet" aria-label="Email content">
        <div className="cm-envelope">
          <label className="cm-env-row">
            <span className="fm-label">From</span>
            <Select
              label="Sender"
              value={c.sender_id || null}
              disabled={!editable}
              placeholder={senders.length ? "Choose the sender" : "No sender is set up yet"}
              options={senders.map((s) => ({ value: s.id, label: `${s.from_name} <${s.from_email}>` }))}
              onChange={(v) => v && void onPatch({ sender_id: v }, "sender")}
            />
          </label>
          <label className="cm-env-row">
            <span className="fm-label">Language</span>
            <Select
              label="Language of the footer and the unsubscribe page"
              value={c.language || "en"}
              disabled={!editable}
              options={[
                { value: "en", label: "English" },
                { value: "de", label: "German" },
                { value: "ru", label: "Russian" },
              ]}
              onChange={(v) => v && void onPatch({ language: v === "en" ? "" : v }, "language")}
            />
          </label>
          <label className="cm-env-row">
            <span className="fm-label">Subject</span>
            <span className="fm-col">
              <input className="ui-input" disabled={!editable} value={subject} onChange={(e) => setSubject(e.target.value)} placeholder="What the email is about, in at most 60 characters" />
              <span className={`fm-hint ui-tnum${subject.length > 60 ? " ui-warning-text" : ""}`}>{subject.length} of 60</span>
            </span>
          </label>
          <label className="cm-env-row">
            <span className="fm-label">Preheader</span>
            <span className="fm-col">
              <input className="ui-input" disabled={!editable} value={preheader} onChange={(e) => setPreheader(e.target.value)} placeholder="The line inboxes show after the subject" />
              <span className={`fm-hint ui-tnum${preheader && (preheader.length < 40 || preheader.length > 100) ? " ui-warning-text" : ""}`}>{count(preheader.length, "character")}; 40 to 100 work best</span>
            </span>
          </label>
          {!sender && senders.length > 0 && <p className="fm-hint ui-warning-text">Choose the sender before sending.</p>}
        </div>
        <div className="cm-blocks-head">
          <h2 className="fm-h2">Blocks</h2>
          <span className="fm-hint" role="status">
            {saveText}
          </span>
        </div>
        {blocks.length === 0 && <p className="fm-muted cm-noblocks">The email is empty. Add a block below, or press <Kbd keys="mod+j" /> and let Claude write it.</p>}
        <div data-drop-id="blocks">
          <ol className="cm-blocks" ref={listRef}>
            {blocks.map((b, i) => (
              <li key={i} data-drag-id={`b:${i}`} className={`cm-block${sel === i ? " cm-block-on" : ""}${drag.state?.item === `b:${i}` ? " fb-box-ghost" : ""}`}>
                <div className="cm-block-head">
                  {editable && (
                    <span className="fb-handle-inline" {...drag.handleProps(`b:${i}`)} title="Drag to move" aria-hidden="true">
                      <Icon name="drag" size={14} />
                    </span>
                  )}
                  <button type="button" className="cm-block-title" aria-expanded={sel === i} onClick={() => setSel(sel === i ? null : i)}>
                    <Icon name={BLOCK_KINDS.find((k) => k.type === b.type)?.icon ?? "text"} size={14} />
                    <span className="cm-block-kind">{blockLabel(b.type)}</span>
                    <span className="cm-block-sum">{blockSummary(b)}</span>
                  </button>
                  {editable && (
                    <span className="cm-block-actions">
                      <IconButton icon="arrow-up" label="Move up" size={14} disabled={i === 0} onClick={() => move(i, -1)} />
                      <IconButton icon="arrow-down" label="Move down" size={14} disabled={i === blocks.length - 1} onClick={() => move(i, 1)} />
                      <IconButton icon="trash" label={`Remove the ${blockLabel(b.type).toLowerCase()}`} size={14} onClick={() => remove(i)} />
                    </span>
                  )}
                </div>
                {sel === i && <BlockFields block={b} disabled={!editable} onChange={(nb) => update(i, nb)} />}
              </li>
            ))}
          </ol>
        </div>
        {editable && <AddBlock onAdd={(t) => insert(t, sel)} />}
      </section>
      <section className="cm-preview" aria-label="Preview">
        <div className="fb-toolbar">
          <Segmented label="Preview size" value={device} onChange={setDevice} items={[{ id: "desktop", label: "Desktop" }, { id: "phone", label: "Phone" }]} />
          <Segmented label="Preview scheme" value={dark ? "dark" : "light"} onChange={(v) => setDark(v === "dark")} items={[{ id: "light", label: "Light" }, { id: "dark", label: "Dark" }]} />
          <Segmented label="Images" value={images ? "on" : "off"} onChange={(v) => setImages(v === "on")} items={[{ id: "on", label: "Images" }, { id: "off", label: "No images" }]} />
        </div>
        {preview && (
          <div className="cm-inbox" aria-label="How the inbox lists it">
            <span className="cm-inbox-from">{sender?.from_name || preview.from || "Sender"}</span>
            <span className="cm-inbox-subject">{preview.subject || "No subject"}</span>
            <span className="cm-inbox-pre">{preview.preheader}</span>
          </div>
        )}
        {previewErr && <p className="ui-danger-text">The preview could not be drawn: {previewErr}</p>}
        <div className={`cm-frame cm-frame-${device}`} data-dark={dark || undefined}>
          {preview ? (
            <SandboxFrame doc={html} title="The email as recipients see it" width={device === "phone" ? 375 : undefined} minHeight={360} />
          ) : blocks.length === 0 ? (
            <p className="fm-muted cm-frame-empty">The email appears here as recipients see it once it has a block.</p>
          ) : (
            !previewErr && <Skeleton shape="card" count={1} />
          )}
        </div>
        {preview?.text && (
          <details className="cm-plain">
            <summary>Plain-text version</summary>
            <pre>{preview.text}</pre>
          </details>
        )}
      </section>
    </div>
  );
}

function AddBlock({ onAdd }: { onAdd: (t: BlockType) => void }) {
  const [q, setQ] = useState<string | null>(null);
  const [cur, setCur] = useState(0);
  const anchor = useRef<HTMLDivElement>(null);
  const items = q !== null ? filterBlockKinds(q) : [];
  const open = q !== null && items.length > 0;
  return (
    <div className="cm-add" ref={anchor}>
      <div className="cm-add-row">
        {BLOCK_KINDS.map((k) => (
          <button key={k.type} type="button" className="ui-btn ui-btn-small" onClick={() => onAdd(k.type)}>
            <Icon name={k.icon} size={14} /> {k.label}
          </button>
        ))}
      </div>
      <input
        className="ui-input cm-add-input"
        placeholder="Or type / and a block name"
        aria-label="Add a block: type / and its name"
        role="combobox"
        aria-expanded={open}
        value={q ?? ""}
        onChange={(e) => {
          setQ(e.target.value.startsWith("/") ? e.target.value : e.target.value ? `/${e.target.value}` : null);
          setCur(0);
        }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setCur((x) => Math.min(x + 1, items.length - 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setCur((x) => Math.max(x - 1, 0));
          } else if (e.key === "Enter" && items[cur]) {
            e.preventDefault();
            onAdd(items[cur].type);
            setQ(null);
          } else if (e.key === "Escape") {
            setQ(null);
          }
        }}
      />
      <Popover open={open} onClose={() => setQ(null)} anchor={anchor} role="listbox" label="Blocks" trap={false} autoFocus={false} width={240} side="top">
        <ul className="fb-slash-list" role="listbox">
          {items.map((k, i) => (
            <li
              key={k.type}
              role="option"
              aria-selected={i === cur}
              className={i === cur ? "fb-slash-on" : undefined}
              onMouseEnter={() => setCur(i)}
              onMouseDown={(e) => {
                e.preventDefault();
                onAdd(k.type);
                setQ(null);
              }}
            >
              <Icon name={k.icon} size={14} /> {k.label}
            </li>
          ))}
        </ul>
      </Popover>
    </div>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="cm-bf">
      <span className="fm-label">{label}</span>
      {children}
    </label>
  );
}

function BlockFields({ block: b, onChange, disabled, nested }: { block: Block; onChange: (b: Block) => void; disabled: boolean; nested?: boolean }) {
  const set = (p: Partial<Block>) => onChange({ ...b, ...p });
  const urlBad = (u?: string) => !!u && u !== "https://" && !/^https:\/\/[^\s]+\.[^\s]+/.test(u);
  switch (b.type) {
    case "heading":
      return (
        <div className="cm-bfields">
          <Field label="Text">
            <input className="ui-input" disabled={disabled} value={b.text ?? ""} onChange={(e) => set({ text: e.target.value })} />
          </Field>
          <Field label="Size">
            <Segmented label="Heading size" value={String(b.level ?? 2)} onChange={(v) => !disabled && set({ level: Number(v) })} items={[{ id: "1", label: "Large" }, { id: "2", label: "Medium" }, { id: "3", label: "Small" }]} />
          </Field>
        </div>
      );
    case "text":
      return (
        <div className="cm-bfields">
          <Field label="Text">
            <textarea className="ui-input fm-textarea" rows={5} disabled={disabled} value={b.text ?? ""} onChange={(e) => set({ text: e.target.value })} />
          </Field>
          <p className="fm-hint">An empty line starts a new paragraph; **bold**, *italic* and [a link](https://…) are kept.</p>
        </div>
      );
    case "image":
      return (
        <div className="cm-bfields">
          <Field label="Image address">
            <input className={`ui-input${urlBad(b.url) ? " ui-invalid" : ""}`} disabled={disabled} value={b.url ?? ""} onChange={(e) => set({ url: e.target.value.trim() })} />
          </Field>
          {urlBad(b.url) && <span className="ui-field-error">Use an https address of an image on a site.</span>}
          <Field label="Description for people who do not see images">
            <input className={`ui-input${!b.alt ? " ui-invalid" : ""}`} disabled={disabled} value={b.alt ?? ""} onChange={(e) => set({ alt: e.target.value })} />
          </Field>
          <Field label="Link when clicked">
            <input className="ui-input" disabled={disabled} value={b.link ?? ""} placeholder="None" onChange={(e) => set({ link: e.target.value.trim() || undefined })} />
          </Field>
        </div>
      );
    case "button":
      return (
        <div className="cm-bfields">
          <Field label="Label">
            <input className="ui-input" disabled={disabled} value={b.label ?? ""} onChange={(e) => set({ label: e.target.value })} />
          </Field>
          <Field label="Link">
            <input className={`ui-input${urlBad(b.url) ? " ui-invalid" : ""}`} disabled={disabled} value={b.url ?? ""} onChange={(e) => set({ url: e.target.value.trim() })} />
          </Field>
          {urlBad(b.url) && <span className="ui-field-error">Use an https address; shortened links hurt delivery.</span>}
        </div>
      );
    case "quote":
      return (
        <div className="cm-bfields">
          <Field label="Quote">
            <textarea className="ui-input fm-textarea" rows={3} disabled={disabled} value={b.text ?? ""} onChange={(e) => set({ text: e.target.value })} />
          </Field>
          <Field label="Who said it">
            <input className="ui-input" disabled={disabled} value={b.cite ?? ""} onChange={(e) => set({ cite: e.target.value || undefined })} />
          </Field>
        </div>
      );
    case "spacer":
      return (
        <div className="cm-bfields">
          <Field label="Height">
            <Segmented label="Spacer height" value={String(b.height ?? 24)} onChange={(v) => !disabled && set({ height: Number(v) })} items={[{ id: "12", label: "Small" }, { id: "24", label: "Medium" }, { id: "48", label: "Large" }]} />
          </Field>
        </div>
      );
    case "divider":
      return <p className="fm-hint cm-bfields">A thin line between sections; it has no settings.</p>;
    case "columns": {
      if (nested) {
        return null;
      }
      const cols = b.columns ?? [[], []];
      const setCol = (ci: number, xs: Block[]) => set({ columns: cols.map((c, j) => (j === ci ? xs : c)) });
      return (
        <div className="cm-cols">
          {cols.map((col, ci) => (
            <div key={ci} className="cm-col">
              <span className="ui-micro">{ci === 0 ? "Left" : "Right"} column</span>
              {col.map((inner, bi) => (
                <div key={bi} className="cm-col-block">
                  <div className="cm-col-head">
                    <span className="cm-block-kind">{blockLabel(inner.type)}</span>
                    {!disabled && <IconButton icon="x" label={`Remove the ${blockLabel(inner.type).toLowerCase()}`} size={12} onClick={() => setCol(ci, col.filter((_, j) => j !== bi))} />}
                  </div>
                  <BlockFields block={inner} nested disabled={disabled} onChange={(nb) => setCol(ci, col.map((x, j) => (j === bi ? nb : x)))} />
                </div>
              ))}
              {!disabled && (
                <span className="cm-col-add">
                  {(["heading", "text", "image", "button"] as BlockType[]).map((t) => (
                    <button key={t} type="button" className="ui-link-btn" onClick={() => setCol(ci, [...col, newBlock(t)])}>
                      + {blockLabel(t)}
                    </button>
                  ))}
                </span>
              )}
            </div>
          ))}
        </div>
      );
    }
  }
}

// ---- Claude ----

const TONES = [
  { id: "plain", label: "Plain" },
  { id: "warm", label: "Warm" },
  { id: "formal", label: "Formal" },
] as const;
const LENGTHS = [
  { id: "short", label: "Short" },
  { id: "medium", label: "Medium" },
  { id: "long", label: "Long" },
] as const;

function ClaudeDrawer({ c, onClose }: { c: Campaign; onClose: () => void }) {
  const [brief, setBrief] = useState("");
  const [tone, setTone] = useState<string>("plain");
  const [length, setLength] = useState<string>("short");
  const [block, setBlock] = useState<string>("all");
  const [action, setAction] = useState("Make it shorter and plainer");
  const [copied, setCopied] = useState("");
  const blocks = c.blocks ?? [];
  useShortcut("escape", onClose, { label: "Close the Claude panel", group: "Campaign", allowInInput: true, id: "cm:ai-esc" });
  const prompt = useMemo(() => {
    const i = block === "all" ? -1 : Number(block);
    return claudePrompt(c, brief, tone, length, i >= 0 && blocks[i] ? { index: i, block: blocks[i], action } : undefined);
  }, [c, brief, tone, length, block, action, blocks]);
  const copy = async (text: string, what: string) => {
    if (await copyText(text)) {
      setCopied(what);
      window.setTimeout(() => setCopied(""), 2500);
    }
  };
  return (
    <aside className="cm-drawer" role="dialog" aria-label="Ask Claude to write the email">
      <header className="cm-drawer-head">
        <Icon name="sparkle" size={16} />
        <h2 className="fm-h2">Ask Claude</h2>
        <span className="ui-toolbar-gap" />
        <IconButton icon="x" label="Close" shortcut="escape" onClick={onClose} />
      </header>
      <ol className="cm-steps">
        <li>Describe the email and copy the prompt.</li>
        <li>Paste it into Claude, where the aemarket connector is added. Claude reads the design rules and the audience, writes the blocks and stores them in this campaign.</li>
        <li>The editor shows Claude's blocks within a few seconds; one press of Undo brings back the previous version.</li>
      </ol>
      <label className="fm-field">
        <span className="fm-label">What should the email say</span>
        <textarea className="ui-input fm-textarea" rows={5} autoFocus value={brief} onChange={(e) => setBrief(e.target.value)} placeholder="Tell hosting providers what changed in the latest Cozystack release and invite them to the next community meeting." />
      </label>
      <div className="cm-drawer-row">
        <span className="fm-label">Tone</span>
        <Segmented label="Tone" value={tone} onChange={setTone} items={TONES.map((t) => ({ ...t }))} />
      </div>
      <div className="cm-drawer-row">
        <span className="fm-label">Length</span>
        <Segmented label="Length" value={length} onChange={setLength} items={LENGTHS.map((t) => ({ ...t }))} />
      </div>
      {blocks.length > 0 && (
        <div className="cm-drawer-row">
          <span className="fm-label">Change</span>
          <span className="fm-col">
            <Select label="Which part" value={block} options={[{ value: "all", label: "The whole email" }, ...blocks.map((b, i) => ({ value: String(i), label: `${i + 1}. ${blockLabel(b.type)}: ${blockSummary(b).slice(0, 40)}` }))]} onChange={(v) => setBlock(v ?? "all")} />
            {block !== "all" && <input className="ui-input" value={action} onChange={(e) => setAction(e.target.value)} aria-label="What to change in the block" />}
          </span>
        </div>
      )}
      <pre className="cm-prompt" aria-label="The prompt">
        {prompt}
      </pre>
      <div className="cm-drawer-actions">
        <button type="button" className="ui-btn ui-btn-primary" onClick={() => void copy(prompt, "prompt")}>
          <Icon name={copied === "prompt" ? "check" : "copy"} size={14} /> {copied === "prompt" ? "Copied; paste it into Claude" : "Copy the prompt"}
        </button>
        <button type="button" className="ui-btn" onClick={() => void copy(subjectPrompt(c), "subject")}>
          {copied === "subject" ? "Copied" : "Prompt for subject lines"}
        </button>
      </div>
      <p className="fm-hint" role="status">
        <span className="cm-pulse" aria-hidden="true" /> Watching the campaign for Claude's changes.
      </p>
    </aside>
  );
}

// ---- audience ----

// sentence starts a server message with a capital and ends it with a full stop.
function sentence(m: string): string {
  const t = m.trim();
  if (!t) {
    return t;
  }
  const s = t[0].toUpperCase() + t.slice(1);
  return /[.!?]$/.test(s) ? s : `${s}.`;
}

function AudienceTab({ c, editable, onSave }: { c: Campaign; editable: boolean; onSave: (a: Audience) => Promise<void> }) {
  const [a, setA] = useState<Audience>(() => clean(c.audience ?? {}));
  const [p, setP] = useState<AudiencePreview | null>(null);
  const [err, setErr] = useState("");
  const forms = useLoad(() => formsApi.forms(), []);
  const [showSkipped, setShowSkipped] = useState<string | null>(null);
  const { navigate, state } = useSales();
  const go = (e: React.MouseEvent, href: string) => {
    if (!e.metaKey && !e.ctrlKey && !e.shiftKey) {
      e.preventDefault();
      navigate(href);
    }
  };
  const first = useRef(true);
  useEffect(() => {
    const t = window.setTimeout(async () => {
      try {
        setP(await campaignsApi.previewAudience(a));
        setErr("");
      } catch (e) {
        setErr(errorText(e));
      }
      if (!first.current && editable) {
        await onSave(a);
      }
      first.current = false;
    }, first.current ? 0 : 500);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [JSON.stringify(a)]);
  const set = (patch: Partial<Audience>) => setA((x) => clean({ ...x, ...patch }));
  const skippedTotal = p ? Object.values(p.skipped_by).reduce((n, x) => n + (x ?? 0), 0) : 0;
  const all = p ? p.total + skippedTotal : 0;
  const providers = p ? Object.entries(p.providers).sort((x, y) => y[1] - x[1]) : [];
  return (
    <div className="cm-audience">
      <section className="fm-card cm-aud-rules">
        <h2 className="fm-h2">Who gets it</h2>
        <div className="fm-row">
          <span className="fm-label">Segments</span>
          <MultiSelect label="Segments" disabled={!editable} value={a.segments ?? []} placeholder="No segment" options={SEGMENTS.map((s) => ({ value: s, label: segLabel(s) }))} onChange={(v) => set({ segments: v })} />
        </div>
        <div className="fm-row">
          <span className="fm-label">Tags</span>
          <MultiSelect label="Tags" disabled={!editable} value={a.tags ?? []} placeholder="No tag" options={(a.tags ?? []).map((t) => ({ value: t, label: t }))} onCreate={(t) => set({ tags: [...(a.tags ?? []), t.trim()] })} onChange={(v) => set({ tags: v })} />
        </div>
        <div className="fm-row">
          <span className="fm-label">Sent a form</span>
          <MultiSelect label="Forms" disabled={!editable} value={a.form_ids ?? []} placeholder="No form" options={(forms.data ?? []).map((f) => ({ value: f.id, label: f.title }))} onChange={(v) => set({ form_ids: v })} />
        </div>
        <label className="fm-check">
          <input type="checkbox" disabled={!editable} checked={consentRequired(a)} onChange={(e) => set({ require_consent: e.target.checked })} />
          <span>Only people who agreed to marketing mail through a form</span>
        </label>
        {!consentRequired(a) && <p className="fm-hint">Without this, the email still goes only to people with a recorded consent or a customer contract, so use it for a service notice and not for marketing.</p>}
        <label className="fm-check">
          <input
            type="checkbox"
            disabled={!editable || !state.can_admin}
            checked={!!a.legitimate_interest}
            onChange={(e) => set({ legitimate_interest: e.target.checked })}
            title={state.can_admin ? undefined : "Only an admin decides this"}
          />
          <span>Also mail people with a legitimate interest (business relationship)</span>
        </label>
        {a.legitimate_interest && <p className="fm-hint">Their footer says they get the email because of their business relationship with us, and how to stop it.</p>}
        {(a.person_ids?.length ?? 0) > 0 && <p className="fm-hint">Plus {count(a.person_ids?.length ?? 0, "person")} chosen one by one.</p>}
        <p className="fm-hint">A person in any chosen segment, with any chosen tag or who sent any chosen form gets the email once.</p>
      </section>
      <section className="fm-card cm-aud-result" aria-live="polite">
        {err && <p className="ui-danger-text">The audience could not be counted: {err}</p>}
        {!p && !err && <Skeleton shape="text" count={4} />}
        {p && (
          <>
            <p className="cm-big ui-tnum">
              {p.total} <span className="fm-muted">{p.total === 1 ? "recipient" : "recipients"}</span>
            </p>
            {p.days.length > 1 && <p className="fm-hint">The warm-up sends it over {p.days.length} days: {p.days.join(", ")}.</p>}
            {all > 0 && (
              <div className="cm-waterfall" role="list" aria-label="Who is left out">
                <div className="cm-wf-row" role="listitem">
                  <span>Matched the rules</span>
                  <span className="ui-tnum">{all}</span>
                  <span className="cm-wf-bar">
                    <span style={{ width: "100%" }} />
                  </span>
                </div>
                {SKIP_ORDER.filter((r) => p.skipped_by[r]).map((r) => (
                  <div key={r} className="cm-wf-row cm-wf-out" role="listitem">
                    <button type="button" className="ui-link-btn" onClick={() => setShowSkipped(showSkipped === r ? null : r)} aria-expanded={showSkipped === r}>
                      Left out: {SKIP_LABEL[r]}
                    </button>
                    <span className="ui-tnum">−{p.skipped_by[r]}</span>
                    <span className="cm-wf-bar">
                      <span style={{ width: `${((p.skipped_by[r] ?? 0) / all) * 100}%` }} />
                    </span>
                  </div>
                ))}
                <div className="cm-wf-row cm-wf-total" role="listitem">
                  <span>Will get it</span>
                  <span className="ui-tnum">{p.total}</span>
                  <span className="cm-wf-bar">
                    <span style={{ width: `${(p.total / all) * 100}%` }} />
                  </span>
                </div>
              </div>
            )}
            {showSkipped && (
              <ul className="cm-skipped">
                {p.skipped
                  .filter((s) => s.reason === showSkipped)
                  .slice(0, 100)
                  .map((s) => (
                    <li key={s.person_id + (s.email ?? "")}>
                      <a href={personHref(s.person_id)} onClick={(e) => go(e, personHref(s.person_id))}>
                        {s.name || s.email || "A person without a name"}
                      </a>
                      {s.name && s.email && <span className="fm-muted"> · {s.email}</span>}
                      {s.detail && <span className="fm-muted"> · {s.detail}</span>}
                    </li>
                  ))}
              </ul>
            )}
            {showSkipped && (p.skipped_by[showSkipped as SkipReason] ?? 0) > 100 && (
              <p className="fm-hint">The list shows the first 100 of {count(p.skipped_by[showSkipped as SkipReason] ?? 0, "person")} left out for this reason.</p>
            )}
            {providers.length > 0 && (
              <p className="fm-hint">
                Mail providers: {providers.map(([k, n]) => `${k} ${n}`).join(", ")}.
              </p>
            )}
            {p.recipients.length > 0 && (
              <table className="fm-table cm-recips">
                <thead>
                  <tr>
                    <th className="ui-micro">Name</th>
                    <th className="ui-micro">Email</th>
                  </tr>
                </thead>
                <tbody>
                  {p.recipients.slice(0, 50).map((r) => (
                    <tr key={r.person_id}>
                      <td>{r.name}</td>
                      <td className="fm-muted">{r.email}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {p.recipients.length > 50 && <p className="fm-hint">And {p.recipients.length - 50} more.</p>}
            {p.total === 0 && all === 0 && <p className="fm-muted">Choose a segment, a tag or a form to select people.</p>}
          </>
        )}
      </section>
    </div>
  );
}

function clean(a: Audience): Audience {
  const out: Audience = {};
  if (a.segments?.length) {
    out.segments = a.segments;
  }
  if (a.tags?.length) {
    out.tags = a.tags;
  }
  if (a.person_ids?.length) {
    out.person_ids = a.person_ids;
  }
  if (a.form_ids?.length) {
    out.form_ids = a.form_ids;
  }
  // The server reads an absent require_consent as true: the choice is
  // always sent as it is.
  out.require_consent = a.require_consent !== false;
  if (a.legitimate_interest) {
    out.legitimate_interest = true;
  }
  return out;
}

// ---- check and send ----

function SendTab({ c, senders, me, onCampaign, reload }: { c: Campaign; senders: Sender[]; me: string; onCampaign: (c: Campaign) => void; reload: () => void }) {
  const { setQuery, canWrite, navigate, state } = useSales();
  const toast = useToast();
  const lint = useLoad<CampaignCheck>(() => campaignsApi.lint(c.id), [c.id, c.updated_at]);
  const aud = useLoad(() => campaignsApi.campaignAudience(c.id), [c.id, c.updated_at]);
  const dlv = useLoad<Deliverability>(() => campaignsApi.deliverability(), []);
  const [to, setTo] = useState("");
  const [testRes, setTestRes] = useState<TestSendResult[] | null>(null);
  const [testing, setTesting] = useState(false);
  const [mode, setMode] = useState<"now" | "later">("now");
  const [at, setAt] = useState(() => {
    const d = new Date(Date.now() + 3600_000);
    return `${toZoneInput(d).slice(0, 14)}00`;
  });
  const [armed, setArmed] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!armed) {
      return;
    }
    const t = window.setTimeout(() => setArmed(false), 4000);
    return () => window.clearTimeout(t);
  }, [armed]);
  const tested = c.status === "test" || !!testRes?.some((r) => !r.error);
  const allowanceLeft = dlv.data ? dlv.data.allowance - dlv.data.sent_today : 0;
  const lines: ChecklistLine[] = lint.data && aud.data ? checklist(lint.data, { recipients: aud.data.total, allowanceLeft, tested, admin: !!state.can_admin }) : [];
  const stop = blocked(lines);
  const sender = senders.find((s) => s.id === c.sender_id);

  const test = async () => {
    const xs = to
      .split(/[,\s]+/)
      .map((x) => x.trim())
      .filter(Boolean);
    if (xs.length === 0) {
      toast.toast({ tone: "error", text: "Write at least one address for the test." });
      return;
    }
    setTesting(true);
    try {
      const r = await campaignsApi.testSend(c.id, xs);
      setTestRes(r);
      reload();
    } catch (e) {
      toast.toast({ tone: "error", text: `The test was not sent: ${errorText(e)}` });
    } finally {
      setTesting(false);
    }
  };

  const schedule = async () => {
    if (!armed) {
      setArmed(true);
      return;
    }
    setArmed(false);
    setBusy(true);
    try {
      const v = await campaignsApi.schedule(c.id, mode === "later" ? fromZoneInput(at) : undefined);
      onCampaign(v);
      toast.toast({ tone: "success", text: mode === "later" ? `${c.name} is scheduled for ${when(v.scheduled_at)}.` : `${c.name} is sending; the warm-up spreads it over the coming days.` });
    } catch (e) {
      toast.toast({ tone: "error", text: `The campaign was not scheduled: ${errorText(e)}` });
      void lint.reload();
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    setBusy(true);
    try {
      onCampaign(await campaignsApi.cancel(c.id));
      toast.toast({ tone: "success", text: "The campaign is cancelled; nothing more is sent. Edit it and schedule it again when ready." });
    } catch (e) {
      toast.toast({ tone: "error", text: `The campaign was not cancelled: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };

  const fixHref = (f?: ChecklistLine["fix"]) => {
    switch (f) {
      case "subject":
      case "preheader":
      case "content":
      case "sender":
        return () => setQuery({ tab: "content" });
      case "audience":
        return () => setQuery({ tab: "audience" });
      case "setup":
        return () => navigate(campaignsHref("deliverability"));
      case "test":
        return () => document.getElementById("cm-test-to")?.focus();
      default:
        return undefined;
    }
  };

  if (c.status === "scheduled" || c.status === "sending") {
    return (
      <div className="cm-send">
        <section className="fm-card">
          <h2 className="fm-h2">{c.status === "scheduled" ? `Scheduled for ${when(c.scheduled_at)}` : "Sending"}</h2>
          <p>
            {c.stats.sent} of {c.stats.recipients} sent so far. {c.status === "sending" ? "The warm-up spreads the rest over the coming days." : "Nothing is sent before then."}
          </p>
          {canWrite && (
            <button type="button" className="ui-btn" disabled={busy} onClick={() => void cancel()}>
              Cancel the campaign
            </button>
          )}
        </section>
      </div>
    );
  }
  if (c.status === "sent") {
    return <EmptyState icon="send" text={`The campaign was sent ${when(c.sent_at)}. Its results are under Results.`} primary={{ label: "Open the results", run: () => setQuery({ tab: "results" }) }} />;
  }
  return (
    <div className="cm-send">
      <HoldBanner />
      <section className="fm-card" aria-labelledby="cm-check-h">
        <div className="fm-card-head">
          <h2 id="cm-check-h" className="fm-h2">
            Before sending
          </h2>
          <button type="button" className="ui-btn ui-btn-small" onClick={() => void Promise.all([lint.reload(), aud.reload(), dlv.reload()])}>
            Check again
          </button>
        </div>
        {(lint.error || aud.error) && <p className="ui-danger-text">The checks could not run: {(lint.error ?? aud.error)?.detail}</p>}
        {!lines.length && !lint.error && <Skeleton shape="text" count={6} />}
        <ul className="cm-checklist">
          {lines.map((l) => {
            const fix = l.state !== "pass" ? fixHref(l.fix) : undefined;
            return (
              <li key={l.id} className={`cm-check cm-check-${l.state}`}>
                <Icon name={l.state === "pass" ? "check" : l.state === "warn" ? "alert" : "x"} size={14} />
                <span className="cm-check-body">
                  <span className="cm-check-label">{l.label}</span>
                  {l.messages.map((m) => (
                    <span key={m} className="cm-check-msg">
                      {sentence(m)}
                    </span>
                  ))}
                </span>
                {fix && (
                  <button type="button" className="ui-link-btn" onClick={fix}>
                    Fix
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      </section>
      <section className="fm-card" aria-labelledby="cm-test-h">
        <h2 id="cm-test-h" className="fm-h2">
          Test send
        </h2>
        <div className="cm-test">
          <input id="cm-test-to" className="ui-input" value={to} onChange={(e) => setTo(e.target.value)} placeholder="Your address, and others separated by commas" aria-label="Test addresses" onKeyDown={(e) => e.key === "Enter" && void test()} />
          <button type="button" className="ui-btn" disabled={testing || !canWrite || !sender} onClick={() => void test()} title={sender ? undefined : "Choose the sender first"}>
            {testing ? "Sending…" : "Send the test"}
          </button>
        </div>
        <p className="fm-hint">The test goes from {sender ? `${sender.from_name} <${sender.from_email}>` : "the sender"} with the subject marked [Test]; it does not count towards the warm-up. You are signed in as {userName(me)}.</p>
        {testRes && (
          <ul className="cm-test-res">
            {testRes.map((r) => (
              <li key={r.email}>
                <StatusDot status={r.error ? "failed" : "ok"} label={r.error ? `${r.email}: ${r.error}` : `${r.email}: sent`} />
              </li>
            ))}
          </ul>
        )}
      </section>
      <SeedSection c={c} reload={reload} seedsSet={(dlv.data?.settings?.seed_addresses?.length ?? 0) > 0} />
      <section className="fm-card" aria-labelledby="cm-send-h">
        <h2 id="cm-send-h" className="fm-h2">
          Send
        </h2>
        <label className="fm-check">
          <input
            type="checkbox"
            disabled={!canWrite || busy}
            checked={!!c.click_tracking}
            onChange={async (e) => {
              const on = e.target.checked;
              try {
                onCampaign(await campaignsApi.updateCampaign(c.id, { click_tracking: on }));
              } catch (err) {
                toast.toast({ tone: "error", text: `Click tracking was not changed: ${errorText(err)}` });
              }
            }}
          />
          <span>Track link clicks: links go through our address, so each recipient's click is recorded</span>
        </label>
        <div className="fm-row">
          <Segmented label="When" value={mode} onChange={setMode} items={[{ id: "now", label: "Now" }, { id: "later", label: "At a set time" }]} />
          {mode === "later" && (
            <label className="cm-when-field">
              <input type="datetime-local" className="ui-input cm-when" value={at} onChange={(e) => setAt(e.target.value)} aria-label={`Send at, ${zoneName()}`} />
              <span className="fm-hint">{zoneName()}</span>
            </label>
          )}
        </div>
        <button
          type="button"
          className={`ui-btn ${armed ? "ui-btn-danger" : "ui-btn-primary"} cm-send-btn`}
          disabled={stop || busy || !canWrite || !lines.length}
          onClick={() => void schedule()}
          onBlur={() => setArmed(false)}
          title={stop ? "Fix the failed checks above first." : undefined}
        >
          {armed ? `Press again to send to ${count(aud.data?.total ?? 0, "person")}` : mode === "now" ? `Send to ${count(aud.data?.total ?? 0, "person")}` : `Schedule for ${withZone(when(fromZoneInput(at)))}`}
        </button>
        {stop && <p className="fm-hint ui-danger-text">Sending stays locked until every failed check passes.</p>}
      </section>
    </div>
  );
}

const SEED_LABEL: Record<string, string> = {
  sent: "Sent, no report yet",
  delivered: "Delivered",
  bounced_hard: "Bounced",
  bounced_soft: "Soft bounce",
  complained: "Marked as spam",
  failed: "Refused by the relay",
};

/** SeedSection: the campaign sent to the owner's test inboxes at the big
 *  providers, with what the relay reported for each. */
function SeedSection({ c, reload, seedsSet }: { c: Campaign; reload: () => void; seedsSet: boolean }) {
  const { canWrite, navigate } = useSales();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [seeds, setSeeds] = useState<SeedResult[]>(c.seeds ?? []);
  useEffect(() => setSeeds(c.seeds ?? []), [c.seeds]);
  // The relay reports deliveries within a minute or two: the table reads the
  // campaign again while a seed waits for its report.
  const waiting = seeds.some((x) => x.status === "sent");
  useEffect(() => {
    if (!waiting) {
      return;
    }
    const t = window.setInterval(() => !document.hidden && reload(), 15_000);
    return () => window.clearInterval(t);
  }, [waiting, reload]);
  const send = async () => {
    setBusy(true);
    try {
      const r = await campaignsApi.seedTest(c.id);
      setSeeds(r.seeds);
      reload();
    } catch (e) {
      toast.toast({ tone: "error", text: `The seed test was not sent: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="fm-card" aria-labelledby="cm-seed-h">
      <div className="fm-card-head">
        <h2 id="cm-seed-h" className="fm-h2">
          Seed inboxes
        </h2>
        <span className="ui-toolbar-gap" />
        {seedsSet ? (
          <button type="button" className="ui-btn ui-btn-small" disabled={busy || !canWrite} onClick={() => void send()}>
            {busy ? "Sending…" : "Send to seed inboxes"}
          </button>
        ) : (
          <a
            href={campaignsHref("sending")}
            className="ui-link"
            onClick={(e) => {
              e.preventDefault();
              navigate(campaignsHref("sending"));
            }}
          >
            Add seed inboxes in the sending settings
          </a>
        )}
      </div>
      <p className="fm-hint">The relay reports delivery, bounces and spam complaints; whether the email landed in the inbox or in spam you see by opening each seed inbox.</p>
      {seeds.length > 0 && (
        <table className="fm-table">
          <thead>
            <tr>
              <th className="ui-micro">Seed inbox</th>
              <th className="ui-micro">Status</th>
              <th className="ui-micro">Sent</th>
              <th className="ui-micro">Clicked</th>
            </tr>
          </thead>
          <tbody>
            {seeds.map((x) => (
              <tr key={x.email}>
                <td>{x.email}</td>
                <td>
                  <StatusDot
                    status={x.status === "delivered" ? "ok" : x.status === "sent" ? "pending" : "failed"}
                    label={`${SEED_LABEL[x.status] ?? x.status}${x.error ? `: ${x.error}` : ""}${x.event_at ? ` · ${when(x.event_at)}` : ""}`}
                  />
                </td>
                <td className="fm-muted">{when(x.sent_at)}</td>
                <td>{x.clicked ? <Icon name="check" size={14} /> : ""}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}

// ---- results ----

function ResultsTab({ c }: { c: Campaign }) {
  const [status, setStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const page = 100;
  const rec = useLoad(() => campaignsApi.recipients(c.id, { status, offset, limit: page }), [c.id, status, offset]);
  const s = c.stats;
  const tiles: [string, number, string][] = [
    ["Recipients", s.recipients, ""],
    ["Sent", s.sent, pct(s.sent, s.recipients)],
    ["Delivered", s.delivered, pct(s.delivered, s.sent)],
    ["Clicked", s.clicked, pct(s.clicked, s.delivered)],
    ["Replied", s.replied, pct(s.replied, s.delivered)],
    ["Bounced", s.bounced_hard + s.bounced_soft, pct(s.bounced_hard + s.bounced_soft, s.sent)],
    ["Complained", s.complained, pct(s.complained, s.sent)],
    ["Unsubscribed", s.unsubscribed, pct(s.unsubscribed, s.delivered)],
    ...(s.unknown ? [["May have gone", s.unknown, "not sent again"] as [string, number, string]] : []),
  ];
  return (
    <div className="cm-results">
      <div className="cm-tiles">
        {tiles.map(([k, n, p]) => (
          <div key={k} className="cm-tile">
            <span className="ui-micro">{k}</span>
            <span className="cm-tile-n ui-tnum">{n}</span>
            {p && <span className="fm-muted ui-tnum">{p}</span>}
          </div>
        ))}
      </div>
      <div className="cm-toolbar">
        <Select
          label="Status"
          value={status || null}
          clearable
          placeholder="Every status"
          options={Object.entries(RECIPIENT_LABEL).map(([value, label]) => ({ value, label }))}
          onChange={(v) => {
            setStatus(v ?? "");
            setOffset(0);
          }}
        />
        <span className="ui-toolbar-gap" />
        {rec.data && (
          <span className="fm-muted ui-tnum">
            {rec.data.total ? `${offset + 1}–${Math.min(offset + page, rec.data.total)} of ${rec.data.total}` : "No recipient"}
          </span>
        )}
        <IconButton icon="chevron-left" label="Previous page" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - page))} />
        <IconButton icon="chevron-right" label="Next page" disabled={!rec.data || offset + page >= rec.data.total} onClick={() => setOffset(offset + page)} />
      </div>
      {rec.error && <ErrorState text={`The recipients could not be loaded. ${rec.error.detail}`} onRetry={() => void rec.reload()} />}
      {!rec.data && !rec.error && <Skeleton shape="row" />}
      {rec.data && rec.data.recipients.length > 0 && (
        <table className="fm-table">
          <thead>
            <tr>
              <th className="ui-micro">Email</th>
              <th className="ui-micro">Status</th>
              <th className="ui-micro">Sent</th>
              <th className="ui-micro">Clicked</th>
              <th className="ui-micro">Replied</th>
              <th className="ui-micro">Provider</th>
            </tr>
          </thead>
          <tbody>
            {rec.data.recipients.map((r: Recipient) => (
              <tr key={r.email}>
                <td>{r.email}</td>
                <td>
                  <StatusDot status={r.status === "delivered" || r.status === "sent" ? "ok" : r.status === "queued" || r.status === "sending" || r.status === "unknown" ? "pending" : "failed"} label={`${RECIPIENT_LABEL[r.status] ?? r.status}${r.error ? `: ${r.error}` : ""}`} />
                </td>
                <td className="fm-muted">{when(r.at)}</td>
                <td>{r.clicked ? <Icon name="check" size={14} /> : ""}</td>
                <td>{r.replied ? <Icon name="check" size={14} /> : ""}</td>
                <td className="fm-muted">{r.provider}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

// ---- the sending setup ----

function SendingSetup() {
  const { state, navigate } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const dlv = useLoad(() => campaignsApi.deliverability(), []);
  const senders = useLoad(() => campaignsApi.senders(), []);
  const [checking, setChecking] = useState(false);
  const [editing, setEditing] = useState<Sender | null>(null);

  const refresh = useCallback(
    async (force: boolean) => {
      setChecking(force);
      try {
        const d = await campaignsApi.deliverability(force);
        dlv.set(() => d);
      } catch (e) {
        if (force) {
          toast.toast({ tone: "error", text: `The DNS check did not run: ${errorText(e)}` });
        }
      } finally {
        setChecking(false);
      }
    },
    [dlv, toast],
  );
  // DNS changes take minutes to show: the page checks again every 30 seconds.
  useEffect(() => {
    const t = window.setInterval(() => !document.hidden && void refresh(false), 30_000);
    return () => window.clearInterval(t);
  }, [refresh]);

  const removeSender = async (s: Sender) => {
    try {
      await campaignsApi.deleteSender(s.id);
      senders.set((xs) => xs.filter((x) => x.id !== s.id));
      toast.change(`${s.from_email} removed`, async () => {
        await campaignsApi.putSender({ ...s, id: "" });
        await senders.reload();
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The sender was not removed: ${errorText(e)}` });
    }
  };

  if (dlv.error && !dlv.data) {
    return <ErrorState text={`The sending setup could not be loaded. ${dlv.error.detail}`} code={dlv.error.code} details={dlv.error.debug || dlv.error.raw} onRetry={() => void dlv.reload()} />;
  }
  if (!dlv.data) {
    return <Skeleton shape="text" count={8} />;
  }
  const d = dlv.data;
  const rows = dnsRows(d.checks);
  const dns = dnsSummary(d.checks, d.blocking_checks);
  const records = rows.filter((r) => r.check.record).map((r) => ({ type: r.type, name: r.name, value: r.value }));
  const other = d.checks.filter((c) => !c.record && !c.found);
  const download = () => {
    const blob = new Blob([zoneFile(records, d.sending_domain)], { type: "text/plain" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${d.sending_domain}.zone`;
    a.click();
    URL.revokeObjectURL(a.href);
  };
  const stepState = (ok: boolean, started: boolean) => (ok ? "done" : started ? "doing" : "todo");
  const senderOK = (senders.data ?? []).some((s) => s.from_email.endsWith(`@${d.sending_domain}`) && s.postal_address);
  return (
    <div className="cm-setup">
      <ol className="cm-wizard" aria-label="Steps">
        <li className={`cm-step cm-step-${stepState(senderOK, (senders.data?.length ?? 0) > 0)}`}>Sender</li>
        <li className={`cm-step cm-step-${stepState(dns.failing === 0 && dns.total > 0, dns.passing > 0)}`}>DNS records</li>
        <li className={`cm-step cm-step-${stepState(d.relay, false)}`}>Relay</li>
        <li className={`cm-step cm-step-${stepState(!d.blocking && (d.history?.length ?? 0) > 0, !d.blocking)}`}>Warm-up</li>
      </ol>

      <section className="fm-card" aria-labelledby="cm-sd-h">
        <div className="fm-card-head">
          <h2 id="cm-sd-h" className="fm-h2">
            1. Senders
          </h2>
          {admin && (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setEditing({ id: "", from_name: "", from_email: `@${d.sending_domain}`, postal_address: "" })}>
              <Icon name="plus" size={14} /> Add a sender
            </button>
          )}
        </div>
        <p className="fm-hint">
          Campaigns go from the subdomain {d.sending_domain}, so complaints about newsletters do not touch the mail of {d.main_domain}. Each sender needs a postal address for the footer, as the law asks.
        </p>
        {senders.data?.length === 0 && <p className="fm-muted">No sender is set up yet.</p>}
        <ul className="cm-senders">
          {(senders.data ?? []).map((s) => {
            const onDomain = s.from_email.endsWith(`@${d.sending_domain}`);
            return (
              <li key={s.id}>
                <span className="cm-sender-name">
                  {s.from_name} &lt;{s.from_email}&gt;
                </span>
                {!onDomain && <Badge tone="danger">Not on {d.sending_domain}</Badge>}
                {s.reply_to && <span className="fm-muted">replies to {s.reply_to}</span>}
                <span className="ui-toolbar-gap" />
                {admin && (
                  <>
                    <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setEditing(s)}>
                      Edit
                    </button>
                    <IconButton icon="trash" label={`Remove ${s.from_email}`} size={14} onClick={() => void removeSender(s)} />
                  </>
                )}
              </li>
            );
          })}
        </ul>
      </section>

      <section className="fm-card" aria-labelledby="cm-dns-h">
        <div className="fm-card-head">
          <h2 id="cm-dns-h" className="fm-h2">
            2. DNS records of {d.sending_domain}
          </h2>
          <span className="fm-muted ui-tnum">
            {dns.passing} of {dns.total} checks pass{dns.failing ? `, ${dns.failing} ${dns.failing === 1 ? "blocks" : "block"} sending` : ""} · checked {withZone(when(d.checked_at))}
          </span>
          <span className="ui-toolbar-gap" />
          <CopyButton text={records.map((r) => `${r.name}\t${r.type}\t${r.value}`).join("\n")} label="Copy all" />
          <button type="button" className="ui-btn ui-btn-small" onClick={download}>
            <Icon name="file" size={14} /> Zone file
          </button>
          <button type="button" className="ui-btn ui-btn-small" disabled={checking} onClick={() => void refresh(true)}>
            {checking ? "Checking…" : "Check now"}
          </button>
        </div>
        <p className="fm-hint">Add these records at the DNS provider of {d.main_domain}. The page checks them every 30 seconds; new records take from a few minutes to an hour to appear.</p>
        <table className="fm-table cm-dns">
          <thead>
            <tr>
              <th className="ui-micro">State</th>
              <th className="ui-micro">Type</th>
              <th className="ui-micro">Name</th>
              <th className="ui-micro">Value</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={`${r.type}|${r.name}|${r.value}`}>
                <td>
                  <StatusDot status={r.state === "ok" ? "ok" : r.state === "pending" ? "pending" : "failed"} label={r.state === "ok" ? "Verified" : r.state === "pending" ? "Not found yet" : "Wrong value"} />
                </td>
                <td>
                  <code>{r.type}</code>
                </td>
                <td>
                  <CopyField value={r.name} what={`the ${r.type} name`} />
                </td>
                <td>
                  <CopyField value={r.value} what={`the ${r.type} value`} />
                  {r.state === "wrong" && r.found && <span className="cm-found">Found instead: {r.found}</span>}
                  {r.state !== "ok" && <span className="fm-hint">{r.check.explanation}</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {other.length > 0 && (
          <ul className="cm-other-checks">
            {other.map((c) => (
              <li key={c.id}>
                <StatusDot status={c.status === "ok" ? "ok" : c.status === "warn" ? "pending" : "failed"} word={c.status === "ok" ? "Passed" : c.status === "warn" ? "Warning" : "Failed"} label={c.title} />
                {c.status !== "ok" && <span className="fm-hint">{c.explanation}</span>}
                {c.id === "dkim" && c.status === "fail" && (
                  <a
                    href={campaignsHref("sending")}
                    className="ui-link"
                    onClick={(e) => {
                      e.preventDefault();
                      navigate(campaignsHref("sending"));
                    }}
                  >
                    Enter the DKIM selector
                  </a>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="fm-card" aria-labelledby="cm-relay-h">
        <h2 id="cm-relay-h" className="fm-h2">
          3. Relay
        </h2>
        <p>
          <StatusDot status={d.relay ? "ok" : "failed"} label={d.relay ? "A relay is connected for campaign mail." : "No relay is connected; campaigns cannot be sent."} />
        </p>
        <p>
          <StatusDot status={d.bounce_hook ? "ok" : "pending"} label={d.bounce_hook ? "Bounces and complaints come back and update the suppression list." : "Bounces and complaints do not come back yet; connect the relay's notifications to the bounce address."} />
        </p>
        {!d.relay && <p className="fm-hint">The relay is set on the server with the campaign relay settings; once it is there, this line turns green.</p>}
      </section>

      <section className="fm-card" aria-labelledby="cm-ramp-h">
        <h2 id="cm-ramp-h" className="fm-h2">
          4. Warm-up
        </h2>
        <RampChart d={d} />
      </section>

      {editing && <SenderDialog sender={editing} domain={d.sending_domain} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); void senders.reload(); void refresh(false); }} />}
    </div>
  );
}

export function RampChart({ d }: { d: Deliverability }) {
  const plan = rampPlan(d.allowance, d.ramp, 14);
  const hist = (d.history ?? []).slice(-14);
  const r = rates(hist);
  const max = Math.max(...plan, ...hist.map((h) => h.sent), 1);
  const W = 560;
  const H = 160;
  const bw = W / 14 - 6;
  return (
    <div className="cm-ramp">
      <p>
        Today the warm-up allows {count(d.allowance, "email")}; {formatNumber(d.sent_today)} {noun(d.sent_today, "is", "are")} sent. Each clean day grows the allowance {d.ramp.growth}×{d.ramp.max ? ` up to ${d.ramp.max}` : ""}; a bounce rate over {(d.ramp.max_bounce_rate * 100).toFixed(1)}% or complaints over {(d.ramp.max_complaint_rate * 100).toFixed(2)}% hold it.
      </p>
      <svg viewBox={`0 -18 ${W} ${H + 42}`} className="cm-ramp-svg" role="img" aria-label={`The allowance for the next 14 days if every day stays clean: ${plan.join(", ")}`}>
        {plan.map((n, i) => {
          const h = (n / max) * H;
          return (
            <g key={i}>
              <rect x={i * (bw + 6)} y={H - h} width={bw} height={h} rx={3} className={i === 0 ? "cm-ramp-today" : "cm-ramp-plan"} />
              <text x={i * (bw + 6) + bw / 2} y={H + 16} textAnchor="middle" className="cm-ramp-label">
                {i === 0 ? "today" : `+${i}`}
              </text>
              <text x={i * (bw + 6) + bw / 2} y={H - h - 4} textAnchor="middle" className="cm-ramp-n">
                {n}
              </text>
            </g>
          );
        })}
      </svg>
      {hist.length > 0 ? (
        <p className="fm-hint ui-tnum">
          The last {hist.length} days: {hist.reduce((n, h) => n + h.sent, 0)} sent, bounce rate {(r.bounce * 100).toFixed(1)}%, complaint rate {(r.complaint * 100).toFixed(2)}%. {d.suppressed} addresses are suppressed.
        </p>
      ) : (
        <p className="fm-hint">Nothing has been sent yet, so the warm-up starts at {d.ramp.start} a day.</p>
      )}
    </div>
  );
}

function SenderDialog({ sender, domain, onClose, onSaved }: { sender: Sender; domain: string; onClose: () => void; onSaved: () => void }) {
  const [s, setS] = useState(sender);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const onDomain = s.from_email.endsWith(`@${domain}`) && s.from_email.length > domain.length + 1;
  const save = async () => {
    if (!s.from_name.trim() || !onDomain || !s.postal_address.trim()) {
      setErr(!onDomain ? `The address must be on ${domain}, such as news@${domain}.` : "Fill in the name and the postal address.");
      return;
    }
    setBusy(true);
    try {
      await campaignsApi.putSender({ ...s, reply_to: s.reply_to || undefined });
      onSaved();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={sender.id ? "Edit the sender" : "Add a sender"}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void save()}>
            Save
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="fm-field">
          <span className="fm-label">Name recipients see</span>
          <input className="ui-input" data-autofocus value={s.from_name} onChange={(e) => setS({ ...s, from_name: e.target.value })} placeholder="The Ænix newsletter" />
        </label>
        <label className="fm-field">
          <span className="fm-label">Address</span>
          <input className={`ui-input${s.from_email && !onDomain ? " ui-invalid" : ""}`} value={s.from_email} onChange={(e) => setS({ ...s, from_email: e.target.value.trim() })} />
        </label>
        <label className="fm-field">
          <span className="fm-label">Replies go to</span>
          <input className="ui-input" value={s.reply_to ?? ""} onChange={(e) => setS({ ...s, reply_to: e.target.value.trim() })} placeholder="The same address" />
        </label>
        <label className="fm-field">
          <span className="fm-label">Postal address for the footer</span>
          <textarea className="ui-input fm-textarea" rows={2} value={s.postal_address} onChange={(e) => setS({ ...s, postal_address: e.target.value })} />
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

// ---- suppressions ----

function Suppressions() {
  const toast = useToast();
  const { state } = useSales();
  const admin = !!state.can_admin;
  const list = useLoad(() => campaignsApi.suppressions(), []);
  const [q, setQ] = useState("");
  const [view, setView] = useState<SuppressionView>("active");
  const [add, setAdd] = useState("");
  const [removing, setRemoving] = useState<Suppression | null>(null);
  const rows = suppressionRows(list.data ?? [], view, q);
  const suppress = async () => {
    const email = add.trim().toLowerCase();
    if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) {
      toast.toast({ tone: "error", text: `${email || "That"} is not an email address.` });
      return;
    }
    try {
      await campaignsApi.suppress(email);
      await list.reload();
      setAdd("");
      toast.toast({ tone: "success", text: `${email} will get no campaign or sequence email.` });
    } catch (e) {
      toast.toast({ tone: "error", text: `${email} was not added: ${errorText(e)}` });
    }
  };
  const history = (list.data ?? []).filter((s) => s.removed).length;
  return (
    <div className="cm-supp">
      <div className="cm-toolbar">
        <Segmented
          label="Entries"
          value={view}
          onChange={setView}
          items={[
            { id: "active", label: "Active" },
            { id: "history", label: history ? `History (${history})` : "History" },
          ]}
        />
        <label className="ui-search-inline">
          <Icon name="search" size={14} />
          <input className="ui-input-bare" placeholder="Find an address" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Find an address" />
        </label>
        <span className="ui-toolbar-gap" />
        {admin && (
          <>
            <input className="ui-input cm-supp-add" value={add} onChange={(e) => setAdd(e.target.value)} placeholder="name@example.com" aria-label="Address to suppress" onKeyDown={(e) => e.key === "Enter" && void suppress()} />
            <button type="button" className="ui-btn" onClick={() => void suppress()}>
              Suppress
            </button>
          </>
        )}
      </div>
      <p className="fm-hint">
        {view === "active"
          ? "Suppressed addresses get no campaign and no sequence email, whatever the audience says. Unsubscribes, bounces, complaints and replies that ask to stop land here by themselves."
          : "Removed entries stay here as a record of who removed them, when and why."}
      </p>
      {list.error && <ErrorState text={`The list could not be loaded. ${list.error.detail}`} onRetry={() => void list.reload()} />}
      {!list.data && !list.error && <Skeleton shape="row" />}
      {list.data && rows.length === 0 && <EmptyState icon="mail" text={view === "active" ? (q ? "No suppressed address matches." : "No address is suppressed.") : "Nothing was removed from the list."} />}
      {rows.length > 0 && (
        <table className="fm-table">
          <thead>
            <tr>
              <th className="ui-micro">Address</th>
              <th className="ui-micro">Reason</th>
              <th className="ui-micro">Since</th>
              <th className="ui-micro">Source</th>
              {view === "history" ? <th className="ui-micro">Removed</th> : <th aria-label="Actions" />}
            </tr>
          </thead>
          <tbody>
            {rows.map((s) => (
              <tr key={`${s.email || s.hash}|${s.at}`}>
                <td>{s.email || <span className="fm-muted" title={s.hash}>Erased person ({(s.hash ?? "").slice(0, 10)}…)</span>}</td>
                <td>
                  {SUPPRESSION_REASON[s.reason] ?? s.reason}
                  {s.note && <span className="fm-hint">{s.note}</span>}
                </td>
                <td className="fm-muted">{when(s.at)}</td>
                <td className="fm-muted">{s.source}</td>
                {view === "history" ? (
                  <td className="fm-muted">{s.removed && `${when(s.removed.at)} by ${s.removed.by}: ${s.removed.reason}`}</td>
                ) : (
                  <td>
                    {admin && removable(s) && (
                      <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setRemoving(s)}>
                        Remove
                      </button>
                    )}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {removing && (
        <RemoveSuppressionDialog
          s={removing}
          onClose={() => setRemoving(null)}
          onDone={async () => {
            setRemoving(null);
            await list.reload();
            toast.toast({ tone: "success", text: `${removing.email} can get email again; the entry stays in History.` });
          }}
        />
      )}
    </div>
  );
}

function RemoveSuppressionDialog({ s, onClose, onDone }: { s: Suppression; onClose: () => void; onDone: () => void }) {
  const [reason, setReason] = useState("");
  const [sure, setSure] = useState(false);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const personsWord = s.reason === "unsubscribed" || s.reason === "complaint" || s.reason === "reply_opt_out";
  const save = async () => {
    if (!reason.trim() || !sure) {
      setErr("Write why the address may get email again, and confirm.");
      return;
    }
    setBusy(true);
    try {
      await campaignsApi.unsuppress(s.email, reason.trim());
      onDone();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Remove ${s.email} from the list`}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-danger" disabled={busy || !reason.trim() || !sure} onClick={() => void save()}>
            Remove
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <p>
          {SUPPRESSION_REASON[s.reason] ?? s.reason} on {when(s.at)}
          {s.source ? `, from ${s.source}` : ""}.
          {personsWord ? " The person asked not to be mailed: remove the entry only when they subscribed again." : ""}
        </p>
        <label className="fm-field">
          <span className="fm-label">Why the address may get email again</span>
          <textarea className="ui-input fm-textarea" rows={3} data-autofocus value={reason} onChange={(e) => setReason(e.target.value)} placeholder="They subscribed again through the form on 12 December" />
        </label>
        <label className="fm-check">
          <input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} />
          <span>I confirm that this address may get campaign and sequence email again</span>
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
