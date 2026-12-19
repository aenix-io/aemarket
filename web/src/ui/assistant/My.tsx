// The user's own pages: My dashboards (the list: open, rename, reorder,
// pin to the sidebar, delete), one dashboard with its widgets, and My
// settings (start page, sidebar, density, per-screen defaults, alert rules
// and the log of changes with Undo). Nothing here touches other users or
// the product's global settings.

import { useCallback, useEffect, useState } from "react";

import { Icon } from "../icons";
import { IconButton } from "../Overlay";
import { EmptyState, ErrorState, Skeleton } from "../primitives";
import { useToast } from "../Toast";
import { assistantApi, type Dashboard, type Prefs, type Screen, type Space, type WidgetData } from "./api";
import { useAssistant } from "./context";
import { dashboardHref, moveItem, myRoute } from "./logic";
import { WidgetView } from "./Widgets";

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

/** MyScreen: the /my page of a path. */
export function MyScreen({ path }: { path: string }) {
  const r = myRoute(path);
  if (!r) return null;
  if (r.page === "settings") return <MySettings />;
  if (r.page === "dashboard") return <MyDashboard id={r.id ?? ""} />;
  return <MyDashboards />;
}

function useSpaceOps() {
  const a = useAssistant();
  const toast = useToast();
  const run = useCallback(
    async (f: () => Promise<Space>, done?: string) => {
      try {
        a?.setSpace(await f());
        if (done) toast.toast({ text: done, tone: "success" });
        return true;
      } catch (e) {
        toast.toast({ text: errText(e), tone: "error" });
        return false;
      }
    },
    [a, toast],
  );
  return run;
}

