// ContentScreen: the open tab of the Content section.

import { Suspense } from "react";

import { CONTENT_TABS, type Route } from "../routes";
import { EmptyState } from "../ui/primitives";
import { CONTENT_PLACEHOLDERS, CONTENT_SCREENS } from "./screens";

export function ContentScreen({ route }: { route: Route }) {
  const tab = CONTENT_TABS.find((t) => t.tab === route.content) ?? CONTENT_TABS[0];
  const Built = CONTENT_SCREENS[tab.tab];
  if (Built) {
    return (
      <Suspense fallback={<p className="sales-center-note sales-muted" role="status">Loading…</p>}>
        <Built route={route} id={route.id} />
      </Suspense>
    );
  }
  return (
    <div className="sales-page" data-fb={`content.${tab.tab}`}>
      <EmptyState icon="note" text={`${CONTENT_PLACEHOLDERS[tab.tab]} The ${tab.label} screen is not built yet.`} />
    </div>
  );
}
