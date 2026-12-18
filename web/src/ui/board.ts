// The pipeline board's model (crm-ux.md 5): column totals (count, sum and
// weighted sum in the report currency), rotting grades, card moves and the
// keyboard drag with its announcements. Pure.

import type { Money } from "./types";

export interface Stage {
  id: string;
  label: string;
  /** probability in percent (0–100): weighs the column's amount. */
  probability: number;
  /** rottingDays: a deal older than this in the stage is late; above twice
   *  the limit it is forgotten. Undefined: the stage does not rot. */
  rottingDays?: number;
}

export interface BoardCard {
  id: string;
  stage: string;
  title: string;
  company?: string;
  amount?: Money;
  /** close: the expected close date (ISO). */
  close?: string;
  /** nextTask: the next step; kind is the activity's (call, meeting, ...). */
  nextTask?: { text: string; due?: string; kind?: string };
  people?: string[];
  owner?: string;
  daysInStage: number;
  priority?: number;
  /** amountReport: the amount already in the report currency (the server's
   *  conversion); when set it is summed instead of amount × rate. */
  amountReport?: number;
  /** weighted: the card's own weighted amount in the report currency (a
   *  deal may carry its own probability); the stage's probability
   *  weighs the cards without one. */
  weighted?: number;
}

export interface Totals {
  count: number;
  sum: number;
  weighted: number;
}

/** columnTotals sums the cards of a stage in the report currency; rate gives
 *  the report-currency value of one unit of a currency (1 when unknown). */
export function columnTotals(cards: BoardCard[], stage: Stage, rate: (currency: string) => number = () => 1): Totals {
  let sum = 0;
  let count = 0;
  let weighted = 0;
  for (const c of cards) {
    if (c.stage !== stage.id) {
      continue;
    }
    count++;
    let v = 0;
    if (c.amountReport !== undefined) {
      v = c.amountReport;
    } else if (c.amount && c.amount.amount !== null) {
      v = c.amount.amount * rate(c.amount.currency);
    }
    sum += v;
    weighted += c.weighted ?? (v * stage.probability) / 100;
  }
  return { count, sum, weighted };
}

export type Rot = "none" | "late" | "forgotten";

/** rotting: late above the stage's limit, forgotten above twice the limit. */
export function rotting(card: BoardCard, stage: Stage): Rot {
  if (!stage.rottingDays) {
    return "none";
  }
  if (card.daysInStage > stage.rottingDays * 2) {
    return "forgotten";
  }
  return card.daysInStage > stage.rottingDays ? "late" : "none";
}

export function rotLabel(card: BoardCard, stage: Stage): string {
  return `${card.daysInStage} ${card.daysInStage === 1 ? "day" : "days"} in ${stage.label}`;
}

/** columnsOf: the card ids per stage in their current order. */
export function columnsOf(cards: BoardCard[], stages: Stage[]): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  for (const s of stages) {
    out[s.id] = [];
  }
  for (const c of cards) {
    (out[c.stage] ??= []).push(c.id);
  }
  return out;
}

/** moveCard places a card in a stage at an index counted without the card
 *  itself, and returns the cards in the new order with the stage updated. */
export function moveCard(cards: BoardCard[], id: string, stage: string, index: number): BoardCard[] {
  const card = cards.find((c) => c.id === id);
  if (!card) {
    return cards;
  }
  const rest = cards.filter((c) => c.id !== id);
  const moved = { ...card, stage, daysInStage: card.stage === stage ? card.daysInStage : 0 };
  const inStage = rest.filter((c) => c.stage === stage);
  const i = Math.max(0, Math.min(index, inStage.length));
  let at = rest.length;
  if (i < inStage.length) {
    at = rest.indexOf(inStage[i]);
  } else if (inStage.length > 0) {
    at = rest.indexOf(inStage[inStage.length - 1]) + 1;
  }
  rest.splice(at, 0, moved);
  return rest;
}

export interface KbdDrag {
  card: string;
  /** the column and slot the card would drop into. */
  col: number;
  index: number;
  /** where it started, for Esc. */
  fromCol: number;
  fromIndex: number;
}

/** kbdPick starts a keyboard drag of the card at col/index. */
export function kbdPick(card: string, col: number, index: number): KbdDrag {
  return { card, col, index, fromCol: col, fromIndex: index };
}

/** kbdMove moves the picked card: left/right between columns (keeping the
 *  slot when it exists), up/down within the column. sizes: the number of
 *  cards per column without the picked card. */
export function kbdMove(d: KbdDrag, key: "ArrowLeft" | "ArrowRight" | "ArrowUp" | "ArrowDown", sizes: number[]): KbdDrag {
  switch (key) {
    case "ArrowLeft":
    case "ArrowRight": {
      const col = Math.max(0, Math.min(sizes.length - 1, d.col + (key === "ArrowLeft" ? -1 : 1)));
      return { ...d, col, index: Math.min(d.index, sizes[col]) };
    }
    case "ArrowUp":
      return { ...d, index: Math.max(0, d.index - 1) };
    case "ArrowDown":
      return { ...d, index: Math.min(sizes[d.col], d.index + 1) };
  }
}

/** announce: the live-region sentence for a keyboard drag position. */
export function announce(title: string, stage: string, index: number, size: number, verb: "picked up" | "moved" | "dropped" | "cancelled"): string {
  if (verb === "cancelled") {
    return `${title}: move cancelled, back in ${stage}.`;
  }
  return `${title}, ${verb} ${verb === "picked up" ? "in" : "to"} ${stage}, position ${index + 1} of ${size}.`;
}
