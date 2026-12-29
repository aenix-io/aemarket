// The Strategy section (/strategy/<tab>): the dashboard of a year's plan,
// the strategy's text, the month's facts and the plan file. Only visitors
// with the right to read the strategy see the section; the facts and the
// plan tabs are for those who may write it. ?year= opens another year,
// ?at= the dashboard as of a day.

import { lazy, Suspense } from "react";

import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { sectionHref, type Route } from "../routes";
import { DatePicker, EmptyState, ErrorState, Select, Skeleton } from "../ui";
import { useLoad } from "../crm/useLoad";
import { strategyApi } from "./api";
import "./strategy.css";

const DashboardTab = lazy(() => import("./Dashboard"));
const DocumentTab = lazy(() => import("./Document"));
const FactsTab = lazy(() => import("./Facts"));
const PlanTab = lazy(() => import("./Plan"));

export default function Strategy({ route }: { route: Route }) {
  const { state, setQuery, navigate } = useSales();
  const canRead = !!state.can_strategy_read || !!state.can_admin;
  const canWrite = !!state.can_strategy_write || !!state.can_admin;
  const years = useLoad(() => (canRead ? strategyApi.years() : Promise.resolve({ years: [], current: undefined })), [canRead]);
  const tab = route.sub ?? "dashboard";

  if (!canRead) {
    return (
      <div className="sales-page st-page" data-fb="strategy">
        <EmptyState icon="lock" text="The strategy is open only to the people an administrator gave the right to read it." />
      </div>
    );
  }
  if (years.error && !years.data) {
    return (
      <div className="sales-page st-page">
        <ErrorState text={`The strategy could not be loaded. ${years.error.detail}`} code={years.error.code} details={years.error.debug || years.error.raw} onRetry={() => void years.reload()} />
      </div>
    );
  }
  if (!years.data) {
    return (
      <div className="sales-page st-page">
        <Skeleton shape="card" count={4} />
      </div>
    );
  }
  const asked = Number(route.query.year);
  const year = Number.isInteger(asked) && asked > 0 ? asked : (years.data.current ?? new Date().getFullYear());
  const info = years.data.years.find((y) => y.year === year);
  const writeTab = tab === "facts" || tab === "plan";

  const head = (
    <header className="st-head">
      <h1 className="st-h1">Strategy {year}</h1>
      <HelpTip id="nav.strategy" />
      {years.data.years.length > 1 && (
        <Select
          label="Year"
          value={String(year)}
          onChange={(v) => setQuery({ year: v || undefined, at: undefined })}
          options={years.data.years.map((y) => ({ value: String(y.year), label: String(y.year) }))}
        />
      )}
      <span className="ui-toolbar-gap" />
      {tab === "dashboard" && info?.plan && (
        <span className="st-at">
          <span className="sales-muted">As of</span>
          <DatePicker label="As of" value={route.query.at ?? ""} placeholder="Today" today={state.today.date} onChange={(v) => setQuery({ at: v || undefined })} />
          <HelpTip id="strategy.at" />
        </span>
      )}
    </header>
  );

  let body;
  if (writeTab && !canWrite) {
    body = <EmptyState icon="lock" text="Entering the month's facts and changing the plan need the right to write the strategy. Ask an administrator for it." />;
  } else if (!info?.plan && tab !== "plan") {
    body = (
      <EmptyState
        icon="chart"
        text={`There is no plan for ${year} yet. ${canWrite ? "Import the plan and the text of the strategy on the Plan tab." : "Someone with the right to write the strategy imports it."}`}
        primary={canWrite ? { label: "Open the Plan tab", run: () => navigate(sectionHref("strategy", "plan", undefined, route.query.year ? { year: route.query.year } : {})) } : undefined}
      />
    );
  } else {
    const Tab = tab === "document" ? DocumentTab : tab === "facts" ? FactsTab : tab === "plan" ? PlanTab : DashboardTab;
    body = (
      <Suspense fallback={<Skeleton shape="card" count={4} />}>
        <Tab year={year} route={route} canWrite={canWrite} planError={info?.plan_error} onChanged={() => void years.reload()} />
      </Suspense>
    );
  }
  return (
    <div className="sales-page st-page" data-fb={`strategy.${tab}`}>
      {head}
      {body}
    </div>
  );
}

/** TabProps: what every tab of the section reads. */
export interface TabProps {
  year: number;
  route: Route;
  canWrite: boolean;
  /** planError: why the stored plan does not read, if it does not. */
  planError?: string;
  /** onChanged: the years' list is out of date (a plan was saved). */
  onChanged: () => void;
}
