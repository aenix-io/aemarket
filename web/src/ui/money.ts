// Money for inputs, cells and board totals: parsing what people type
// ("24k", "1.5m", "24 000", "24,000.50", "1 234,5"), formatting with the
// currency in the workspace's locale ("€24,000"), and the compact form of
// totals ("€84K"); the formatting itself is ui/format.ts.

import { csvSeparator, formatMoney as wholeMoney, formatMoneyCompact, formatNumber as localNumber } from "./format";

export const CURRENCIES = ["EUR", "USD", "GBP", "CHF", "CZK", "PLN", "KZT", "UZS", "AED", "RUB"] as const;

const SYMBOL: Record<string, string> = { EUR: "€", USD: "$", GBP: "£", CHF: "CHF ", CZK: "CZK ", PLN: "PLN ", KZT: "₸", UZS: "UZS ", AED: "AED ", RUB: "₽" };

export function currencySymbol(code: string): string {
  return SYMBOL[code] ?? `${code} `;
}

/** parseAmount reads a typed amount; null when it is not a number. A comma
 *  followed by one or two digits at the end is a decimal comma; otherwise
 *  commas, spaces and apostrophes group thousands. k, m and b multiply. */
export function parseAmount(input: string): number | null {
  let s = input
    .trim()
    .toLowerCase()
    .replace(/[€$£₸₽]/g, "")
    .replace(/^[a-z]{3}\s*/, "")
    .replace(/\s*[a-z]{3}$/, "")
    .trim();
  if (!s) {
    return null;
  }
  let mult = 1;
  const suffix = s.match(/([kmb])$/);
  if (suffix) {
    mult = suffix[1] === "k" ? 1e3 : suffix[1] === "m" ? 1e6 : 1e9;
    s = s.slice(0, -1).trim();
  }
  const neg = s.startsWith("-");
  if (neg) {
    s = s.slice(1);
  }
  if (csvSeparator() === ";" && /^\d{1,3}(\.\d{3})+(,\d+)?$/.test(s.replace(/[\s'\u00a0\u202f]/g, ""))) {
    // a decimal-comma locale writes 1.600 for one thousand six hundred
    s = s.replace(/[\s.'\u00a0\u202f]/g, "").replace(",", ".");
  } else if (/,\d{1,2}$/.test(s) && !/\.\d/.test(s)) {
    s = s.replace(/[\s.'\u00a0\u202f]/g, "").replace(",", ".");
  } else {
    s = s.replace(/[\s,'\u00a0\u202f]/g, "");
  }
  if (!/^\d*\.?\d+$/.test(s) && !/^\d+\.?$/.test(s)) {
    return null;
  }
  const n = Number(s) * mult;
  if (!Number.isFinite(n)) {
    return null;
  }
  return Math.round((neg ? -n : n) * 100) / 100;
}

/** formatMoney: "€24,000" — the whole amount in the workspace's locale;
 *  an em dash for an empty amount (ui/format.ts). */
export function formatMoney(amount: number | null | undefined, currency: string): string {
  return wholeMoney(amount, currency);
}

/** formatCompact: "€84K", "€1.2M" for column totals. */
export function formatCompact(amount: number, currency: string): string {
  return formatMoneyCompact(amount, currency);
}

/** formatNumber groups a number the locale's way, with up to two decimals
 *  (an amount being typed keeps its cents). */
export function formatNumber(n: number | null | undefined): string {
  return localNumber(n, 2);
}
