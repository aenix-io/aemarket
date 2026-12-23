// Forms (crm-ux.md section 9): the list of forms with their language
// variants, submission counts and an active switch; one form's workspace
// with the builder, its settings, the embed code, its submissions and, for
// a call for papers, the review.

import { usePageTitle } from "../ui/AppShell";
import { useCreateCommand } from "./commands";
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { sectionHref, type Route } from "../routes";
import {
  Badge,
  Chip,
  CopyField,
  CopyButton,
  EmptyState,
  ErrorState,
  Icon,
  Modal,
  MultiSelect,
  Segmented,
  Select,
  Skeleton,
  Tabs,
  useShortcut,
  useToast,
  type Option,
} from "../ui";
import { formsApi, type Form, type FormView, type Submission } from "./formsApi";
import type { CRMConfig } from "./types";
import { aoeInput, BLIND_TEXT, CONFLICT_TEXT, embedSnippet, REVIEWER_ROLE_TEXT, emptyForm, notifyProblem, parseProblems, problemCount, RECEIPT_TEXT, sameForm, slugOf, styleSnippet, STYLE_VARS, type FormProblems } from "./formlogic";
import { errorText, useLoad } from "./useLoad";

import "./forms.css";
import { count, formatDateTime } from "../ui/format";
import { HelpTip } from "../HelpTip";

const FormBuilder = lazy(() => import("./FormBuilder"));
const Submissions = lazy(() => import("./Submissions"));
const CfpReview = lazy(() => import("./CfpReview"));
const ImportProposals = lazy(() => import("./ProposalDialogs").then((m) => ({ default: m.ImportProposals })));

export function formHref(id: string, tab?: string, extra: Record<string, string> = {}): string {
  return sectionHref("forms", undefined, id, { ...(tab ? { tab } : {}), ...extra });
}

const LANG_LABEL: Record<string, string> = { en: "EN", de: "DE", ru: "RU", fr: "FR", es: "ES", uz: "UZ", kk: "KK" };

/** baseSlug: the slug a language variant shares with its siblings (demo-de → demo). */
export function baseSlug(slug: string): string {
  return slug.replace(/-(en|de|ru|fr|es|uz|kk)$/, "");
}

export default function Forms({ route }: { route: Route }) {
  if (route.id) {
    return <FormWorkspace key={route.id} id={route.id} route={route} />;
  }
  if (route.sub === "submissions") {
    return <AllSubmissions route={route} />;
  }
  if (route.sub === "review") {
    return <ReviewHome route={route} />;
  }
  return <FormsList />;
}

// ---- the section's Submissions and CFP review tabs ----

function AllSubmissions({ route }: { route: Route }) {
  const forms = useLoad(() => formsApi.forms(), []);
  const form = forms.data?.find((f) => f.id === route.query.form) ?? null;
  return (
    <div className="sales-page fm-page" data-fb="forms.submissions">
      <header className="fm-head">
        <h1 className="fm-h1">Submissions</h1>
      </header>
      {forms.error && !forms.data && <ErrorState text={`The forms could not be loaded. ${forms.error.detail}`} code={forms.error.code} details={forms.error.debug || forms.error.raw} onRetry={() => void forms.reload()} />}
      {!forms.data && !forms.error && <Skeleton shape="row" columns={6} />}
      {forms.data && (
        <Suspense fallback={<Skeleton shape="row" />}>
          <Submissions key={form?.id ?? "all"} form={form} forms={forms.data} route={route} />
        </Suspense>
      )}
    </div>
  );
}

function ReviewHome({ route }: { route: Route }) {
  const { state, setQuery, navigate } = useSales();
  // A reviewer reads only the forms naming them, not the CRM's settings.
  const reviewer = state.role === "reviewer";
  const forms = useLoad(() => formsApi.forms(), []);
  const config = useLoad(() => (reviewer ? Promise.resolve(undefined) : formsApi.config().then((v) => v.config)), [reviewer]);
  const review = (forms.data ?? []).filter((f) => f.review);
  const form = review.find((f) => f.id === route.query.form) ?? review[0];
  return (
    <div className="sales-page fm-page" data-fb="forms.review">
      <header className="fm-head">
        <h1 className="fm-h1">CFP review</h1>
        {review.length > 1 && form && (
          <Select label="Call for papers" value={form.id} options={review.map((f) => ({ value: f.id, label: f.title }))} onChange={(v) => v && setQuery({ form: v, sub: undefined, mode: undefined })} />
        )}
        {review.length === 1 && form && <span className="fm-muted">{form.title}</span>}
        <span className="ui-toolbar-gap" />
        {form && !reviewer && (
          <a
            className="ui-btn ui-btn-small"
            href={formHref(form.id, "settings")}
            onClick={(e) => {
              e.preventDefault();
              navigate(formHref(form.id, "settings"));
            }}
          >
            Open the form
          </a>
        )}
      </header>
      {forms.error && !forms.data && <ErrorState text={`The forms could not be loaded. ${forms.error.detail}`} code={forms.error.code} details={forms.error.debug || forms.error.raw} onRetry={() => void forms.reload()} />}
      {!forms.data && !forms.error && <Skeleton shape="text" count={6} />}
      {forms.data && review.length === 0 && reviewer && <EmptyState icon="star" text="No call for papers lists you among its reviewers yet." />}
      {forms.data && review.length === 0 && !reviewer && (
        <EmptyState icon="star" text="No form is scored by a program committee. Open a call for papers among the forms and switch on scoring in its Settings." primary={{ label: "Open the forms", run: () => navigate(sectionHref("forms")) }} />
      )}
      {form && (
        <Suspense fallback={<Skeleton shape="text" />}>
          <CfpReview key={form.id} form={form} route={route} config={config.data} />
        </Suspense>
      )}
    </div>
  );
}

