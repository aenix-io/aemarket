// Money for inputs, cells and board totals: parsing what people type
// ("24k", "1.5m", "24 000", "24,000.50", "1 234,5"), formatting with the
// currency symbol and thin-space grouping ("€24 000"), and the compact form
// of totals ("€84k"). Pure.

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
  if (/,\d{1,2}$/.test(s) && !/\.\d/.test(s)) {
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

function group(n: number): string {
  const [int, frac] = Math.abs(n).toFixed(n % 1 === 0 ? 0 : 2).split(".");
  const g = int.replace(/\B(?=(\d{3})+(?!\d))/g, "\u202f");
  return `${n < 0 ? "−" : ""}${g}${frac ? `.${frac}` : ""}`;
}

/** formatMoney: "€24 000", "$60 000.50"; an em dash for an empty amount. */
export function formatMoney(amount: number | null | undefined, currency: string): string {
  if (amount === null || amount === undefined || Number.isNaN(amount)) {
    return "—";
  }
  return `${currencySymbol(currency)}${group(amount)}`;
}

/** formatCompact: "€84k", "€1.2m" for column totals. */
export function formatCompact(amount: number, currency: string): string {
  const abs = Math.abs(amount);
  const sign = amount < 0 ? "−" : "";
  const sym = currencySymbol(currency);
  if (abs >= 1e6) {
    return `${sign}${sym}${trim(abs / 1e6)}m`;
  }
  if (abs >= 1e3) {
    return `${sign}${sym}${trim(abs / 1e3)}k`;
  }
  return `${sign}${sym}${Math.round(abs)}`;
}

function trim(n: number): string {
  return n >= 100 ? String(Math.round(n)) : String(Math.round(n * 10) / 10);
}

/** formatNumber groups an integer or decimal with thin spaces. */
export function formatNumber(n: number | null | undefined): string {
  if (n === null || n === undefined || Number.isNaN(n)) {
    return "—";
  }
  return group(n);
}
