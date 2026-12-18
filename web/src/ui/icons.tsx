// The icon set of the CRM UI (crm-ux.md section 2.7): inline SVG on a 24×24
// grid, stroke="currentColor", stroke-width 1.75, round caps and joins.
//
// The drawings follow the Lucide icon set (https://lucide.dev), ISC License:
// Copyright (c) for portions of Lucide are held by Cole Bemis 2013-2022 as
// part of Feather (MIT). All other copyright (c) for Lucide are held by Lucide
// Contributors 2022. Permission to use, copy, modify, and/or distribute this
// software for any purpose with or without fee is hereby granted, provided
// that the above copyright notice and this permission notice appear in all
// copies. THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL
// WARRANTIES WITH REGARD TO THIS SOFTWARE.
//
// Each icon is a list of shapes in a compact notation, so the file stays
// small: "M…" is a path, "c cx cy r" a circle, "r x y w h rx" a rectangle,
// "l x1 y1 x2 y2" a line, "pl x,y x,y" a polyline, "pg x,y x,y" a polygon.

import type { CSSProperties, ReactElement } from "react";

const ICONS = {
  // navigation
  home: ["M3 10.5 12 3l9 7.5", "M5 9v11a1 1 0 0 0 1 1h4v-6h4v6h4a1 1 0 0 0 1-1V9"],
  inbox: ["pl 22,12 16,12 14,15 10,15 8,12 2,12", "M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"],
  deal: ["c 12 12 9", "M14.8 9A2 2 0 0 0 13 8h-2a2 2 0 0 0 0 4h2a2 2 0 0 1 0 4h-2a2 2 0 0 1-1.8-1", "M12 6v2", "M12 16v2"],
  company: ["M6 22V4a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v18Z", "M6 12H4a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2", "M18 9h2a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-2", "M10 6h4", "M10 10h4", "M10 14h4", "M10 18h4"],
  person: ["c 12 8 4", "M4 21v-1a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v1"],
  people: ["c 9 7 4", "M3 21v-2a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v2", "M16 3.13a4 4 0 0 1 0 7.75", "M21 21v-2a4 4 0 0 0-3-3.85"],
  pipeline: ["M3 5h4", "M3 12h8", "M3 19h13", "M10 5h11", "M14 12h7", "M19 19h2"],
  table: ["r 3 3 18 18 2", "M3 9h18", "M3 15h18", "M9 3v18"],
  board: ["r 3 3 18 18 2", "M9 3v18", "M15 3v18"],
  chart: ["M3 3v18h18", "M18 17V9", "M13 17V5", "M8 17v-3"],
  form: ["r 3 3 18 18 2", "M7 8h10", "M7 12h10", "M7 16h6"],
  mail: ["r 2 4 20 16 2", "M22 7l-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"],
  send: ["M22 2 11 13", "M22 2 15 22l-4-9-9-4Z"],
  sequence: ["c 6 6 3", "c 18 18 3", "M9 6h4a4 4 0 0 1 4 4v5"],
  settings: ["M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z", "c 12 12 3"],
  search: ["c 11 11 7", "M21 21l-4.3-4.3"],
  bell: ["M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9", "M10.3 21a1.94 1.94 0 0 0 3.4 0"],
  map: ["pg 3,6 9,3 15,6 21,3 21,18 15,21 9,18 3,21", "M9 3v15", "M15 6v15"],
  signal: ["M2 20h.01", "M7 20v-4", "M12 20v-8", "M17 20V8", "M22 4v16"],
  event: ["r 3 4 18 18 2", "M16 2v4", "M8 2v4", "M3 10h18", "M8 14h.01", "M12 14h.01", "M16 14h.01"],
  sidebar: ["r 3 3 18 18 2", "M9 3v18"],
  // objects
  task: ["r 3 3 18 18 2", "M9 12l2 2 4-4"],
  call: ["M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72c.13.96.36 1.9.7 2.81a2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45c.91.34 1.85.57 2.81.7A2 2 0 0 1 22 16.92z"],
  meeting: ["c 9 7 4", "M3 21v-2a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v2", "M16 11l2 2 4-4"],
  note: ["M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5Z", "pl 14,2 14,8 20,8", "M8 13h8", "M8 17h5"],
  file: ["M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z", "M14 2v4a2 2 0 0 0 2 2h4"],
  link: ["M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71", "M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"],
  linkedin: ["M16 8a6 6 0 0 1 6 6v7h-4v-7a2 2 0 0 0-4 0v7h-4v-7a6 6 0 0 1 6-6z", "r 2 9 4 12 0", "c 4 4 2"],
  calendar: ["r 3 4 18 18 2", "M16 2v4", "M8 2v4", "M3 10h18"],
  clock: ["c 12 12 10", "pl 12,6 12,12 16,14"],
  flag: ["M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z", "l 4 22 4 15"],
  star: ["pg 12,2 15.09,8.26 22,9.27 17,14.14 18.18,21.02 12,17.77 5.82,21.02 7,14.14 2,9.27 8.91,8.26"],
  tag: ["M12.59 2.59A2 2 0 0 0 11.17 2H4a2 2 0 0 0-2 2v7.17a2 2 0 0 0 .59 1.41l8.7 8.7a2.43 2.43 0 0 0 3.42 0l6.58-6.58a2.43 2.43 0 0 0 0-3.42z", "c 7.5 7.5 .5"],
  money: ["r 2 6 20 12 2", "c 12 12 2", "M6 12h.01", "M18 12h.01"],
  finance: ["M3 22h18", "M6 18v-7", "M10 18v-7", "M14 18v-7", "M18 18v-7", "M11.12 2.2a2 2 0 0 1 1.76 0l7.87 3.85c.47.23.31.95-.22.95H3.47c-.53 0-.69-.72-.22-.95z"],
  globe: ["c 12 12 10", "M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20", "M2 12h20"],
  phone: ["r 5 2 14 20 2", "M12 18h.01"],
  text: ["M4 7V4h16v3", "M9 20h6", "M12 4v16"],
  textarea: ["M17 6.1H3", "M21 12.1H3", "M15.1 18H3"],
  number: ["l 4 9 20 9", "l 4 15 20 15", "l 10 3 8 21", "l 16 3 14 21"],
  percent: ["l 19 5 5 19", "c 6.5 6.5 2.5", "c 17.5 17.5 2.5"],
  select: ["c 12 12 10", "M8 12l3 3 5-6"],
  multiselect: ["M10 6h11", "M10 12h11", "M10 18h11", "M3 6l1 1 2-2", "M3 12l1 1 2-2", "M3 18l1 1 2-2"],
  checkbox: ["r 3 3 18 18 2", "M8 12l3 3 5-6"],
  url: ["c 12 12 10", "M2 12h20", "M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"],
  email: ["c 12 12 4", "M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"],
  // actions
  plus: ["M12 5v14", "M5 12h14"],
  minus: ["M5 12h14"],
  edit: ["M12 20h9", "M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"],
  trash: ["M3 6h18", "M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6", "M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"],
  archive: ["r 2 3 20 5 1", "M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8", "M10 12h4"],
  copy: ["r 8 8 14 14 2", "M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"],
  check: ["M20 6 9 17l-5-5"],
  x: ["M18 6 6 18", "M6 6l12 12"],
  more: ["c 12 12 1", "c 19 12 1", "c 5 12 1"],
  "more-vertical": ["c 12 12 1", "c 12 5 1", "c 12 19 1"],
  drag: ["c 9 5 1", "c 9 12 1", "c 9 19 1", "c 15 5 1", "c 15 12 1", "c 15 19 1"],
  filter: ["pg 22,3 2,3 10,12.46 10,19 14,21 14,12.46"],
  sort: ["M3 16l4 4 4-4", "M7 20V4", "M21 8l-4-4-4 4", "M17 4v16"],
  "sort-asc": ["M12 19V5", "M5 12l7-7 7 7"],
  "sort-desc": ["M12 5v14", "M19 12l-7 7-7-7"],
  group: ["r 3 3 7 7 1", "r 14 3 7 7 1", "r 3 14 7 7 1", "r 14 14 7 7 1"],
  columns: ["r 3 3 18 18 2", "M12 3v18"],
  eye: ["M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z", "c 12 12 3"],
  "eye-off": ["M9.88 9.88a3 3 0 1 0 4.24 4.24", "M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68", "M6.61 6.61A13.53 13.53 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61", "l 2 2 22 22"],
  undo: ["M3 7v6h6", "M21 17a9 9 0 0 0-9-9 9 9 0 0 0-6 2.3L3 13"],
  snooze: ["c 12 13 8", "M12 9v4l2 2", "M5 3 2 6", "M22 6l-3-3"],
  reply: ["pl 9,17 4,12 9,7", "M20 18v-2a4 4 0 0 0-4-4H4"],
  forward: ["pl 15,17 20,12 15,7", "M4 18v-2a4 4 0 0 1 4-4h12"],
  attach: ["M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"],
  sparkle: ["M9.94 14.06 4 20", "M12 3l1.9 5.8a2 2 0 0 0 1.3 1.3L21 12l-5.8 1.9a2 2 0 0 0-1.3 1.3L12 21l-1.9-5.8a2 2 0 0 0-1.3-1.3L3 12l5.8-1.9a2 2 0 0 0 1.3-1.3Z"],
  play: ["pg 6,3 20,12 6,21"],
  pause: ["r 6 4 4 16 1", "r 14 4 4 16 1"],
  branch: ["l 6 3 6 15", "c 18 6 3", "c 6 18 3", "M18 9a9 9 0 0 1-9 9"],
  split: ["M16 3h5v5", "M8 3H3v5", "M12 22v-8.3a4 4 0 0 0-1.17-2.83L3 3", "M21 3l-7.83 7.83A4 4 0 0 0 12 13.66"],
  expand: ["pl 15,3 21,3 21,9", "pl 9,21 3,21 3,15", "l 21 3 14 10", "l 3 21 10 14"],
  external: ["M15 3h6v6", "M10 14 21 3", "M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"],
  keyboard: ["r 2 4 20 16 2", "M6 8h.01", "M10 8h.01", "M14 8h.01", "M18 8h.01", "M8 12h.01", "M12 12h.01", "M16 12h.01", "M7 16h10"],
  sun: ["c 12 12 4", "M12 2v2", "M12 20v2", "m4.93 4.93 1.41 1.41", "m17.66 17.66 1.41 1.41", "M2 12h2", "M20 12h2", "m6.34 17.66-1.41 1.41", "m19.07 4.93-1.41 1.41"],
  moon: ["M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"],
  trophy: ["M6 9H4.5a2.5 2.5 0 0 1 0-5H6", "M18 9h1.5a2.5 2.5 0 0 0 0-5H18", "M4 22h16", "M10 14.66V17c0 .55-.47.98-.97 1.21C7.85 18.75 7 20.24 7 22", "M14 14.66V17c0 .55.47.98.97 1.21C16.15 18.75 17 20.24 17 22", "M18 2H6v7a6 6 0 0 0 12 0V2Z"],
  // states
  alert: ["M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z", "M12 9v4", "M12 17h.01"],
  info: ["c 12 12 10", "M12 16v-4", "M12 8h.01"],
  lock: ["r 3 11 18 11 2", "M7 11V7a5 5 0 0 1 10 0v4"],
  spinner: ["M21 12a9 9 0 1 1-6.22-8.56"],
  dot: ["c 12 12 4"],
  "chevron-down": ["m6 9 6 6 6-6"],
  "chevron-up": ["m18 15-6-6-6 6"],
  "chevron-left": ["m15 18-6-6 6-6"],
  "chevron-right": ["m9 18 6-6-6-6"],
  "arrow-up": ["M12 19V5", "M5 12l7-7 7 7"],
  "arrow-down": ["M12 5v14", "M19 12l-7 7-7-7"],
  "arrow-left": ["M19 12H5", "M12 19l-7-7 7-7"],
  "arrow-right": ["M5 12h14", "M12 5l7 7-7 7"],
} as const satisfies Record<string, readonly string[]>;

