// The Articles tab (docs/design/content.md): every article with its stage,
// language versions, project, publications, the people and companies it is
// written for (linked to their CRM records) and who has it while a Claude
// task is active; filters and saved views from the record table. A row
// opens the editor.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { useSales } from "../context";
import { crmApi } from "../crm/accountsApi";
import { errorText, toKit, toStored, useCompanies, usePeople } from "../crm/hooks";
import { contentHref, crmHref } from "../routes";
import { DataTable } from "../ui/DataTable";
import { Modal } from "../ui/Overlay";
import { ErrorState, Skeleton } from "../ui/primitives";
import { Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import type { FieldEnv } from "../ui/fields";
import type { SavedView } from "../ui/table";
import type { RecordRef } from "../ui/types";
import { articleApi } from "./articleApi";
import { articleColumns, articleRow, langLabel, shippedArticleViews } from "./model";
import type { ArticleSummary } from "./articleTypes";

function useFillHeight(min = 320): [React.RefObject<HTMLDivElement | null>, number] {
  const ref = useRef<HTMLDivElement>(null);
  const [h, setH] = useState(560);
  useLayoutEffect(() => {
    const measure = () => {
      const top = ref.current?.getBoundingClientRect().top ?? 160;
      setH(Math.max(min, Math.floor(window.innerHeight - top - 96)));
    };
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [min]);
  return [ref, h];
}

/** useArticleViews: the saved views of the article list, the shipped ones
 *  until someone saves. */
function useArticleViews(canWrite: boolean) {
  const toast = useToast();
  const [views, setViews] = useState<SavedView[]>(shippedArticleViews);
  const current = useRef(views);
  current.current = views;
  useEffect(() => {
    let live = true;
    crmApi
      .views("article")
      .then((vs) => live && vs.length > 0 && setViews(vs.map(toKit)))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, []);
  const change = useCallback(
    (next: SavedView[]) => {
      const before = current.current;
      setViews(next);
      if (!canWrite) {
        return;
      }
      crmApi.putViews("article", next.map(toStored)).catch((e) => {
        setViews(before);
        toast.toast({ text: `The views were not saved: ${errorText(e)}`, tone: "error" });
      });
    },
    [canWrite, toast],
  );
  return { views, setViews: change };
}

/** NewArticleDialog: the title, project and first language of a new article. */
function NewArticleDialog({ projects, onCreated, onClose }: { projects: string[]; onCreated: (id: string) => void; onClose: () => void }) {
  const [title, setTitle] = useState("");
  const [project, setProject] = useState<string | null>(null);
  const [extra, setExtra] = useState<string[]>([]);
  const [lang, setLang] = useState<string | null>("ru");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const create = async () => {
    if (!title.trim()) {
      setError("An article needs a title.");
      return;
    }
    setBusy(true);
    try {
      const a = await articleApi.create({ title: title.trim(), project: project ?? undefined, lang: lang ?? "ru" });
      onCreated(a.id);
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title="New article"
      width={460}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void create()}>
            Create and open
          </button>
        </>
      }
    >
      <form
        className="crm-form"
        onSubmit={(e) => {
          e.preventDefault();
          void create();
        }}
      >
        <label className="ui-form-row">
          <span>Title</span>
          <input className="ui-input" data-autofocus value={title} onChange={(e) => setTitle(e.target.value)} placeholder="How we moved the cluster to Talos" />
        </label>
        <div className="ui-form-row">
          <span>Project</span>
          <Select
            label="Project"
            options={[...projects, ...extra].map((p) => ({ value: p, label: p }))}
            value={project}
            onChange={setProject}
            clearable
            placeholder="No project"
            onCreate={(l) => {
              setExtra((x) => [...x, l]);
              setProject(l);
            }}
          />
        </div>
        <div className="ui-form-row">
          <span>Language</span>
          <Select label="Language" options={["ru", "en"].map((l) => ({ value: l, label: langLabel(l) }))} value={lang} onChange={setLang} />
        </div>
        {error && (
          <p className="ui-field-error" role="alert">
            {error}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

export default function Articles() {
  const { state, route, setQuery, navigate, today } = useSales();
  const canWrite = state.can_write;
  const [rows, setRows] = useState<ArticleSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const { views, setViews } = useArticleViews(canWrite);
  const [activeView, setActiveView] = useState<string>(route.query.view ?? "");
  const [ref, height] = useFillHeight();
  const companies = useCompanies();
  const people = usePeople();

  const load = useCallback(async () => {
    try {
      setError(null);
      setRows(await articleApi.articles());
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
    // the list follows Claude's work: who has which article changes while it is open
    const t = window.setInterval(() => {
      if (!document.hidden) {
        articleApi
          .articles()
          .then(setRows)
          .catch(() => undefined);
      }
    }, 15000);
    return () => window.clearInterval(t);
  }, [load]);

  const records: RecordRef[] = useMemo(() => {
    const out: RecordRef[] = [];
    const seen = new Set<string>();
    for (const c of companies.rows ?? []) {
      out.push({ id: c.id, name: c.name, kind: "company" });
      seen.add(`company:${c.id}`);
    }
    for (const p of people.rows ?? []) {
      out.push({ id: p.id, name: p.name, kind: "person" });
      seen.add(`person:${p.id}`);
    }
    // names the article list carries for records the CRM lists have not loaded yet
    for (const a of rows ?? []) {
      for (const f of a.for) {
        if (!seen.has(`${f.kind}:${f.id}`)) {
          seen.add(`${f.kind}:${f.id}`);
          out.push({ id: f.id, name: f.name, kind: f.kind });
        }
      }
    }
    return out;
  }, [companies.rows, people.rows, rows]);
  const env: FieldEnv = useMemo(
    () => ({ today, currency: "USD", records, recordHref: (r: RecordRef) => crmHref(r.kind === "company" ? "accounts" : "contacts", r.id) }),
    [today, records],
  );
  const columns = useMemo(() => articleColumns(rows ?? []), [rows]);
  const tableRows = useMemo(() => (rows ?? []).map(articleRow), [rows]);
  const projects = useMemo(() => [...new Set((rows ?? []).map((r) => r.project ?? "").filter(Boolean))].sort(), [rows]);
  const viewId = views.some((v) => v.id === activeView) ? activeView : ((views.find((v) => v.isDefault) ?? views[0])?.id ?? "");

  const onCellChange = useCallback(
    async (id: string, key: string, value: unknown) => {
      if (key !== "title") {
        throw new Error("change this in the editor");
      }
      const title = String(value ?? "").trim();
      if (!title) {
        throw new Error("an article needs a title");
      }
      await articleApi.update(id, { title });
      setRows((rs) => rs?.map((r) => (r.id === id ? { ...r, title } : r)) ?? rs);
    },
    [],
  );

  let body;
  if (error) {
    body = <ErrorState text={`The articles could not be loaded: ${error}`} onRetry={() => void load()} />;
  } else if (!rows) {
    body = (
      <div className="ui-datatable" aria-busy="true">
        <Skeleton shape="row" columns={6} delay={0} />
      </div>
    );
  } else {
    body = (
      <DataTable
        noun={["article", "articles"]}
        icon="note"
        columns={columns}
        rows={tableRows}
        env={env}
        views={views}
        activeView={viewId}
        onActiveViewChange={(id) => {
          setActiveView(id);
          setQuery({ view: id });
        }}
        onViewsChange={setViews}
        pinned="title"
        onOpen={(id) => navigate(contentHref("editor", id))}
        onCellChange={onCellChange}
        onNew={canWrite ? () => setCreating(true) : undefined}
        height={height}
      />
    );
  }
  return (
    <div className="crm-page crm-list content-articles" data-fb="content.articles" ref={ref}>
      {body}
      {creating && (
        <NewArticleDialog
          projects={projects}
          onClose={() => setCreating(false)}
          onCreated={(id) => {
            setCreating(false);
            navigate(contentHref("editor", id));
          }}
        />
      )}
    </div>
  );
}
