// The admins' notice that files of the data repository did not decode
// (/healthz, status "degraded"). Their records or settings are missing from
// the screens, and the server refuses writes to them until they are fixed,
// so whoever can fix the repository has to hear about it.
import { useEffect, useState } from "react";

type Health = { status?: string; broken_files?: string[] };

export function BrokenFilesBanner({ admin }: { admin: boolean }) {
  const [files, setFiles] = useState<string[]>([]);
  useEffect(() => {
    if (!admin) return;
    let live = true;
    const check = () =>
      fetch("/healthz", { credentials: "same-origin" })
        .then((r) => (r.ok ? (r.json() as Promise<Health>) : {}))
        .then((h: Health) => live && setFiles(h.broken_files ?? []))
        .catch(() => undefined);
    void check();
    const t = window.setInterval(check, 5 * 60_000);
    return () => {
      live = false;
      window.clearInterval(t);
    };
  }, [admin]);
  if (!admin || files.length === 0) return null;
  const list = files.join(", ");
  return (
    <p
      role="alert"
      data-testid="broken-files"
      style={{ margin: 0, padding: "8px 16px", background: "var(--danger-soft)", color: "var(--danger-emphasis)", fontSize: 13 }}
    >
      {files.length === 1 ? `The file ${list} in the data repository could not be read.` : `These files in the data repository could not be read: ${list}.`}{" "}
      What they hold is missing from the screens, and changes to it are refused until the files are fixed in the repository.
    </p>
  );
}