export type IconName = keyof typeof ICONS;

/** ICON_NAMES lists the set, for the demo page and the tests. */
export const ICON_NAMES = Object.keys(ICONS) as IconName[];

function nums(s: string): number[] {
  return s
    .trim()
    .split(/[\s,]+/)
    .map(Number);
}

function shape(spec: string, key: number): ReactElement {
  const head = spec.slice(0, spec.indexOf(" "));
  const rest = spec.slice(spec.indexOf(" ") + 1);
  switch (head) {
    case "c": {
      const [cx, cy, r] = nums(rest);
      return <circle key={key} cx={cx} cy={cy} r={r} />;
    }
    case "r": {
      const [x, y, width, height, rx] = nums(rest);
      return <rect key={key} x={x} y={y} width={width} height={height} rx={rx} />;
    }
    case "l": {
      const [x1, y1, x2, y2] = nums(rest);
      return <line key={key} x1={x1} y1={y1} x2={x2} y2={y2} />;
    }
    case "pl":
      return <polyline key={key} points={rest} />;
    case "pg":
      return <polygon key={key} points={rest} />;
    default:
      return <path key={key} d={spec} />;
  }
}

export interface IconProps {
  name: IconName;
  size?: number;
  /** label makes the icon meaningful to assistive technology; without it the
   *  icon is decorative (aria-hidden) and the control carries the label. */
  label?: string;
  className?: string;
  style?: CSSProperties;
}

export function Icon({ name, size = 16, label, className, style }: IconProps) {
  const shapes = ICONS[name] as readonly string[];
  return (
    <svg
      className={className ? `ui-icon ${className}` : "ui-icon"}
      style={style}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
      data-icon={name}
    >
      {shapes.map((s, i) => shape(s, i))}
    </svg>
  );
}

/** FIELD_TYPE_ICON: the icon of each field type, used in column headers,
 *  field rows and the type list of the add-field flow. */
export const FIELD_TYPE_ICON: Record<string, IconName> = {
  text: "text",
  textarea: "textarea",
  number: "number",
  money: "money",
  percent: "percent",
  date: "calendar",
  select: "select",
  multiselect: "multiselect",
  checkbox: "checkbox",
  url: "url",
  email: "email",
  phone: "phone",
  company: "company",
  person: "person",
};