// ---- the list ----

interface FormGroup {
  base: string;
  forms: FormView[];
}

function FormsList() {
  const { navigate, state, route, setQuery } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const forms = useLoad(() => formsApi.forms(), []);
  const config = useLoad(() => formsApi.config().then((v) => v.config), []);
  const [creating, setCreating] = useState(false);
  const [cursor, setCursor] = useState(0);
  const q = route.query.q ?? "";
  const groups = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const by = new Map<string, FormGroup>();
    for (const f of forms.data ?? []) {
      if (needle && !`${f.title} ${f.slug}`.toLowerCase().includes(needle)) {
        continue;
      }
      const b = baseSlug(f.slug);
      const g = by.get(b) ?? { base: b, forms: [] };
      g.forms.push(f);
      by.set(b, g);
    }
    for (const g of by.values()) {
      g.forms.sort((a, b) => (a.slug === g.base ? -1 : b.slug === g.base ? 1 : a.slug < b.slug ? -1 : 1));
    }
    return [...by.values()];
  }, [forms.data, q]);

  useShortcut("j", () => setCursor((c) => Math.min(c + 1, groups.length - 1)), { label: "Next form", group: "Forms" });
  useShortcut("k", () => setCursor((c) => Math.max(c - 1, 0)), { label: "Previous form", group: "Forms" });
  useShortcut("enter", () => groups[cursor] && navigate(formHref(groups[cursor].forms[0].id)), { label: "Open the form", group: "Forms" });
  useCreateCommand("form", "New form", () => setCreating(true), admin, "form");

  const toggle = async (f: FormView) => {
    const next = !f.active;
    forms.set((fs) => fs.map((x) => (x.id === f.id ? { ...x, active: next } : x)));
    try {
      await formsApi.saveForm(f.id, { ...f, active: next });
      toast.change(`${f.title} ${next ? "is live" : "is switched off"}`, async () => {
        await formsApi.saveForm(f.id, { ...f, active: !next });
        await forms.reload();
      });
    } catch (e) {
      forms.set((fs) => fs.map((x) => (x.id === f.id ? { ...x, active: !next } : x)));
      toast.toast({ tone: "error", text: `${f.title} was not ${next ? "switched on" : "switched off"}: ${errorText(e)}`, actions: [{ label: "Retry", run: () => void toggle(f) }] });
    }
  };

  const pipelines = new Map((config.data?.pipelines ?? []).map((p) => [p.id, p]));
  const targetText = (f: FormView) => {
    if (f.target.kind === "none") {
      return "Kept as submissions";
    }
    const p = f.target.pipeline_id ? pipelines.get(f.target.pipeline_id) : undefined;
    const st = p?.stages.find((s) => s.id === f.target.stage_id);
    return f.target.kind === "lead" ? `Lead${p ? ` for ${p.name}` : ""}` : `Deal in ${p?.name ?? "a pipeline"}${st ? ` › ${st.name}` : ""}`;
  };

  return (
    <div className="sales-page fm-page" data-fb="forms.list">
      <header className="fm-head">
        <h1 className="fm-h1">Forms</h1>
        {forms.data && <span className="fm-count ui-tnum">{forms.data.length}</span>}
        <label className="ui-search-inline fm-search">
          <Icon name="search" size={14} />
          <input className="ui-input-bare" placeholder="Find a form" value={q} onChange={(e) => setQuery({ q: e.target.value || undefined })} aria-label="Find a form" />
        </label>
        <span className="ui-toolbar-gap" />
        {admin && (
          <button type="button" className="ui-btn ui-btn-primary" onClick={() => setCreating(true)} title="New form (C)">
            <Icon name="plus" size={14} /> New form
          </button>
        )}
      </header>
      {forms.error && !forms.data && <ErrorState text={`The forms could not be loaded. ${forms.error.detail}`} code={forms.error.code} details={forms.error.debug || forms.error.raw} onRetry={() => void forms.reload()} />}
      {!forms.data && !forms.error && <Skeleton shape="row" columns={6} />}
      {forms.data && forms.data.length === 0 && (
        <EmptyState icon="form" text="There are no forms yet. A form on a site creates people, companies and deals from what visitors send." primary={admin ? { label: "New form", run: () => setCreating(true) } : undefined} />
      )}
      {forms.data && forms.data.length > 0 && groups.length === 0 && <EmptyState icon="search" text={`No form is called "${q}".`} secondary={{ label: "Clear the search", run: () => setQuery({ q: undefined }) }} />}
      {groups.length > 0 && (
        <table className="fm-table">
          <thead>
            <tr>
              <th className="ui-micro">Form</th>
              <th className="ui-micro">Languages and status</th>
              <th className="ui-micro">Creates</th>
              <th className="ui-micro fm-num">Submissions</th>
              <th className="ui-micro fm-num">New</th>
              <th className="ui-micro fm-num">Spam</th>
            </tr>
          </thead>
          <tbody>
            {groups.map((g, i) => {
              const main = g.forms[0];
              const sum = (k: "submissions" | "new" | "spam") => g.forms.reduce((n, f) => n + f[k], 0);
              return (
                <tr key={g.base} className={i === cursor ? "fm-row-on" : undefined} onMouseEnter={() => setCursor(i)}>
                  <td>
                    <a
                      href={formHref(main.id)}
                      className="fm-title"
                      onClick={(e) => {
                        if (!e.metaKey && !e.ctrlKey && e.button === 0) {
                          e.preventDefault();
                          navigate(formHref(main.id));
                        }
                      }}
                    >
                      {main.title}
                    </a>
                    <span className="fm-slug">/f/{g.base}</span>
                    {main.review && <Badge tone="accent">Review</Badge>}
                  </td>
                  <td>
                    <span className="fm-variants">
                      {g.forms.map((f) => (
                        <span key={f.id} className="fm-variant">
                          <a
                            href={formHref(f.id)}
                            className="fm-lang"
                            title={f.title}
                            onClick={(e) => {
                              if (!e.metaKey && !e.ctrlKey && e.button === 0) {
                                e.preventDefault();
                                navigate(formHref(f.id));
                              }
                            }}
                          >
                            {LANG_LABEL[f.language ?? "en"] ?? (f.language ?? "en").toUpperCase()}
                          </a>
                          <Switch on={f.active} label={`${f.title}: ${f.active ? "live" : "off"}`} disabled={!admin} disabledWhy="Only admins switch forms on and off." onChange={() => void toggle(f)} />
                        </span>
                      ))}
                    </span>
                  </td>
                  <td className="fm-muted">{targetText(main)}</td>
                  <td className="fm-num ui-tnum">{sum("submissions") || <span className="ui-faint">0</span>}</td>
                  <td className="fm-num ui-tnum">{sum("new") ? <Badge tone="accent">{sum("new")}</Badge> : <span className="ui-faint">0</span>}</td>
                  <td className="fm-num ui-tnum">{sum("spam") || <span className="ui-faint">0</span>}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <NewFormDialog
        open={creating}
        onClose={() => setCreating(false)}
        taken={new Set((forms.data ?? []).map((f) => f.slug))}
        onCreated={(f) => {
          setCreating(false);
          navigate(formHref(f.id, "build"));
        }}
      />
    </div>
  );
}

/** Switch: an on/off toggle with its state in words for screen readers. */
export function Switch({ on, label, onChange, disabled, disabledWhy }: { on: boolean; label: string; onChange: () => void; disabled?: boolean; disabledWhy?: string }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className={`fm-switch${on ? " fm-switch-on" : ""}`} disabled={disabled} title={disabled ? disabledWhy : label} onClick={onChange}>
      <span className="fm-switch-knob" />
    </button>
  );
}

function NewFormDialog({ open, onClose, onCreated, taken }: { open: boolean; onClose: () => void; onCreated: (f: FormView) => void; taken: Set<string> }) {
  const [title, setTitle] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [lang, setLang] = useState("en");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (open) {
      setTitle("");
      setSlug("");
      setSlugTouched(false);
      setErr("");
    }
  }, [open]);
  const effSlug = slugTouched ? slug : slugOf(title) + (lang !== "en" && title ? `-${lang}` : "");
  const clash = taken.has(effSlug);
  const submit = async () => {
    if (!title.trim()) {
      setErr("Give the form a title.");
      return;
    }
    if (clash) {
      setErr(`The address /f/${effSlug} is taken; change it.`);
      return;
    }
    setBusy(true);
    try {
      onCreated(await formsApi.createForm({ ...emptyForm(title.trim(), lang), slug: effSlug }));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="New form"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void submit()}>
            Create the form
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <label className="fm-field">
          <span className="fm-label">Title</span>
          <input className="ui-input" data-autofocus value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Book a discovery call" />
        </label>
        <label className="fm-field">
          <span className="fm-label">Address</span>
          <span className="fm-prefixed">
            <span className="fm-prefix">/f/</span>
            <input
              className={`ui-input${clash ? " ui-invalid" : ""}`}
              value={effSlug}
              onChange={(e) => {
                setSlugTouched(true);
                setSlug(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "-"));
              }}
            />
          </span>
        </label>
        <div className="fm-field">
          <span className="fm-label">Language</span>
          <Segmented
            label="Language"
            value={lang}
            onChange={setLang}
            items={[
              { id: "en", label: "English" },
              { id: "de", label: "German" },
              { id: "ru", label: "Russian" },
            ]}
          />
        </div>
        {err && <p className="ui-field-error" role="alert">{err}</p>}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

// ---- one form ----

type WorkTab = "build" | "settings" | "share" | "submissions" | "review";

const DRAFT_KEY = (id: string) => `aemarket.formdraft.${id}`;

function loadDraft(id: string): Form | null {
  try {
    const raw = localStorage.getItem(DRAFT_KEY(id));
    return raw ? (JSON.parse(raw) as Form) : null;
  } catch {
    return null;
  }
}

/** FormWorkspace: one form with its tabs. Edits go into a draft kept in
 *  the browser; Publish makes the draft the live form, so a live form is
 *  never changed by an accidental edit. */
function FormWorkspace({ id, route }: { id: string; route: Route }) {
  const { navigate, state, setQuery } = useSales();
  const admin = !!state.can_admin;
  const toast = useToast();
  const saved = useLoad(() => formsApi.form(id), [id]);
  const config = useLoad(() => formsApi.config().then((v) => v.config), []);
  const [draft, setDraftState] = useState<Form | null>(null);
  const [problems, setProblems] = useState<FormProblems | null>(null);
  const [publishing, setPublishing] = useState(false);
  const [importing, setImporting] = useState(false);
  const tab = (route.query.tab as WorkTab) || "build";

  useEffect(() => {
    if (saved.data && draft === null) {
      const local = loadDraft(saved.data.id);
      setDraftState(local && !sameForm(local, saved.data) ? local : stripView(saved.data));
    }
  }, [saved.data, draft]);

  const setDraft = (fn: (f: Form) => Form) => {
    setDraftState((cur) => {
      if (!cur) {
        return cur;
      }
      const next = fn(cur);
      try {
        localStorage.setItem(DRAFT_KEY(id), JSON.stringify(next));
      } catch {
        // storage full or blocked: the draft stays in memory
      }
      return next;
    });
  };

  const dirty = !!(draft && saved.data && !sameForm(draft, saved.data));
  usePageTitle(saved.data?.title);

  const publish = async () => {
    if (!draft || !saved.data) {
      return;
    }
    setPublishing(true);
    const before = stripView(saved.data);
    try {
      const v = await formsApi.saveForm(saved.data.id, draft);
      saved.set(() => v);
      setDraftState(stripView(v));
      setProblems(null);
      localStorage.removeItem(DRAFT_KEY(id));
      toast.change(`${v.title} is published`, async () => {
        const back = await formsApi.saveForm(v.id, before);
        saved.set(() => back);
        setDraftState(stripView(back));
      });
      if (v.slug !== saved.data.slug) {
        navigate(formHref(v.id, tab));
      }
    } catch (e) {
      const detail = errorText(e);
      const code = (e as { code?: string }).code;
      if (code === "invalidForm") {
        const p = parseProblems(detail);
        setProblems(p);
        const n = problemCount(p);
        toast.toast({ tone: "error", text: `The form was not published: ${n} ${n === 1 ? "problem needs" : "problems need"} fixing. They are marked on the fields.` });
        if (p.target.length && tab !== "settings" && Object.keys(p.fields).length === 0) {
          setQuery({ tab: "settings" });
        }
      } else {
        toast.toast({ tone: "error", text: `The form was not published: ${detail}`, actions: [{ label: "Retry", run: () => void publish() }] });
      }
    } finally {
      setPublishing(false);
    }
  };

  const discard = () => {
    if (!saved.data || !draft) {
      return;
    }
    const prev = draft;
    setDraftState(stripView(saved.data));
    setProblems(null);
    localStorage.removeItem(DRAFT_KEY(id));
    toast.change("Unpublished changes discarded", () => {
      setDraftState(prev);
      localStorage.setItem(DRAFT_KEY(id), JSON.stringify(prev));
    });
  };

  useShortcut("mod+s", () => admin && dirty && void publish(), { label: "Publish the form", group: "Form", allowInInput: true, enabled: admin });

  if (saved.error && !saved.data) {
    return (
      <div className="sales-page">
        {saved.error.status === 404 ? (
          <ErrorState text="This form was not found. It may have been deleted, or the address is wrong." back={{ label: "Back to forms", href: sectionHref("forms"), onClick: (e) => { e.preventDefault(); navigate(sectionHref("forms")); } }} />
        ) : (
          <ErrorState text={`The form could not be loaded. ${saved.error.detail}`} code={saved.error.code} details={saved.error.debug || saved.error.raw} onRetry={() => void saved.reload()} />
        )}
      </div>
    );
  }
  if (!saved.data || !draft) {
    return (
      <div className="sales-page">
        <Skeleton shape="text" count={6} />
      </div>
    );
  }
  const f = saved.data;
  const tabs = [
    { id: "build", label: "Build" },
    { id: "settings", label: "Settings" },
    { id: "share", label: "Share" },
    { id: "submissions", label: "Submissions", count: f.submissions },
    ...(f.review || draft.review ? [{ id: "review", label: "Review" }] : []),
  ];
  const fieldProblems = problems ? Object.keys(problems.fields).length : 0;
  return (
    <div className="fm-work" data-fb="forms.form">
      <header className="fm-work-head">
        <a
          href={sectionHref("forms")}
          className="fm-back"
          onClick={(e) => {
            e.preventDefault();
            navigate(sectionHref("forms"));
          }}
        >
          <Icon name="chevron-left" size={14} /> Forms
        </a>
        <h1 className="fm-work-title">{draft.title || f.title}</h1>
        <Chip hue={f.closed ? "orange" : f.active ? "green" : "gray"}>{f.closed ? "Closed" : f.active ? "Live" : "Off"}</Chip>
        <span className="ui-toolbar-gap" />
        <span className={`fm-saved${dirty ? " fm-saved-dirty" : ""}`} role="status">
          {dirty ? "Unpublished changes" : f.active ? "Published" : "Saved; switch the form on to publish it"}
        </span>
        {dirty && admin && (
          <button type="button" className="ui-btn ui-btn-ghost" onClick={discard}>
            Discard
          </button>
        )}
        <a className="ui-btn" href={f.path} target="_blank" rel="noreferrer" title={f.active ? "Open the live form" : "The form is off; its page says it is unavailable."}>
          <Icon name="external" size={14} /> Open
        </a>
        {admin && (
          <button type="button" className="ui-btn ui-btn-primary" disabled={!dirty || publishing} onClick={() => void publish()} title="Publish (⌘S)">
            {publishing ? "Publishing…" : "Publish"}
          </button>
        )}
      </header>
      <div className="fm-work-tabs">
        <Tabs items={tabs} value={tab} onChange={(t) => setQuery({ tab: t === "build" ? undefined : t, sub: undefined })} label="Form" idBase="fm" />
      </div>
      {problems && problemCount(problems) > 0 && (
        <div className="fm-problems" role="alert">
          <Icon name="alert" size={14} />
          <span>
            {problems.general.join(" ")} {fieldProblems > 0 && `${fieldProblems} ${fieldProblems === 1 ? "field has" : "fields have"} problems, marked in Build.`}{" "}
            {problems.target.length > 0 && (
              <button type="button" className="ui-link-btn" onClick={() => setQuery({ tab: "settings" })}>
                {problems.target.length === 1 ? "The target has a problem" : "The target has problems"}: open Settings
              </button>
            )}
          </span>
        </div>
      )}
      {f.warnings && f.warnings.length > 0 && (
        <div className="fm-problems fm-warnings" role="status">
          <Icon name="info" size={14} />
          <span>
            {f.warnings.join(" ")} A submission with such an answer adds the option to the CRM field and says so in its notification.
          </span>
        </div>
      )}
      <div className="fm-work-body">
        <Suspense fallback={<Skeleton shape="text" />}>
          {tab === "build" && <FormBuilder draft={draft} setDraft={setDraft} config={config.data} problems={problems} readOnly={!admin} />}
          {tab === "settings" && (
            <FormSettings draft={draft} setDraft={setDraft} config={config.data} problems={problems} readOnly={!admin} me={state.me} waiting={draft.source_pipeline_id === f.source_pipeline_id ? (f.proposals ?? 0) : 0} onImport={() => setImporting(true)} />
          )}
          {tab === "share" && <FormShare form={f} />}
          {tab === "submissions" && <Submissions form={f} route={route} />}
          {tab === "review" && <CfpReview form={f} route={route} config={config.data} />}
        </Suspense>
      </div>
      {importing && config.data && (
        <Suspense fallback={null}>
        <ImportProposals
          forms={[f]}
          pipelines={config.data.pipelines}
          onClose={() => setImporting(false)}
          onPipelines={() => void config.reload()}
          onDone={() => {
            setImporting(false);
            void saved.reload();
          }}
        />
        </Suspense>
      )}
    </div>
  );
}

function stripView(f: FormView | Form): Form {
  const { path: _p, submissions: _s, new: _n, spam: _sp, held: _h, warnings: _w, closed: _c, proposals: _pr, review_closed_at: _ra, review_closed_by: _rb, ...rest } = f as FormView;
  return rest;
}

// ---- settings ----

const PLACEHOLDERS = ["{company}", "{person}", "{form}"];

const SEGMENTS: Option[] = ["dream100", "integrator", "foundation", "community", "industry", "science", "other"].map((s) => ({ value: s, label: s === "dream100" ? "Dream 100" : s.charAt(0).toUpperCase() + s.slice(1) }));

function FormSettings({ draft, setDraft, config, problems, readOnly, me, waiting, onImport }: { draft: Form; setDraft: (fn: (f: Form) => Form) => void; config?: CRMConfig; problems: FormProblems | null; readOnly: boolean; me: string; waiting: number; onImport: () => void }) {
  const { navigate } = useSales();
  const titleRef = useRef<HTMLInputElement>(null);
  const t = draft.target;
  const set = (patch: Partial<Form>) => setDraft((f) => ({ ...f, ...patch }));
  const setT = (patch: Partial<Form["target"]>) => setDraft((f) => ({ ...f, target: { ...f.target, ...patch } }));
  const pipelines = (config?.pipelines ?? []).filter((p) => !p.archived || p.id === t.pipeline_id);
  const pipeline = pipelines.find((p) => p.id === t.pipeline_id);
  const stages = (pipeline?.stages ?? []).filter((s) => !s.kind || s.kind === "open");
  const list = (xs: string[] | undefined): Option[] => (xs ?? []).map((x) => ({ value: x, label: x }));
  const [after, setAfter] = useState<"thanks" | "redirect">(draft.redirect_url ? "redirect" : "thanks");
  const notifyBad = (draft.notify ?? []).map(notifyProblem).find(Boolean) ?? "";
  const originProblem = (draft.allowed_origins ?? []).find((o) => !/^https?:\/\/[^/\s]+$/.test(o));
  return (
    <div className="fm-settings">
      {problems && problems.target.length > 0 && (
        <ul className="fm-inline-problems" role="alert">
          {problems.target.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      )}
      <section className="fm-card" aria-labelledby="fm-s-target">
        <h2 id="fm-s-target" className="fm-h2">
          What a submission creates
        </h2>
        <div className="fm-row">
          <span className="fm-label">Creates</span>
          <Segmented
            label="What a submission creates"
            value={t.kind}
            onChange={(kind) => !readOnly && setT({ kind, stage_id: kind === "lead" ? undefined : t.stage_id })}
            items={[
              { id: "deal", label: "A deal" },
              { id: "lead", label: "A lead" },
              { id: "none", label: "Only the submission" },
            ]}
          />
        </div>
        {t.kind !== "none" && (
          <>
            <div className="fm-row">
              <span className="fm-label">Pipeline</span>
              <Select
                label="Pipeline"
                value={t.pipeline_id ?? null}
                disabled={readOnly}
                clearable={t.kind === "lead"}
                placeholder={t.kind === "lead" ? "Any (a lead stands outside pipelines)" : "Choose the pipeline"}
                options={pipelines.map((p) => ({ value: p.id, label: p.name }))}
                onChange={(v) => setT({ pipeline_id: v ?? undefined, stage_id: undefined })}
              />
            </div>
            {t.kind === "deal" && (
              <div className="fm-row">
                <span className="fm-label">Stage</span>
                <Select label="Stage" value={t.stage_id ?? null} disabled={readOnly || !pipeline} placeholder={pipeline ? "Choose the stage" : "Choose the pipeline first"} options={stages.map((s) => ({ value: s.id, label: s.name }))} onChange={(v) => setT({ stage_id: v ?? undefined })} />
              </div>
            )}
            <div className="fm-row">
              <span className="fm-label">Source</span>
              <Select label="Source" value={t.source ?? null} clearable disabled={readOnly} placeholder="Not set" options={list(config?.lists.sources)} onChange={(v) => setT({ source: v ?? undefined })} />
            </div>
            <div className="fm-row">
              <span className="fm-label">Deal type</span>
              <Select label="Deal type" value={t.deal_type ?? null} clearable disabled={readOnly} placeholder="Not set" options={list(config?.lists.deal_types)} onChange={(v) => setT({ deal_type: v ?? undefined })} />
            </div>
            <div className="fm-row">
              <span className="fm-label">Owner</span>
              <input className="ui-input fm-input-m" value={t.owner ?? ""} disabled={readOnly} placeholder={`A login, such as ${me}`} onChange={(e) => setT({ owner: e.target.value.trim() || undefined })} aria-label="Owner" />
            </div>
            <div className="fm-row">
              <span className="fm-label">Deal title</span>
              <span className="fm-col">
                <input ref={titleRef} className="ui-input" value={t.title_template ?? ""} disabled={readOnly} placeholder="{company} — {form}" onChange={(e) => setT({ title_template: e.target.value || undefined })} aria-label="Deal title template" />
                <span className="fm-chips">
                  {PLACEHOLDERS.map((p) => (
                    <Chip
                      key={p}
                      hue="blue"
                      onClick={
                        readOnly
                          ? undefined
                          : () => {
                              const el = titleRef.current;
                              const cur = t.title_template ?? "";
                              const at = el?.selectionStart ?? cur.length;
                              setT({ title_template: cur.slice(0, at) + p + cur.slice(at) });
                              requestAnimationFrame(() => el?.focus());
                            }
                      }
                    >
                      {p}
                    </Chip>
                  ))}
                </span>
              </span>
            </div>
            <div className="fm-row">
              <span className="fm-label">Segment of new records</span>
              <Select label="Segment" value={t.segment ?? null} clearable disabled={readOnly} placeholder="Not set" options={SEGMENTS} onChange={(v) => setT({ segment: v ?? undefined })} />
            </div>
          </>
        )}
      </section>

      <section className="fm-card" aria-labelledby="fm-s-after">
        <h2 id="fm-s-after" className="fm-h2">
          After a visitor sends the form
        </h2>
        <div className="fm-row">
          <span className="fm-label">Show</span>
          <Segmented
            label="After sending"
            value={after}
            onChange={(v) => {
              setAfter(v);
              if (v === "thanks") {
                set({ redirect_url: undefined });
              }
            }}
            items={[
              { id: "thanks", label: "A thank-you message" },
              { id: "redirect", label: "Another page" },
            ]}
          />
        </div>
        {after === "thanks" ? (
          <div className="fm-row">
            <span className="fm-label">Message</span>
            <textarea className="ui-input fm-textarea" rows={2} disabled={readOnly} value={draft.thank_you ?? ""} placeholder="Thank you. We will get back to you within a working day." onChange={(e) => set({ thank_you: e.target.value || undefined })} aria-label="Thank-you message" />
          </div>
        ) : (
          <div className="fm-row">
            <span className="fm-label">Address</span>
            <input className="ui-input" type="url" disabled={readOnly} value={draft.redirect_url ?? ""} placeholder="https://aenix.io/thank-you" onChange={(e) => set({ redirect_url: e.target.value.trim() || undefined })} aria-label="Redirect address" />
          </div>
        )}
        <div className="fm-row">
          <span className="fm-label">Notify</span>
          <span className="fm-col">
            <MultiSelect label="Notify" value={draft.notify ?? []} disabled={readOnly} placeholder="Nobody" options={[me, ...(draft.notify ?? [])].filter((v, i, a) => a.indexOf(v) === i).map((x) => ({ value: x, label: x }))} onCreate={(x) => set({ notify: [...(draft.notify ?? []), x.trim()] })} onChange={(v) => set({ notify: v })} />
            {notifyBad ? (
              <span className="ui-field-error">{notifyBad}</span>
            ) : (
              <span className="fm-hint">
                Logins and email addresses. A login gets every submission in the bell and by mail, an address by mail alone. <HelpTip id="forms.notify" />
              </span>
            )}
          </span>
        </div>
      </section>

      <SenderMail draft={draft} set={set} readOnly={readOnly} />

      <section className="fm-card" aria-labelledby="fm-s-embed">
        <h2 id="fm-s-embed" className="fm-h2">
          Sites and consent
        </h2>
        <div className="fm-row">
          <span className="fm-label">Allowed sites</span>
          <span className="fm-col">
            <MultiSelect label="Allowed sites" value={draft.allowed_origins ?? []} disabled={readOnly} placeholder="Only the form's own page" options={(draft.allowed_origins ?? []).map((x) => ({ value: x, label: x }))} onCreate={(x) => set({ allowed_origins: [...(draft.allowed_origins ?? []), x.trim().replace(/\/+$/, "")] })} onChange={(v) => set({ allowed_origins: v })} />
            {originProblem ? <span className="ui-field-error">{originProblem} is not a site address; write it as https://aenix.io, without a path.</span> : <span className="fm-hint">The embed script works on these sites, written as https://aenix.io.</span>}
          </span>
        </div>
        <label className="fm-check">
          <input type="checkbox" disabled={readOnly} checked={!!draft.marketing} onChange={(e) => set({ marketing: e.target.checked || undefined })} />
          <span>The consent checkbox of this form is consent to marketing mail (a newsletter sign-up).</span>
        </label>
        <label className="fm-check">
          <input type="checkbox" disabled={readOnly} checked={draft.double_opt_in !== false} onChange={(e) => set({ double_opt_in: e.target.checked ? undefined : false })} />
          <span>Ask to confirm by email (double opt-in): marketing consent counts only after the person opens the confirmation link.</span>
        </label>
        <label className="fm-check">
          <input type="checkbox" disabled={readOnly} checked={draft.active} onChange={(e) => set({ active: e.target.checked })} />
          <span>Live: the form accepts submissions once published.</span>
        </label>
      </section>

      <section className="fm-card" id="fm-review-setup" aria-labelledby="fm-s-review">
        <h2 id="fm-s-review" className="fm-h2">
          Program committee review
        </h2>
        <label className="fm-check">
          <input type="checkbox" disabled={readOnly} checked={!!draft.review} onChange={(e) => set({ review: e.target.checked || undefined })} />
          <span>The program committee scores the submissions (a call for papers).</span>
        </label>
        {draft.review && (
          <div className="fm-row">
            <span className="fm-label">Reviewers</span>
            <span className="fm-col">
              <MultiSelect label="Reviewers" value={draft.reviewers ?? []} disabled={readOnly} placeholder="Logins of the program committee" options={(draft.reviewers ?? []).map((x) => ({ value: x, label: x }))} onCreate={(x) => set({ reviewers: [...(draft.reviewers ?? []), x.trim()] })} onChange={(v) => set({ reviewers: v })} />
              <span className="fm-hint">{REVIEWER_ROLE_TEXT}</span>
              <span className="fm-hint">{BLIND_TEXT}</span>
              <span className="fm-hint">{CONFLICT_TEXT}</span>
              {!readOnly && (
                <a
                  className="ui-link-btn fm-add-reviewer"
                  href="/access?role=reviewer"
                  onClick={(e) => {
                    e.preventDefault();
                    navigate("/access?role=reviewer");
                  }}
                >
                  Add a person as Reviewer in Access
                </a>
              )}
            </span>
          </div>
        )}
        {draft.review && (
          <div className="fm-row">
            <span className="fm-label">Proposals from</span>
            <span className="fm-col">
              <Select label="Proposals from" value={draft.source_pipeline_id ?? null} clearable disabled={readOnly} placeholder="Only this form" options={(config?.pipelines ?? []).map((p) => ({ value: p.id, label: p.name }))} onChange={(v) => set({ source_pipeline_id: v ?? undefined })} />
              <span className="fm-hint">
                For proposals that still arrive in Pipedrive: a new deal of this pipeline becomes a submission by itself, with a notification. <HelpTip id="forms.source" />
              </span>
              {draft.source_pipeline_id && !readOnly && waiting > 0 && (
                <button type="button" className="ui-link-btn" onClick={onImport}>
                  Bring in the {count(waiting, "deal")} already there
                </button>
              )}
            </span>
          </div>
        )}
      </section>

      <section className="fm-card" aria-labelledby="fm-s-deadline">
        <h2 id="fm-s-deadline" className="fm-h2">
          Deadline
        </h2>
        <div className="fm-row">
          <span className="fm-label">Closes</span>
          <span className="fm-col">
            <input
              className="ui-input"
              type="datetime-local"
              disabled={readOnly}
              value={aoeInput(draft.deadline)}
              onChange={(e) => set({ deadline: e.target.value ? `${e.target.value}:00-12:00` : undefined })}
              aria-label="Deadline, Anywhere on Earth"
            />
            <span className="fm-hint">Anywhere on Earth (UTC−12): the form closes when the date has ended everywhere. Until then, each sender gets a private link to edit their answers.</span>
          </span>
        </div>
        {draft.deadline && (
          <div className="fm-row">
            <span className="fm-label">After it</span>
            <textarea
              className="ui-input fm-textarea"
              rows={2}
              disabled={readOnly}
              value={draft.closed_message ?? ""}
              placeholder="This form closed on the deadline and takes no more submissions."
              onChange={(e) => set({ closed_message: e.target.value || undefined })}
              aria-label="Message after the deadline"
            />
          </div>
        )}
      </section>

      {draft.review && (
        <section className="fm-card" aria-labelledby="fm-s-decisions">
          <h2 id="fm-s-decisions" className="fm-h2">
            Decision mails
          </h2>
          <p className="fm-hint">Sent from the service mailbox when an admin sends the decisions after the review. {"{name}"}, {"{talk}"} and {"{form}"} are filled in; an empty text uses the standard one.</p>
          {(["accept", "reject", "waitlist"] as const).map((k) => {
            const dm = draft.decision_mail ?? { accept: {}, reject: {}, waitlist: {} };
            const setMail = (patch: { subject?: string; body?: string }) => {
              const next = { ...dm, [k]: { ...dm[k], ...patch } };
              const empty = (["accept", "reject", "waitlist"] as const).every((x) => !next[x].subject && !next[x].body);
              set({ decision_mail: empty ? undefined : next });
            };
            const word = k === "accept" ? "Accepted" : k === "reject" ? "Rejected" : "Waiting list";
            return (
              <div key={k} className="fm-row">
                <span className="fm-label">{word}</span>
                <span className="fm-col">
                  <input className="ui-input" disabled={readOnly} value={dm[k].subject ?? ""} placeholder="The standard subject" aria-label={`${word}: subject`} onChange={(e) => setMail({ subject: e.target.value || undefined })} />
                  <textarea className="ui-input fm-textarea" rows={4} disabled={readOnly} value={dm[k].body ?? ""} placeholder="The standard text, which greets {name} and names {talk}" aria-label={`${word}: text`} onChange={(e) => setMail({ body: e.target.value || undefined })} />
                </span>
              </div>
            );
          })}
        </section>
      )}
    </div>
  );
}

/** SenderMail: the mail to whoever sent the form, and where the answers go. */
function SenderMail({ draft, set, readOnly }: { draft: Form; set: (patch: Partial<Form>) => void; readOnly: boolean }) {
  const m = draft.confirmation_mail;
  const setMail = (patch: { subject?: string; body?: string }) => set({ confirmation_mail: { ...m, ...patch } });
  const replyBad = draft.reply_to && (!draft.reply_to.includes("@") || notifyProblem(draft.reply_to)) ? "This is not an email address." : "";
  return (
    <section className="fm-card" aria-labelledby="fm-s-mail">
      <h2 id="fm-s-mail" className="fm-h2">
        Mail to the sender <HelpTip id="forms.receipt" />
      </h2>
      <label className="fm-check">
        <input type="checkbox" disabled={readOnly} checked={!!m} onChange={(e) => set({ confirmation_mail: e.target.checked ? (draft.review ? { ...RECEIPT_TEXT } : { subject: "", body: "" }) : undefined })} />
        <span>Tell the person who sent the form that it has arrived.</span>
      </label>
      {m && (
        <>
          <div className="fm-row">
            <span className="fm-label">Subject</span>
            <input className="ui-input" disabled={readOnly} value={m.subject ?? ""} placeholder={draft.title} aria-label="Subject of the mail to the sender" onChange={(e) => setMail({ subject: e.target.value })} />
          </div>
          <div className="fm-row">
            <span className="fm-label">Text</span>
            <span className="fm-col">
              <textarea className="ui-input fm-textarea" rows={8} disabled={readOnly} value={m.body ?? ""} aria-label="Text of the mail to the sender" onChange={(e) => setMail({ body: e.target.value })} />
              <span className="fm-hint">
                {"{name}"}, {"{form}"} and {"{edit_link}"} are filled in, and so is the answer to a question by its short name, such as {"{" + (draft.fields[0]?.key ?? "email") + "}"}. A line with {"{edit_link}"} is left out when the form gives no edit link.
              </span>
              {!m.body?.trim() && <span className="ui-field-error">The mail needs a text.</span>}
            </span>
          </div>
        </>
      )}
      <div className="fm-row">
        <span className="fm-label">Replies go to</span>
        <span className="fm-col">
          <input className="ui-input" type="email" disabled={readOnly} value={draft.reply_to ?? ""} placeholder="The mailbox the mail goes from" aria-label="Address for replies" onChange={(e) => set({ reply_to: e.target.value.trim() || undefined })} />
          {replyBad ? <span className="ui-field-error">{replyBad}</span> : <span className="fm-hint">The answers to this mail{draft.review ? " and to the decision mails" : ""}.</span>}
        </span>
      </div>
    </section>
  );
}

// ---- share ----

function FormShare({ form }: { form: FormView }) {
  const origin = window.location.origin;
  const link = `${origin}${form.path}`;
  const subs = useLoad(() => formsApi.submissions({ form: form.id, limit: 200 }), [form.id]);
  const seen = useMemo(() => {
    const by = new Map<string, string>();
    for (const s of subs.data ?? ([] as Submission[])) {
      const o = s.origin || (s.page ? safeOrigin(s.page) : "");
      if (o && (!by.has(o) || (by.get(o) ?? "") < s.at)) {
        by.set(o, s.at);
      }
    }
    return [...by.entries()].sort((a, b) => (a[1] < b[1] ? 1 : -1));
  }, [subs.data]);
  return (
    <div className="fm-share">
      <section className="fm-card">
        <h2 className="fm-h2">Link</h2>
        <CopyField value={link} what="the link" block />
        {!form.active && <p className="fm-hint ui-warning-text">The form is off: its page says it is unavailable until it is switched on in Settings and published.</p>}
      </section>
      <section className="fm-card">
        <h2 className="fm-h2">Embed on a site</h2>
        <CopyField value={embedSnippet(origin, form.slug)} what="the embed code" block />
        <p className="fm-hint">
          The site must be in the allowed sites of Settings{form.allowed_origins?.length ? ` (now ${form.allowed_origins.join(", ")})` : "; none is listed yet"}. UTM parameters of the page address are captured with each submission.
        </p>
      </section>
      <section className="fm-card">
        <div className="fm-card-head">
          <h2 className="fm-h2">Styling</h2>
          <CopyButton text={styleSnippet()} label="Copy CSS" />
        </div>
        <table className="fm-vars">
          <tbody>
            {STYLE_VARS.map(([k, v]) => (
              <tr key={k}>
                <td>
                  <code>{k}</code>
                </td>
                <td>
                  <code>{v}</code>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <section className="fm-card">
        <h2 className="fm-h2">Where it is used</h2>
        {subs.data && seen.length === 0 && <p className="fm-muted">No submission has come in yet, so no site is known.</p>}
        <ul className="fm-seen">
          {seen.map(([o, at]) => (
            <li key={o}>
              <span className="ui-status ui-status-ok">
                <span className="ui-status-dot" aria-hidden="true" />
                {o}
              </span>
              <span className="fm-muted">last submission {formatDateTime(at)}</span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

function safeOrigin(u: string): string {
  try {
    return new URL(u).origin;
  } catch {
    return "";
  }
}
