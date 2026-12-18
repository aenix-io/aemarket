// The changes between two versions of a text, for the editor's history and
// for "what Claude changed": the lines that stay, go and come, and inside
// a changed line the words that changed. Pure.

export type WordOp = { op: "same" | "del" | "add"; text: string };

export type DiffLine =
  | { kind: "same"; text: string }
  | { kind: "del"; text: string }
  | { kind: "add"; text: string }
  | { kind: "change"; words: WordOp[] };

/** lcsOps: the shortest edit of a into b, as kept, removed and added items.
 *  Common ends are taken first, so a long text with a few changes stays
 *  cheap. */
function lcsOps<T>(a: readonly T[], b: readonly T[]): { op: "same" | "del" | "add"; item: T }[] {
  let pre = 0;
  while (pre < a.length && pre < b.length && a[pre] === b[pre]) {
    pre++;
  }
  let suf = 0;
  while (suf < a.length - pre && suf < b.length - pre && a[a.length - 1 - suf] === b[b.length - 1 - suf]) {
    suf++;
  }
  const A = a.slice(pre, a.length - suf);
  const B = b.slice(pre, b.length - suf);
  const n = A.length;
  const m = B.length;
  const out: { op: "same" | "del" | "add"; item: T }[] = a.slice(0, pre).map((item) => ({ op: "same", item }));
  if (n * m > 4_000_000) {
    // Too large to align: the middle is shown as removed and added whole.
    out.push(...A.map((item) => ({ op: "del" as const, item })), ...B.map((item) => ({ op: "add" as const, item })));
  } else {
    const w = m + 1;
    const t = new Uint32Array((n + 1) * w);
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        t[i * w + j] = A[i] === B[j] ? t[(i + 1) * w + j + 1] + 1 : Math.max(t[(i + 1) * w + j], t[i * w + j + 1]);
      }
    }
    let i = 0;
    let j = 0;
    while (i < n && j < m) {
      if (A[i] === B[j]) {
        out.push({ op: "same", item: A[i] });
        i++;
        j++;
      } else if (t[(i + 1) * w + j] >= t[i * w + j + 1]) {
        out.push({ op: "del", item: A[i++] });
      } else {
        out.push({ op: "add", item: B[j++] });
      }
    }
    while (i < n) {
      out.push({ op: "del", item: A[i++] });
    }
    while (j < m) {
      out.push({ op: "add", item: B[j++] });
    }
  }
  out.push(...a.slice(a.length - suf).map((item) => ({ op: "same" as const, item })));
  return out;
}

/** wordDiff: the words of one line that stay, go and come; spaces are
 *  kept with the words so the line reads as written. */
export function wordDiff(a: string, b: string): WordOp[] {
  const split = (s: string) => s.match(/\s+|[^\s]+/g) ?? [];
  const out: WordOp[] = [];
  for (const { op, item } of lcsOps(split(a), split(b))) {
    const last = out[out.length - 1];
    if (last && last.op === op) {
      last.text += item;
    } else {
      out.push({ op, text: item });
    }
  }
  return out;
}

/** textDiff: the lines of the new text against the old one. A run of
 *  removed lines followed by as many or fewer added ones is shown as
 *  changed lines with the changed words marked. */
export function textDiff(before: string, after: string): DiffLine[] {
  const ops = lcsOps(before.replace(/\r\n/g, "\n").split("\n"), after.replace(/\r\n/g, "\n").split("\n"));
  const out: DiffLine[] = [];
  for (let k = 0; k < ops.length; ) {
    if (ops[k].op === "same") {
      out.push({ kind: "same", text: ops[k].item });
      k++;
      continue;
    }
    const del: string[] = [];
    const add: string[] = [];
    while (k < ops.length && ops[k].op !== "same") {
      (ops[k].op === "del" ? del : add).push(ops[k].item);
      k++;
    }
    const pairs = Math.min(del.length, add.length);
    for (let p = 0; p < pairs; p++) {
      out.push({ kind: "change", words: wordDiff(del[p], add[p]) });
    }
    for (const t of del.slice(pairs)) {
      out.push({ kind: "del", text: t });
    }
    for (const t of add.slice(pairs)) {
      out.push({ kind: "add", text: t });
    }
  }
  return out;
}

/** changeCount: how many lines changed, were removed or were added. */
export function changeCount(d: readonly DiffLine[]): number {
  return d.filter((l) => l.kind !== "same").length;
}

export type DiffBlock = { kind: "lines"; lines: DiffLine[]; from: number } | { kind: "skip"; count: number };

/** foldDiff: the changes with `context` unchanged lines around each and
 *  the long unchanged stretches folded into one line. Line numbers are
 *  those of the new text. */
export function foldDiff(d: readonly DiffLine[], context = 2): DiffBlock[] {
  const keep = d.map(() => false);
  d.forEach((l, i) => {
    if (l.kind !== "same") {
      for (let k = Math.max(0, i - context); k <= Math.min(d.length - 1, i + context); k++) {
        keep[k] = true;
      }
    }
  });
  const out: DiffBlock[] = [];
  let line = 1;
  for (let i = 0; i < d.length; ) {
    if (keep[i]) {
      const from = line;
      const lines: DiffLine[] = [];
      while (i < d.length && keep[i]) {
        lines.push(d[i]);
        if (d[i].kind !== "del") {
          line++;
        }
        i++;
      }
      out.push({ kind: "lines", lines, from });
    } else {
      let count = 0;
      while (i < d.length && !keep[i]) {
        count++;
        line++;
        i++;
      }
      out.push({ kind: "skip", count });
    }
  }
  return out;
}
