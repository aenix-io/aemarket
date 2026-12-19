// The admins' operations screens inside Settings: Status (what needs
// attention), Trash (deletes, restorable for 30 days) and Activity log
// (bulk edits, revertible for 7 days); and the banner admins see on every
// screen while anything is red.

import { useEffect, useState } from "react";

import { EmptyState, ErrorState, Skeleton, StatusDot } from "../ui/primitives";
import { useToast } from "../ui/Toast";
import { bannerText, daysLeft, ENTITY_LABEL, opsApi, revertText, type OpsStatus, type StatusState, type UndoEntry } from "./opsApi";
import { errorText, useLoad } from "./useLoad";
import { count, formatDateTime, withZone } from "../ui/format";
import { userName } from "../users";

import "./forms.css";

const DOT: Record<StatusState, "ok" | "pending" | "failed"> = { ok: "ok", warn: "pending", red: "failed" };

/** when: an instant in the workspace's locale and zone, the zone named. */
function when(iso?: string): string {
  return iso ? withZone(formatDateTime(iso)) : "";
}

/** StatusSection lists what the server reports about itself. */
export function StatusSection() {
  const st = useLoad(() => opsApi.status(), []);
  if (st.error) {
    return <ErrorState text={`The status could not be loaded. ${errorText(st.error)}`} onRetry={() => void st.reload()} />;
  }
  if (!st.data) {
    return <Skeleton shape="row" count={5} columns={2} delay={0} />;
  }
  return (
    <div className="crm-set-section">
      <p className="ui-faint crm-set-lead">What the server reports about its data, its sending and its backups. A red line also shows as a bar above every screen for administrators.</p>
      <table className="fm-table">
        <thead>
          <tr>
            <th className="ui-micro">State</th>
            <th className="ui-micro">What it means</th>
            <th className="ui-micro">Since</th>
          </tr>
        </thead>
        <tbody>
          {st.data.items.map((i) => (
            <tr key={i.key}>
              <td>
                <StatusDot status={DOT[i.state]} label={i.title} />
              </td>
              <td>{i.detail}</td>
              <td className="fm-muted">{when(i.at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div>
        <button type="button" className="ui-btn" onClick={() => void st.reload()}>
          Check again
        </button>
      </div>
    </div>
  );
}

function UndoList({ kind }: { kind: "delete" | "bulk" }) {
  const toast = useToast();
  const list = useLoad(() => (kind === "delete" ? opsApi.trash() : opsApi.activityLog()), [kind]);
  const [busy, setBusy] = useState<string | null>(null);
  const now = new Date();
  const verb = kind === "delete" ? "Restore" : "Undo";
  const run = async (e: UndoEntry) => {
    setBusy(e.id);
    try {
      const r = await opsApi.revert(e.id);
      toast.toast({ tone: "success", text: revertText(r, kind === "delete" ? "Restored" : "Undone"), ms: r.skipped.length ? 10_000 : 4000 });
      await list.reload();
    } catch (err) {
      toast.toast({ tone: "error", text: `${kind === "delete" ? "The record was not restored" : "The change was not undone"}. ${errorText(err)}` });
    } finally {
      setBusy(null);
    }
  };
  if (list.error) {
    return <ErrorState text={`The list could not be loaded. ${errorText(list.error)}`} onRetry={() => void list.reload()} />;
  }
  if (!list.data) {
    return <Skeleton shape="row" count={6} columns={4} delay={0} />;
  }
  if (list.data.length === 0) {
    return (
      <EmptyState
        icon={kind === "delete" ? "trash" : "undo"}
        text={kind === "delete" ? "Nothing was deleted in the last 30 days." : "Nobody changed many records at once or imported a list in the last 7 days."}
      />
    );
  }
  return (
    <table className="fm-table">
      <thead>
        <tr>
          <th className="ui-micro">{kind === "delete" ? "Deleted" : "Change"}</th>
          <th className="ui-micro">By</th>
          <th className="ui-micro">When</th>
          <th className="ui-micro">{kind === "delete" ? "Kept for" : "Can be undone for"}</th>
          <th className="ui-micro">
            <span className="ui-visually-hidden">Action</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {list.data.map((e) => {
          const left = daysLeft(e.expires, now);
          return (
            <tr key={e.id}>
              <td>
                {kind === "delete" && e.kind === "merge" ? (
                  <>
                    <span className="fm-muted">{e.entity === "person" ? "Merged people" : "Merged companies"}</span> {e.title || e.summary}
                    {e.count > 1 && <span className="fm-muted">, {count(e.count - 1, "linked record")} moved</span>}
                  </>
                ) : kind === "delete" ? (
                  <>
                    <span className="fm-muted">{ENTITY_LABEL[e.entity ?? ""] ?? e.entity}</span> {e.title || e.summary}
                    {e.count > 1 && <span className="fm-muted"> with {count(e.count - 1, "linked record")}</span>}
                  </>
                ) : (
                  e.summary
                )}
              </td>
              <td>{userName(e.by)}</td>
              <td className="fm-muted">{when(e.at)}</td>
              <td className="fm-muted">{e.reverted_at ? `${kind === "delete" ? "Restored" : "Undone"} by ${userName(e.reverted_by ?? "")}` : `${count(left, "more day")}`}</td>
              <td>
                {e.reversible && (
                  <button type="button" className="ui-btn" disabled={busy !== null} onClick={() => void run(e)}>
                    {busy === e.id ? `${verb}…` : verb}
                  </button>
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** TrashSection: deleted records, restorable for 30 days. */
export function TrashSection() {
  return (
    <div className="crm-set-section">
      <p className="ui-faint crm-set-lead">
        Deleted companies, people, deals, tasks, notes, files and signals stay here for 30 days, and so do merges of two companies or two people. Restore puts the record back with the links the delete or the merge changed; a linked record someone changed since is left as it is.
      </p>
      <UndoList kind="delete" />
    </div>
  );
}

/** ActivitySection: bulk edits, revertible for 7 days. */
export function ActivitySection() {
  return (
    <div className="crm-set-section">
      <p className="ui-faint crm-set-lead">Changes made to many companies or people at once, and imports, can be undone for 7 days. Undo puts back the values each record had before and removes the records an import created; a record someone edited or linked to since is left as it is.</p>
      <UndoList kind="bulk" />
    </div>
  );
}

/** STATUS_POLL_MS: how often the admins' banner checks the status. */
const STATUS_POLL_MS = 5 * 60_000;

/** OpsBanner is the bar admins see while the status has a red line. */
export function OpsBanner({ onOpen }: { onOpen: () => void }) {
  const [status, setStatus] = useState<OpsStatus | null>(null);
  useEffect(() => {
    let live = true;
    const load = () =>
      opsApi
        .status()
        .then((s) => live && setStatus(s))
        .catch(() => undefined);
    void load();
    const t = window.setInterval(load, STATUS_POLL_MS);
    return () => {
      live = false;
      window.clearInterval(t);
    };
  }, []);
  const text = bannerText(status);
  if (!text) {
    return null;
  }
  return (
    <div className="ops-banner" role="status">
      <span>{text}</span>
      <button type="button" className="ui-btn ui-btn-ghost" onClick={onOpen}>
        Open the status
      </button>
    </div>
  );
}
