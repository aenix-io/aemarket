import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { AppProviders, AppShell, Bell } from "./AppShell";
import { Board } from "./Board";
import { DataTable } from "./DataTable";
import { DateCalendar, DatePicker } from "./DatePicker";
import { UIKitDemo } from "./Demo";
import { COLUMNS, DEAL_DEFS, DEAL_LAYOUT, DEAL_VALUES, DEMO_TODAY, demoCards, demoRows, ENV, KEY_FACTS, STAGES, TIMELINE, VIEWS } from "./demoData";
import { FieldEditor, FieldView } from "./FieldEditor";
import { Icon, ICON_NAMES } from "./icons";
import { MoneyInput } from "./MoneyInput";
import { Kbd, Menu, Modal } from "./Overlay";
import { Avatar, AvatarStack, Badge, Chip, EmptyState, ErrorState, Skeleton, Tabs } from "./primitives";
import { RecordFields } from "./RecordFields";
import { MultiSelect, Select } from "./Select";
import { PeekPanel } from "./SidePanel";
import { Composer, Timeline } from "./Timeline";
import { FIELD_TYPES } from "./types";

const html = (node: React.ReactElement) => renderToStaticMarkup(<AppProviders>{node}</AppProviders>);
const noop = () => undefined;

describe("UI kit components render", () => {
  it("draws every icon as an svg, hidden from screen readers unless labelled", () => {
    for (const n of ICON_NAMES) {
      expect(renderToStaticMarkup(<Icon name={n} />)).toContain("<svg");
    }
    expect(renderToStaticMarkup(<Icon name="bell" />)).toContain('aria-hidden="true"');
    expect(renderToStaticMarkup(<Icon name="bell" label="Reminders" />)).toContain('aria-label="Reminders"');
  });

  it("renders primitives with their roles", () => {
    const out = renderToStaticMarkup(
      <>
        <Badge tone="danger">3</Badge>
        <Chip hue="blue" onRemove={noop}>GPU</Chip>
        <Avatar name="Anna Schmidt" />
        <AvatarStack names={["A B", "C D", "E F", "G H", "I J"]} max={3} />
        <Tabs label="Record" idBase="t" value="a" onChange={noop} items={[{ id: "a", label: "Activity" }, { id: "b", label: "Mail", count: 2 }]} />
        <EmptyState icon="deal" text="No deals yet." primary={{ label: "New deal", run: noop }} />
        <ErrorState text="Could not load." onRetry={noop} />
        <Skeleton shape="row" delay={0} />
        <Kbd keys="mod+k" />
      </>,
    );
    expect(out).toContain('role="tablist"');
    expect(out).toContain('aria-selected="true"');
    expect(out).toContain("AS");
    expect(out).toContain("+2");
    expect(out).toContain("Retry");
    expect(out).toContain("No deals yet.");
  });

  it("renders a menu and a modal as dialogs with roles", () => {
    const out = html(
      <>
        <Menu open onClose={noop} anchor={{ current: null }} items={[{ id: "e", label: "Edit", run: noop }, { id: "d", label: "Delete", danger: true, run: noop }]} label="Actions" />
        <Modal open onClose={noop} title="New deal">
          <p>Body</p>
        </Modal>
      </>,
    );
    expect(out).toContain('role="menu"');
    expect(out).toContain('role="menuitem"');
    expect(out).toContain('role="dialog"');
    expect(out).toContain('aria-modal="true"');
  });

  it("renders the inputs", () => {
    const out = html(
      <>
        <Select label="Stage" options={[{ value: "a", label: "Alpha", color: "blue" }]} value="a" onChange={noop} />
        <MultiSelect label="Labels" options={[{ value: "a", label: "Alpha" }]} value={["a"]} onChange={noop} />
        <DatePicker label="Close" value="2027-01-15" onChange={noop} today={DEMO_TODAY} />
        <DateCalendar label="Close" value="2027-01-15" onPick={noop} today={DEMO_TODAY} />
        <MoneyInput label="Amount" value={{ amount: 24000, currency: "EUR" }} onChange={noop} />
      </>,
    );
    expect(out).toContain("Alpha");
    expect(out).toContain('role="grid"');
    expect(out).toContain("15 Jan");
  });

  it("shows and edits every field type", () => {
    for (const type of FIELD_TYPES) {
      const def = { key: "f", entity: "deal" as const, label: "F", type, options: [{ value: "a", label: "Alpha" }] };
      expect(() => html(<FieldView def={def} value={null} env={ENV} />)).not.toThrow();
      expect(() => html(<FieldEditor def={def} value={null} env={ENV} anchor={{ current: null }} onCommit={noop} onCancel={noop} />)).not.toThrow();
    }
  });

  it("renders the record table as a grid with only the visible rows", () => {
    const rows = demoRows(500);
    const out = html(
      <DataTable noun={["deal", "deals"]} icon="deal" columns={COLUMNS} rows={rows} env={ENV} views={VIEWS} activeView="all" onActiveViewChange={noop} onViewsChange={noop} onOpen={noop} onCellChange={noop} pinned="title" height={400} />,
    );
    expect(out).toContain('role="grid"');
    expect(out).toContain(`aria-rowcount="${rows.length + 1}"`);
    expect((out.match(/role="row"/g) ?? []).length).toBeLessThan(80);
    expect(out).toContain("All open");
  });

  it("renders the board with totals, drop zones and accessible cards", () => {
    const out = html(<Board stages={STAGES} cards={demoCards(demoRows())} currency="EUR" today={DEMO_TODAY} onMove={noop} onWon={noop} onLost={noop} onOpen={noop} />);
    for (const s of STAGES) {
      expect(out).toContain(s.label);
    }
    expect(out).toContain('aria-roledescription="Draggable deal"');
    expect(out).toContain('aria-live="assertive"');
    expect(out).toContain("Won");
  });

  it("renders record fields with key facts, sections and drag handles", () => {
    const out = html(<RecordFields entity="deal" layout={DEAL_LAYOUT} defs={DEAL_DEFS} values={DEAL_VALUES} env={ENV} canEdit canEditLayout keyFacts={KEY_FACTS} onChange={noop} onLayoutChange={noop} onAddField={noop} />);
    expect(out).toContain("Billing");
    expect(out).toContain("Add field");
    expect(out).toContain("€24\u202f000");
    expect(out).toContain("data-drag-id");
  });

  it("renders the timeline, the composer and the peek panel", () => {
    const out = html(
      <>
        <Composer recordKey="t" today={DEMO_TODAY} mailboxes={[]} onSubmit={noop} startOpen />
        <Timeline items={TIMELINE} today={DEMO_TODAY} />
        <PeekPanel label="Deal" title="Acme — PoC" position="2 of 9" onClose={noop} onExpand={noop}>
          body
        </PeekPanel>
      </>,
    );
    expect(out).toContain("Their cluster runs on Talos");
    expect(out).toContain('role="tablist"');
    expect(out).toContain("2 of 9");
    expect(out).toContain('aria-modal="false"');
  });

  it("renders the shell with sections, tabs and the palette button", () => {
    const out = html(
      <AppShell
        brand={<span>aemarket</span>}
        sections={[
          { id: "d", label: "Dream 100", icon: "star", href: "/", tabs: [{ id: "map", label: "Map", href: "/map" }] },
          { id: "crm", label: "CRM", icon: "deal", href: "/crm/deals", tabs: [] },
          { id: "help", label: "Help", icon: "info", href: "/help", tabs: [], bottom: true },
        ]}
        activeSection="d"
        activeTab="map"
        navigate={noop}
        bell={<Bell count={3}>none</Bell>}
      >
        page
      </AppShell>,
    );
    expect(out).toContain('aria-label="Sections"');
    expect(out).toContain('aria-current="page"');
    expect(out).toContain("Search or run a command");
    expect(out).toContain("Reminders, 3 new");
  });

  it("renders the whole /ui page", () => {
    const out = html(<UIKitDemo />);
    expect(out).toContain("CRM UI kit");
    expect(out).toContain("Pipeline board");
  });
});