function MyDashboards() {
  const a = useAssistant();
  const run = useSpaceOps();
  const [renaming, setRenaming] = useState<string | null>(null);
  const [name, setName] = useState("");
  if (!a) return null;
  const list = a.space.dashboards;
  const ids = list.map((d) => d.id);
  const save = (d: Dashboard) => run(() => assistantApi.saveDashboard(d));
  return (
    <div className="ai-page">
      <header className="ai-page-head">
        <h1>My dashboards</h1>
        <button type="button" className="ui-btn ui-btn-primary ui-btn-small" onClick={() => a.openPanel()}>
          <Icon name="sparkle" size={14} /> New with Ask AI
        </button>
      </header>
      <p className="ai-page-lead">Dashboards and views you made with the assistant. Only you see them; they read the data with your rights.</p>
      {list.length === 0 ? (
        <EmptyState
          icon="chart"
          text="No dashboards yet. Ask the assistant, for example “make me a dashboard of my open deals by stage”."
          primary={{ label: "Ask AI", run: () => a.openPanel() }}
        />
      ) : (
        <ul className="ai-dlist">
          {list.map((d, i) => (
            <li key={d.id}>
              {renaming === d.id ? (
                <form
                  className="ai-rename"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (name.trim()) void save({ ...d, name: name.trim() }).then(() => setRenaming(null));
                  }}
                >
                  <input className="ui-input" aria-label="Dashboard name" value={name} autoFocus onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setRenaming(null)} />
                  <button type="submit" className="ui-btn ui-btn-small ui-btn-primary">
                    Save
                  </button>
                </form>
              ) : (
                <a
                  href={dashboardHref(d.id)}
                  className="ai-dlist-name"
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey) return;
                    e.preventDefault();
                    a.navigate(dashboardHref(d.id));
                  }}
                >
                  <Icon name="chart" size={14} /> {d.name}
                  <span className="ai-dlist-meta">{d.widgets.length} widgets</span>
                </a>
              )}
              <span className="ai-dlist-actions">
                <IconButton icon="star" label={d.pinned ? `Unpin “${d.name}” from the sidebar` : `Pin “${d.name}” to the sidebar`} pressed={d.pinned} onClick={() => void save({ ...d, pinned: !d.pinned })} />
                <IconButton icon="edit" label={`Rename “${d.name}”`} onClick={() => (setRenaming(d.id), setName(d.name))} />
                <IconButton icon="arrow-up" label={`Move “${d.name}” up`} disabled={i === 0} onClick={() => void run(() => assistantApi.orderDashboards(moveItem(ids, d.id, -1)))} />
                <IconButton icon="arrow-down" label={`Move “${d.name}” down`} disabled={i === list.length - 1} onClick={() => void run(() => assistantApi.orderDashboards(moveItem(ids, d.id, 1)))} />
                <IconButton icon="trash" label={`Delete “${d.name}”`} onClick={() => void run(() => assistantApi.deleteDashboard(d.id), `“${d.name}” deleted. Undo it in My settings.`)} />
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function MyDashboard({ id }: { id: string }) {
  const a = useAssistant();
  const run = useSpaceOps();
  const [data, setData] = useState<WidgetData[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const d = a?.space.dashboards.find((x) => x.id === id);
  const sig = d ? JSON.stringify(d.widgets) + JSON.stringify(d.filters) : "";
  const load = useCallback(() => {
    setErr(null);
    assistantApi.dashboardData(id).then(setData, (e) => setErr(errText(e)));
  }, [id]);
  useEffect(() => {
    if (d) load();
  }, [sig, load]);
  if (!a) return null;
  if (!d) {
    return (
      <div className="ai-page">
        <EmptyState icon="chart" text="This dashboard is not in your space: it was deleted, or the link is someone else's." primary={{ label: "My dashboards", run: () => a.navigate("/my/dashboards") }} />
      </div>
    );
  }
  return (
    <div className="ai-page">
      <header className="ai-page-head">
        <h1>{d.name}</h1>
        <span className="ai-page-tools">
          <button type="button" className="ui-btn ui-btn-small" onClick={load}>
            Refresh
          </button>
          <button type="button" className="ui-btn ui-btn-small" onClick={() => a.openPanel()}>
            <Icon name="sparkle" size={14} /> Change with Ask AI
          </button>
          <IconButton icon="star" label={d.pinned ? "Unpin from the sidebar" : "Pin to the sidebar"} pressed={d.pinned} onClick={() => void run(() => assistantApi.saveDashboard({ ...d, pinned: !d.pinned }))} />
          <IconButton
            icon="trash"
            label="Delete the dashboard"
            onClick={() =>
              void run(() => assistantApi.deleteDashboard(d.id), `“${d.name}” deleted. Undo it in My settings.`).then((ok) => ok && a.navigate("/my/dashboards"))
            }
          />
        </span>
      </header>
      {err && <ErrorState text={`The dashboard could not be loaded. ${err}`} onRetry={load} />}
      {!data && !err && <Skeleton shape="card" count={4} />}
      {data && (
        <div className="ai-grid">
          {data.map((w) => (
            <div key={w.id} className="ai-grid-cell" data-size={w.size || (w.kind === "kpi" ? "s" : w.kind === "table" ? "l" : "m")}>
              <WidgetView w={w} go={a.navigate} />
              <IconButton
                icon="x"
                className="ai-w-remove"
                label={`Remove “${w.title}” from the dashboard`}
                onClick={() => void run(() => assistantApi.saveDashboard({ ...d, widgets: d.widgets.filter((x) => x.id !== w.id) }), `“${w.title}” removed.`)}
              />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function MySettings() {
  const a = useAssistant();
  const run = useSpaceOps();
  const toast = useToast();
  if (!a) return null;
  const cat = a.status?.catalog;
  const prefs = a.space.prefs;
  const save = async (p: Prefs, summary: string) => {
    try {
      await a.savePrefs(p, summary);
    } catch (e) {
      toast.toast({ text: errText(e), tone: "error" });
    }
  };
  const toggle = (list: string[], id: string, on: boolean) => (on ? [...list.filter((x) => x !== id), id] : list.filter((x) => x !== id));
  const changes = a.space.changes.slice().reverse();
  return (
    <div className="ai-page ai-settings">
      <header className="ai-page-head">
        <h1>My settings</h1>
        <button type="button" className="ui-btn ui-btn-small" onClick={() => a.openPanel()}>
          <Icon name="sparkle" size={14} /> Change with Ask AI
        </button>
      </header>
      <p className="ai-page-lead">How the product looks for you alone. The assistant changes these only after you press Apply; every change is logged below and can be undone.</p>

      <section className="ai-set" aria-labelledby="ai-set-start">
        <h2 id="ai-set-start">Start page</h2>
        <select
          className="ui-input"
          aria-label="Start page"
          value={prefs.landing ?? ""}
          onChange={(e) => void save({ ...prefs, landing: e.target.value }, e.target.value ? `Start on ${labelOf(e.target.value, cat?.landings, a.space.dashboards)}` : "Start on the default page")}
        >
          <option value="">The product's default</option>
          {(cat?.landings ?? []).map((o) => (
            <option key={o.id} value={o.id}>
              {o.label}
            </option>
          ))}
          {a.space.dashboards.map((d) => (
            <option key={d.id} value={dashboardHref(d.id)}>
              My dashboard › {d.name}
            </option>
          ))}
        </select>
      </section>

      {(cat?.sections.length ?? 0) > 0 && (
        <section className="ai-set" aria-labelledby="ai-set-side">
          <h2 id="ai-set-side">Sidebar</h2>
          <table className="ai-set-table">
            <thead>
              <tr>
                <th>Section</th>
                <th>Shown</th>
                <th>Pinned to the top</th>
              </tr>
            </thead>
            <tbody>
              {cat!.sections.map((s) => (
                <tr key={s.id}>
                  <td>{s.label}</td>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={`Show ${s.label}`}
                      checked={!prefs.hidden.includes(s.id)}
                      onChange={(e) => void save({ ...prefs, hidden: toggle(prefs.hidden, s.id, !e.target.checked) }, `${e.target.checked ? "Show" : "Hide"} ${s.label} in the sidebar`)}
                    />
                  </td>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={`Pin ${s.label}`}
                      checked={prefs.pinned.includes(s.id)}
                      onChange={(e) => void save({ ...prefs, pinned: toggle(prefs.pinned, s.id, e.target.checked) }, `${e.target.checked ? "Pin" : "Unpin"} ${s.label}`)}
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}

      <section className="ai-set" aria-labelledby="ai-set-density">
        <h2 id="ai-set-density">Density</h2>
        <div className="ai-radio" role="radiogroup" aria-labelledby="ai-set-density">
          {[
            ["", "As on this device"],
            ["compact", "Compact"],
            ["comfortable", "Comfortable"],
          ].map(([v, l]) => (
            <label key={v}>
              <input type="radio" name="ai-density" checked={(prefs.density ?? "") === v} onChange={() => void save({ ...prefs, density: v as Prefs["density"] }, `Density: ${l.toLowerCase()}`)} /> {l}
            </label>
          ))}
        </div>
      </section>

      {(cat?.screens ?? []).map((s) => (
        <ScreenSettings key={s.id} screen={s} prefs={prefs} save={save} />
      ))}

      <section className="ai-set" aria-labelledby="ai-set-rules">
        <h2 id="ai-set-rules">Alerts</h2>
        {a.space.rules.length === 0 ? (
          <p className="ui-faint">No alert rules. Ask the assistant, for example “tell me when a deal over $50k moves”.</p>
        ) : (
          <ul className="ai-rules">
            {a.space.rules.map((r) => (
              <li key={r.id}>
                <span>
                  <strong>{r.name}</strong>
                  <span className="ui-faint">
                    {" "}
                    · {cat?.events.find((e) => e.id === r.event)?.label ?? r.event}
                    {r.conditions.map((c) => ` · ${c.field} ${c.op} ${String(c.value ?? "")}`).join("")}
                  </span>
                </span>
                <IconButton icon="trash" label={`Delete the rule “${r.name}”`} onClick={() => void run(() => assistantApi.deleteRule(r.id), "The rule is deleted.")} />
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="ai-set" aria-labelledby="ai-set-log">
        <h2 id="ai-set-log">Changes</h2>
        {changes.length === 0 ? (
          <p className="ui-faint">Nothing changed yet.</p>
        ) : (
          <ul className="ai-log">
            {changes.map((c) => (
              <li key={c.id} className={c.undone ? "ai-log-undone" : undefined}>
                <span className="ai-log-when">{new Date(c.at).toLocaleString()}</span>
                <span className="ai-log-what">
                  {c.summary}
                  {c.by_assistant && <span className="ai-tag">Ask AI</span>}
                  {c.undone && <span className="ai-tag">undone</span>}
                </span>
                {c.undoable && !c.undone && (
                  <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => void run(() => assistantApi.undo(c.id), "Undone.")}>
                    Undo
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

function labelOf(id: string, opts: { id: string; label: string }[] | undefined, ds: Dashboard[]): string {
  const d = ds.find((x) => dashboardHref(x.id) === id);
  return d ? d.name : (opts?.find((o) => o.id === id)?.label ?? id);
}

function ScreenSettings({ screen, prefs, save }: { screen: Screen; prefs: Prefs; save: (p: Prefs, summary: string) => Promise<void> }) {
  const cur = prefs.screens?.[screen.id] ?? {};
  const put = (next: typeof cur, summary: string) => {
    const screens = { ...(prefs.screens ?? {}) };
    const empty = !Object.keys(next.filters ?? {}).length && !(next.columns ?? []).length && !(next.field_order ?? []).length;
    if (empty) delete screens[screen.id];
    else screens[screen.id] = next;
    void save({ ...prefs, screens }, summary);
  };
  const cols = cur.columns ?? [];
  const order = cur.field_order ?? [];
  const fields = screen.fields ?? [];
  const ordered = [...order.filter((k) => fields.some((f) => f.id === k)), ...fields.map((f) => f.id).filter((k) => !order.includes(k))];
  return (
    <section className="ai-set" aria-label={screen.label}>
      <h2>{screen.label}</h2>
      {(screen.filters ?? []).map((f) => (
        <label key={f.id} className="ai-set-row">
          <span>{f.label}</span>
          <select
            className="ui-input"
            value={cur.filters?.[f.id] ?? ""}
            onChange={(e) => {
              const filters = { ...(cur.filters ?? {}) };
              if (e.target.value) filters[f.id] = e.target.value;
              else delete filters[f.id];
              put({ ...cur, filters }, `${screen.label}: ${f.label.toLowerCase()} ${e.target.value ? (f.values.find((v) => v.id === e.target.value)?.label ?? e.target.value) : "as shipped"}`);
            }}
          >
            <option value="">As shipped</option>
            {f.values.map((v) => (
              <option key={v.id} value={v.id}>
                {v.label}
              </option>
            ))}
          </select>
        </label>
      ))}
      {(screen.columns ?? []).length > 0 && (
        <fieldset className="ai-set-cols">
          <legend>Columns of the shipped views {cols.length === 0 && <span className="ui-faint">(as shipped)</span>}</legend>
          {screen.columns!.map((c) => (
            <label key={c.id}>
              <input
                type="checkbox"
                checked={cols.includes(c.id)}
                onChange={(e) => {
                  const next = e.target.checked ? [...cols, c.id] : cols.filter((x) => x !== c.id);
                  put({ ...cur, columns: next }, `${screen.label}: ${e.target.checked ? "show" : "hide"} the ${c.label} column`);
                }}
              />{" "}
              {c.label}
            </label>
          ))}
        </fieldset>
      )}
      {fields.length > 0 && (
        <div className="ai-set-order">
          <p className="ai-set-sub">Field order on the card {order.length === 0 && <span className="ui-faint">(as shipped)</span>}</p>
          <ol>
            {ordered.map((k, i) => (
              <li key={k}>
                <span className="ai-set-field">{fields.find((f) => f.id === k)?.label ?? k}</span>
                <IconButton icon="arrow-up" label={`Move ${k} up`} disabled={i === 0} onClick={() => put({ ...cur, field_order: moveItem(ordered, k, -1) }, `${screen.label}: field order changed`)} />
                <IconButton icon="arrow-down" label={`Move ${k} down`} disabled={i === ordered.length - 1} onClick={() => put({ ...cur, field_order: moveItem(ordered, k, 1) }, `${screen.label}: field order changed`)} />
              </li>
            ))}
          </ol>
          {order.length > 0 && (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => put({ ...cur, field_order: [] }, `${screen.label}: field order as shipped`)}>
              Reset the order
            </button>
          )}
        </div>
      )}
    </section>
  );
}
