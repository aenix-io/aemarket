// Search that ignores accents: "Julich" finds Jülich, "yazili" finds Yazılı,
// "Munchen" finds München. Letters of other scripts keep their identity
// (Cyrillic й stays й, only its case folds), the same rule as the server's
// pkg/sales Fold. Pure.

const SPECIAL: Record<string, string> = {
  ß: "ss",
  ẞ: "ss",
  ø: "o",
  Ø: "o",
  ł: "l",
  Ł: "l",
  ı: "i",
  đ: "d",
  Đ: "d",
  æ: "ae",
  Æ: "ae",
  œ: "oe",
  Œ: "oe",
  þ: "th",
  Þ: "th",
};

const MARK = /\p{M}/u;

/** fold: lower case without the accents of Latin letters. */
export function fold(s: string | undefined | null): string {
  if (!s) {
    return "";
  }
  let out = "";
  let latinBase = false;
  for (const ch of s.normalize("NFD")) {
    if (MARK.test(ch)) {
      if (!latinBase) {
        out += ch;
      }
      continue;
    }
    const sp = SPECIAL[ch];
    if (sp) {
      out += sp;
      latinBase = true;
      continue;
    }
    latinBase = ch.charCodeAt(0) < 0x250;
    out += ch;
  }
  return out
    .normalize("NFC")
    .toLowerCase()
    .replace(/i\u0307/g, "i");
}

/** foldIncludes: whether `text` contains `query`, accents and case aside. */
export function foldIncludes(text: string | undefined | null, query: string): boolean {
  return fold(text).includes(fold(query));
}
