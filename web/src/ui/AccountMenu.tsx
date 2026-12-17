// The account menu at the right end of the header (crm-ux.md 3.1): the
// theme (system, light, dark), single-key shortcuts on or off, the shortcut
// sheet, the caller's own items (feedback mode, links) and sign out.

import { useRef, useState } from "react";

import { Icon } from "./icons";
import { Menu, Tooltip, type MenuItem } from "./Overlay";
import { useShortcutSheet, useSingleKeys } from "./Shortcuts";

export type ThemeChoice = "system" | "light" | "dark";

export interface AccountMenuProps {
  /** login: who is signed in, shown at the top of the menu. */
  login?: string;
  theme: ThemeChoice;
  onTheme: (t: ThemeChoice) => void;
  /** items: the caller's entries between the settings and sign out. */
  items?: MenuItem[];
  /** signOut: what "Sign out" does; omitted hides it. */
  signOut?: () => void;
}

const THEMES: { id: ThemeChoice; label: string }[] = [
  { id: "system", label: "System" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];

/** accountItems builds the menu; exported for tests. */
export function accountItems(p: AccountMenuProps, singleKeys: boolean, setSingleKeys: (on: boolean) => void, openSheet: () => void): MenuItem[] {
  const out: MenuItem[] = [];
  if (p.login) {
    out.push({ id: "who", label: `Signed in as ${p.login}`, disabled: true, icon: "person" });
    out.push({ id: "sep-who", label: "", divider: true });
  }
  out.push({
    id: "theme",
    label: "Theme",
    icon: p.theme === "dark" ? "moon" : "sun",
    hint: THEMES.find((t) => t.id === p.theme)?.label,
    items: THEMES.map((t) => ({ id: `theme-${t.id}`, label: t.label, checked: p.theme === t.id, run: () => p.onTheme(t.id) })),
  });
  out.push({ id: "single-keys", label: "Single-key shortcuts", checked: singleKeys, run: () => setSingleKeys(!singleKeys) });
  out.push({ id: "sheet", label: "Keyboard shortcuts", icon: "keyboard", shortcut: singleKeys ? "?" : undefined, run: openSheet });
  if (p.items?.length) {
    out.push({ id: "sep-items", label: "", divider: true }, ...p.items);
  }
  if (p.signOut) {
    out.push({ id: "sep-out", label: "", divider: true }, { id: "signout", label: "Sign out", run: p.signOut });
  }
  return out;
}

export function AccountMenu(p: AccountMenuProps) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [single, setSingle] = useSingleKeys();
  const { openSheet } = useShortcutSheet();
  return (
    <>
      <Tooltip label="Account and settings">
        <button
          ref={ref}
          type="button"
          className="ui-icon-btn ui-account-btn"
          aria-label="Account and settings"
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setOpen(true);
            }
          }}
        >
          <Icon name="person" />
        </button>
      </Tooltip>
      <Menu open={open} onClose={() => setOpen(false)} anchor={ref} items={accountItems(p, single, setSingle, openSheet)} label="Account and settings" align="end" />
    </>
  );
}
