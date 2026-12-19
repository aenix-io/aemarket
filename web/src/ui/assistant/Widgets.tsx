// The widgets of a personal dashboard, drawn from the data the server
// evaluated (GET /api/assistant/dashboards/{id}/data): a KPI, a bar, column
// or line chart, a table or a list. Every value that has a record behind it
// links to it; a chart has its numbers as a table for screen readers.

import { columnLabel, formatValue } from "./logic";
import type { WidgetData } from "./api";

function link(href: string | undefined, go: (h: string) => void, body: React.ReactNode, cls?: string) {
  if (!href) return <span className={cls}>{body}</span>;
  return (
    <a
      href={href}
      className={cls ? `${cls} ui-link` : "ui-link"}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        go(href);
      }}
    >
      {body}
    </a>
  );
}

export function WidgetView({ w, go }: { w: WidgetData; go: (h: string) => void }) {
  return (
    <section className={`ai-w ai-w-${w.kind} ai-w-${w.size || (w.kind === "kpi" ? "s" : w.kind === "table" ? "l" : "m")}`} aria-label={w.title}>
      <h2 className="ai-w-title">{w.title}</h2>
      {w.error ? (
        <p className="ai-error" role="alert">
          {w.error}
        </p>
      ) : (
        <Body w={w} go={go} />
      )}
    </section>
  );
}

function Body({ w, go }: { w: WidgetData; go: (h: string) => void }) {
  switch (w.kind) {
    case "kpi":
      return link(w.link, go, w.value !== undefined ? formatValue(w.value, w.format) : (w.text ?? "—"), "ai-kpi");
    case "chart":
      return <Chart w={w} go={go} />;
    case "list":
      return (rows(w).length === 0 ? <Empty /> : (
        <ul className="ai-wlist">
          {rows(w).map((r, i) => {
            const cols = w.columns ?? [];
            const head = cols[0] ? r.cells[cols[0].field] : Object.values(r.cells)[0];
            const rest = cols.slice(1).map((c) => formatValue(r.cells[c.field], c.format)).filter((x) => x !== "—");
            return (
              <li key={i}>
                {link(r.link, go, formatValue(head, "text"))}
                {rest.length > 0 && <span className="ai-wlist-meta">{rest.join(" · ")}</span>}
              </li>
            );
          })}
        </ul>
      ));
    case "table":
      return rows(w).length === 0 ? (
        <Empty />
      ) : (
        <div className="ai-wtable">
          <table>
            <thead>
              <tr>
                {(w.columns ?? []).map((c) => (
                  <th key={c.field} className={numeric(c.format) ? "ai-num" : undefined}>
                    {columnLabel(c.field, c.label)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows(w).map((r, i) => (
                <tr key={i}>
                  {(w.columns ?? []).map((c, j) => (
                    <td key={c.field} className={numeric(c.format) ? "ai-num" : undefined}>
                      {j === 0 ? link(r.link, go, formatValue(r.cells[c.field], c.format)) : formatValue(r.cells[c.field], c.format)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          {w.total > rows(w).length && <p className="ai-w-more">{rows(w).length} of {w.total} shown</p>}
        </div>
      );
  }
}

function rows(w: WidgetData) {
  return w.rows ?? [];
}

function numeric(f?: string) {
  return f === "money" || f === "number" || f === "percent" || f === "days";
}

function Empty() {
  return <p className="ai-w-empty">Nothing matches.</p>;
}

function Chart({ w, go }: { w: WidgetData; go: (h: string) => void }) {
  const pts = w.points ?? [];
  if (pts.length === 0) return <Empty />;
  const max = Math.max(...pts.map((p) => Math.abs(p.value)), 1);
  if (w.chart === "line") {
    const W = 320;
    const H = 120;
    const step = pts.length > 1 ? W / (pts.length - 1) : W;
    const min = Math.min(0, ...pts.map((p) => p.value));
    const y = (v: number) => H - ((v - min) / (max - min || 1)) * (H - 8) - 4;
    const d = pts.map((p, i) => `${i ? "L" : "M"}${(i * step).toFixed(1)},${y(p.value).toFixed(1)}`).join(" ");
    return (
      <>
        <svg className="ai-line" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
          <path d={d} />
        </svg>
        <div className="ai-line-axis" aria-hidden="true">
          <span>{pts[0].key}</span>
          <span>{pts[pts.length - 1].key}</span>
        </div>
        <ChartTable w={w} go={go} hidden />
      </>
    );
  }
  return (
    <ul className="ai-bars">
      {pts.map((p) => (
        <li key={p.key}>
          <span className="ai-bar-label">{link(p.link, go, p.key || "—")}</span>
          <span className="ai-bar-track" aria-hidden="true">
            <span className="ai-bar-fill" style={{ width: `${(Math.abs(p.value) / max) * 100}%` }} />
          </span>
          <span className="ai-bar-value">{formatValue(p.value, w.format)}</span>
        </li>
      ))}
    </ul>
  );
}

function ChartTable({ w, go, hidden }: { w: WidgetData; go: (h: string) => void; hidden?: boolean }) {
  return (
    <table className={hidden ? "ui-visually-hidden" : undefined}>
      <tbody>
        {(w.points ?? []).map((p) => (
          <tr key={p.key}>
            <th>{link(p.link, go, p.key)}</th>
            <td>{formatValue(p.value, w.format)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
