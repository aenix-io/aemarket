// The shell's side of the assistant: the Assistant button of the top bar, the
// user's preferences applied to the sidebar ("My space" with the pinned
// dashboards, hidden and pinned sections), the start page, and the /my
// pages in place of the product's screen. AppShell calls usePersonalShell
// with its props; without the assistant the props pass through unchanged.

import { useEffect, useRef } from "react";

import type { AppShellProps, ShellSection } from "../AppShell";
import { Icon } from "../icons";
import { Tooltip } from "../Overlay";
import { formatKeys } from "../keys";
import { platformMac } from "../Overlay";
import { useAssistant } from "./context";
import { badgeCount, landingTarget, myRoute, myTab, personalSections } from "./logic";
import { MyScreen } from "./My";

export function usePersonalShell(props: AppShellProps): AppShellProps {
  const a = useAssistant();
  const path = typeof window === "undefined" ? "" : window.location.pathname;
  const first = useRef(path);
  const landed = useRef(false);
  const nav = props.navigate;

  useEffect(() => {
    a?.bindNavigate(nav);
  }, [a?.bindNavigate, nav]);
  useEffect(() => {
    a?.activate();
  }, [a?.activate]);

  // The start page: only on the first load at the product's home, and only
  // while the user has not gone anywhere else meanwhile.
  useEffect(() => {
    if (!a?.enabled || !a.loaded || landed.current) return;
    landed.current = true;
    const to = landingTarget(a.space.prefs, window.location.pathname);
    if (to && window.location.pathname === first.current && !window.location.search) nav(to);
  }, [a?.enabled, a?.loaded]);

  if (!a?.enabled) return props;
  const sections = personalSections(props.sections, a.space.prefs, a.space.dashboards, props.activeSection, (s): ShellSection => ({ ...s, icon: "sparkle" }));
  const my = myRoute(path);
  if (!my) return { ...props, sections };
  const title =
    my.page === "settings" ? "My settings" : my.page === "claude" ? "Connect your Claude" : my.page === "dashboard" ? (a.space.dashboards.find((d) => d.id === my.id)?.name ?? "Dashboard") : "My dashboards";
  return {
    ...props,
    sections,
    activeSection: "my",
    activeTab: myTab(path),
    pageTitle: `${title} · My space`,
    routeKey: `my:${path}`,
    children: <MyScreen path={path} />,
  };
}

/** AssistantButton: the top bar's entry to the proposals your Claude made
 *  and your alerts, with how many wait for you. */
export function AssistantButton() {
  const a = useAssistant();
  if (!a?.enabled) return null;
  const n = badgeCount(a.pending, a.unread);
  const parts = [a.pending ? `${a.pending} proposals waiting` : "", a.unread ? `${a.unread} unread alerts` : ""].filter(Boolean).join(", ");
  return (
    <Tooltip label="Proposals from your Claude, and your alerts" shortcut="mod+.">
      <button type="button" className="ui-ask-button" aria-keyshortcuts="Meta+Period Control+Period" aria-expanded={a.open} onClick={() => (a.open ? a.closePanel() : a.openPanel())}>
        <Icon name="sparkle" size={14} />
        <span className="ui-ask-label">Assistant</span>
        <span aria-hidden="true" className="ui-kbd ui-search-kbd ui-ask-kbd" data-kbd={formatKeys("mod+.", platformMac()).join(" ")} />
        {n > 0 && (
          <span className="ui-ask-badge" aria-label={parts}>
            {n}
          </span>
        )}
      </button>
    </Tooltip>
  );
}
