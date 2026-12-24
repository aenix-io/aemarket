// The Portal tab of a company: for each connected portal the state of the
// link, whom guests see as their contact, the guests with the end of their
// access, and what an employee decides about them: to invite, to extend, to
// close. "Closed" is said only when the portal confirmed it.

import { useEffect, useId, useState, type ReactNode } from "react";

import { useSales } from "../context";
import { formatDate, formatLong } from "../ui/dates";
import { count, dayOf, formatDateTime } from "../ui/format";
import { Icon } from "../ui/icons";
import { Modal } from "../ui/Overlay";
import { Avatar, Badge, EmptyState, ErrorState, Skeleton, StatusDot } from "../ui/primitives";
import { Select } from "../ui/Select";
import { useToast } from "../ui/Toast";
import { errorText, type Load } from "./useLoad";
import { portalApi, type AddressWarning, type CompanyPortal, type Effect, type Face, type PortalCandidate, type PortalLink, type PortalMember, type PortalSpace } from "./portalApi";
import "./portal.css";

const FACE: Record<Face, string> = { client: "Client portal", partner: "Partner portal" };

const REASON: Record<string, string> = {
  employee: "closed by an employee",
  left: "left the company",
  excluded: "excluded in the CRM",
  deleted: "deleted from the CRM",
  company_deleted: "the company was deleted",
  replaced: "replaced by an invitation to another address",
  space_closed: "the whole portal was closed",
  restored: "closed at the portal before the CRM was restored",
};

const EFFECT: Record<Effect, string> = {
  stays_closed: "stays closed: it was closed after the backup",
  loses_access: "loses access: the CRM has no record of this invitation",
  new_term: "gets the term the CRM has now",
  gets_access: "gets access",
};

/** warningText: what to think about before inviting an address. */
export function warningText(w: AddressWarning, p: PortalCandidate, company: string, domain?: string): string {
  if (w === "free_mail") {
    return `${p.email} is at a public mail provider, so it does not prove that ${p.name} works at ${company}.`;
  }
  return domain ? `${p.email} is not at ${domain}, the domain of ${company}.` : `${company} has no domain on record, so ${p.email} cannot be compared with it.`;
}

/** PortalTab: the panel; portal is loaded by the record, which shows the
 *  tab only when a portal is connected. */
export function PortalTab({ company, portal }: { company: { id: string; name: string; domain?: string }; portal: Load<CompanyPortal> }) {
  const { data, error, reload } = portal;
  // While something waits for the portal, the page follows it closely; it
  // looks now and then whether an invited person has signed in.
  const members = data?.spaces.flatMap((s) => s.members) ?? [];
  const waiting = !!data && (data.links.some((l) => l.state !== "ok") || members.some((m) => m.unconfirmed));
  const every = waiting ? 3000 : members.some((m) => m.state === "invited") ? 15_000 : 0;
  useEffect(() => {
    if (every === 0) {
      return;
    }
    const t = window.setInterval(() => void reload(), every);
    return () => window.clearInterval(t);
  }, [every, reload]);
  if (!data) {
    return error ? <ErrorState text={`The portals could not be loaded: ${errorText(error)}`} onRetry={() => void reload()} /> : <Skeleton shape="row" count={4} columns={3} />;
  }
  return (
    <div className="pt">
      {data.links.map((l) => (
        <FaceSection key={l.face} link={l} company={company} data={data} reload={reload} />
      ))}
    </div>
  );
}

function FaceSection({ link, company, data, reload }: { link: PortalLink; company: { id: string; name: string; domain?: string }; data: CompanyPortal; reload: () => Promise<unknown> }) {
  const [inviting, setInviting] = useState<{ person?: string; replace?: boolean } | null>(null);
  const [editing, setEditing] = useState(false);
  const own = data.spaces.filter((s) => s.face === link.face);
  const space = own.find((s) => s.state !== "closed");
  const members = space?.members ?? [];
  const live = members.filter((m) => m.state !== "revoked" || m.unconfirmed);
  const past = own.flatMap((s) => s.members).filter((m) => m.state === "revoked" && !m.unconfirmed);
  const canInvite = data.can_manage && space?.state !== "closing";
  const title = FACE[link.face];
  return (
    <section className="pt-face" aria-label={title}>
      <header className="pt-head">
        <h3>{title}</h3>
        <LinkStatus link={link} />
        {canInvite && live.length > 0 && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => setInviting({})}>
            <Icon name="plus" size={14} /> Invite
          </button>
        )}
      </header>
      <LinkTrouble link={link} canConfirm={data.can_confirm} reload={reload} />
      {space && (
        <p className="pt-line">
          <span>
            {space.contact ? (
              <>
                Guests see <strong>{space.contact.name}</strong>
                {space.title ? `, ${space.title},` : ""} as their contact.
              </>
            ) : (
              "Guests have no contact here now."
            )}{" "}
            Letters are in {space.language === "ru" ? "Russian" : "English"}.
          </span>
          {data.can_manage && space.state === "open" && (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => setEditing(true)}>
              Change
            </button>
          )}
          {link.address && (
            <a className="ui-link" href={link.address} target="_blank" rel="noopener noreferrer">
              {link.address.replace("https://", "")}
            </a>
          )}
        </p>
      )}
      {space?.needs_responsible && (
        <p className="pt-note">{space.contact?.name ?? space.responsible} may not manage portals any more. The guests keep their access, but nobody new can be invited until another employee is named as the contact.</p>
      )}
      {live.length === 0 ? (
        <EmptyState
          icon="globe"
          text={`Nobody from ${company.name} has access to the ${title.toLowerCase()}.`}
          primary={canInvite ? { label: "Invite a person", run: () => setInviting({}) } : undefined}
        />
      ) : (
        <ul className="pt-list">
          {live.map((m) => (
            <Member key={m.id} m={m} face={link.face} canManage={data.can_manage} usual={data.days[link.face]} reload={reload} onNewAddress={() => setInviting({ person: m.person_id, replace: true })} />
          ))}
        </ul>
      )}
      {past.length > 0 && (
        <details className="pt-closed">
          <summary>{count(past.length, "closed access", "closed accesses")}</summary>
          <ul className="pt-list">
            {past.map((m) => (
              <PastMember key={m.id} m={m} />
            ))}
          </ul>
        </details>
      )}
      {inviting && <InviteDialog face={link.face} company={company} data={data} space={space} preset={inviting} onClose={() => setInviting(null)} reload={reload} />}
      {editing && space && <ContactDialog space={space} data={data} onClose={() => setEditing(false)} reload={reload} />}
    </section>
  );
}

function LinkStatus({ link }: { link: PortalLink }) {
  const { today } = useSales();
  switch (link.state) {
    case "ok":
      if (link.refused?.length) {
        return <StatusDot status="failed" label={`Up to date, except ${count(link.refused.length, "record", "records")}`} />;
      }
      return <StatusDot status="ok" label={link.completed_at ? `Up to date, checked ${formatDateTime(link.completed_at, today)}` : "Up to date"} />;
    case "starting":
      return <StatusDot status="pending" label="Connecting" />;
    case "failing":
      return <StatusDot status="failed" label="The portal does not answer" />;
    case "stopped":
      return <StatusDot status="failed" label="Waits for a decision" />;
  }
}

function LinkTrouble({ link, canConfirm, reload }: { link: PortalLink; canConfirm: boolean; reload: () => Promise<unknown> }) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  if (link.state === "failing") {
    return (
      <div className="pt-note" role="status">
        <p>
          Changes wait here and are delivered as soon as the portal answers. {link.unavailable ? "Guests cannot enter: the portal lets nobody in without a fresh list of who may." : "After 15 minutes without an answer the portal lets nobody in."}
        </p>
        {link.error && (
          <details>
            <summary>What went wrong, for an administrator</summary>
            <p>{link.error}</p>
          </details>
        )}
      </div>
    );
  }
  if (link.state === "ok" && link.refused?.length) {
    return (
      <div className="pt-note" role="status">
        <p>The portal did not take these records. Everything else is delivered, and closing an access works as before. Correct the record in the CRM; it is sent again every minute.</p>
        <ul>
          {link.refused.map((r, i) => (
            <li key={i}>
              <strong>{r.name || r.organization || "A record"}</strong>
              {r.name && r.organization ? `, ${r.organization}` : ""}: {r.reason}
            </li>
          ))}
        </ul>
      </div>
    );
  }
  const d = link.difference;
  if (link.state !== "stopped" || !d) {
    return null;
  }
  const confirm = async () => {
    setBusy(true);
    try {
      await portalApi.confirm(link.face, d.id);
      toast.toast({ tone: "success", text: "The portal follows the CRM again." });
    } catch (e) {
      toast.toast({ tone: "error", text: errorText(e) });
    }
    await reload();
    setBusy(false);
  };
  return (
    <div className="pt-note" role="alert">
      <p>
        The CRM and the portal disagree about who has access. This happens when one of them was restored from a backup. Nothing is delivered until an administrator confirms{link.unavailable ? ", and guests cannot enter" : ""}. Closing an access works as before.
      </p>
      {d.items.length === 0 ? (
        <p>After the confirmation nobody gains or loses access.</p>
      ) : (
        <>
          <p>After the confirmation:</p>
          <ul>
            {d.items.map((it) => (
              <li key={it.membership}>
                <strong>{it.name || it.email || "A guest"}</strong>
                {it.name && it.email ? ` (${it.email})` : ""}
                {it.organization ? `, ${it.organization},` : ""} {EFFECT[it.effect]}.
              </li>
            ))}
          </ul>
        </>
      )}
      {canConfirm ? (
        <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void confirm()}>
          Confirm and deliver
        </button>
      ) : (
        <p>Ask an administrator to open this tab and confirm.</p>
      )}
    </div>
  );
}

const STATE: Record<PortalMember["state"], { word: string; tone: "neutral" | "success" | "warning" }> = {
  invited: { word: "Invited", tone: "neutral" },
  active: { word: "Active", tone: "success" },
  expired: { word: "Expired", tone: "warning" },
  revoked: { word: "Closing", tone: "warning" },
};

function Member({ m, face, canManage, usual, reload, onNewAddress }: { m: PortalMember; face: Face; canManage: boolean; usual: number; reload: () => Promise<unknown>; onNewAddress: () => void }) {
  const { today } = useSales();
  const [dialog, setDialog] = useState<"extend" | "close" | null>(null);
  const end = dayOf(m.expires_at);
  const s = STATE[m.state];
  const name = m.name || m.email;
  return (
    <li className="pt-member">
      <Avatar name={name} size={28} />
      <div className="pt-who">
        <div>
          <span className="pt-name">{name}</span>
          <Badge tone={s.tone}>{s.word}</Badge>
        </div>
        <div className="ui-faint">
          <span>{m.email}</span>
          {m.state !== "revoked" && <span title={formatLong(end)}>{m.state === "expired" ? `ended ${formatDate(end, today)}` : `until ${formatDate(end, today)}`}</span>}
          {m.state === "invited" && <span>has not signed in yet</span>}
        </div>
      </div>
      {canManage && m.state !== "revoked" && (
        <div className="pt-actions">
          <button type="button" className="ui-btn ui-btn-small" aria-label={`Extend the access of ${name}`} onClick={() => setDialog("extend")}>
            Extend
          </button>
          <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-label={`Close the access of ${name}`} onClick={() => setDialog("close")}>
            Close access
          </button>
        </div>
      )}
      {m.unconfirmed && (
        <p className="pt-extra" role="status">
          The portal has not confirmed yet that this access is closed. It is being told again until it does.
        </p>
      )}
      {m.card_email && (
        <p className="pt-extra">
          The card now has {m.card_email}, but {name} still signs in with {m.email}.{" "}
          {canManage && (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={onNewAddress}>
              Invite the new address
            </button>
          )}
        </p>
      )}
      {dialog === "extend" && <ExtendDialog m={m} name={name} usual={usual} onClose={() => setDialog(null)} reload={reload} />}
      {dialog === "close" && <CloseDialog m={m} name={name} face={face} onClose={() => setDialog(null)} reload={reload} />}
    </li>
  );
}

function PastMember({ m }: { m: PortalMember }) {
  const { today } = useSales();
  const name = m.name || m.email || "A deleted person";
  return (
    <li className="pt-member">
      <Avatar name={name} size={28} />
      <div className="pt-who">
        <div>{name}</div>
        <div className="ui-faint">
          {m.email && m.name && <span>{m.email}</span>}
          <span>
            {m.revoked_at ? `${formatDate(dayOf(m.revoked_at), today)}: ` : ""}
            {REASON[m.reason ?? ""] ?? "closed"}
          </span>
        </div>
      </div>
    </li>
  );
}

const TERMS = [30, 90, 180, 365];

function TermSelect({ usual, value, onChange }: { usual: number; value: number; onChange: (days: number) => void }) {
  const options = [...new Set([usual, ...TERMS])].sort((a, b) => a - b).map((d) => ({ value: String(d), label: `${d === 365 ? "1 year" : `${d} days`}${d === usual ? " (usual)" : ""}` }));
  return <Select label="Access lasts" options={options} value={String(value)} onChange={(v) => v && onChange(Number(v))} />;
}

/** FormDialog: a dialog with one action, its error and Enter to send. */
function FormDialog({ title, action, danger, blocked, onClose, run, children }: { title: string; action: string; danger?: boolean; blocked?: boolean; onClose: () => void; run: () => Promise<void>; children: ReactNode }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const send = async () => {
    if (busy || blocked) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      await run();
      onClose();
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={title}
      width={480}
      footer={
        <>
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={`ui-btn ${danger ? "ui-btn-danger" : "ui-btn-primary"}`} disabled={busy || blocked} onClick={() => void send()}>
            {busy ? "Waiting for the portal…" : action}
          </button>
        </>
      }
    >
      <form
        className="pt-form"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        {children}
        {error && (
          <p className="ui-field-error" role="alert">
            {error}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}

function ExtendDialog({ m, name, usual, onClose, reload }: { m: PortalMember; name: string; usual: number; onClose: () => void; reload: () => Promise<unknown> }) {
  const { today } = useSales();
  const toast = useToast();
  const [days, setDays] = useState(usual);
  return (
    <FormDialog
      title={`Extend the access of ${name}`}
      action="Extend"
      onClose={onClose}
      run={async () => {
        const x = await portalApi.extend(m.id, days);
        toast.toast({ tone: "success", text: `${name} has access until ${formatDate(dayOf(x.expires_at), today)}.` });
        await reload();
      }}
    >
      <div className="ui-form-row">
        <span>Access lasts</span>
        <TermSelect usual={usual} value={days} onChange={setDays} />
      </div>
      <p className="ui-faint">The new term counts from today.</p>
    </FormDialog>
  );
}

function CloseDialog({ m, name, face, onClose, reload }: { m: PortalMember; name: string; face: Face; onClose: () => void; reload: () => Promise<unknown> }) {
  const toast = useToast();
  return (
    <FormDialog
      title={`Close the access of ${name}?`}
      action="Close access"
      danger
      onClose={onClose}
      run={async () => {
        const x = await portalApi.close(m.id);
        toast.toast(x.closed ? { tone: "success", text: `The access of ${name} is closed.` } : { tone: "error", text: x.detail });
        await reload();
      }}
    >
      <p>
        {name} is signed out of the {FACE[face].toLowerCase()} at once, on every device. What they have already downloaded stays with them. To let them in again, send a new invitation.
      </p>
    </FormDialog>
  );
}

function ContactFields({ data, responsible, title, language, onResponsible, onTitle, onLanguage }: { data: CompanyPortal; responsible: string | null; title: string; language: string; onResponsible: (v: string) => void; onTitle: (v: string) => void; onLanguage: (v: string) => void }) {
  return (
    <>
      <div className="ui-form-row">
        <span>Their contact</span>
        <Select label="Their contact" options={data.employees.map((e) => ({ value: e.login, label: e.name }))} value={responsible} onChange={(v) => v && onResponsible(v)} placeholder="Choose an employee" />
      </div>
      <label className="ui-form-row">
        <span>Position</span>
        <input className="ui-input" value={title} maxLength={100} onChange={(e) => onTitle(e.target.value)} placeholder="As guests see it, for example Account manager" />
      </label>
      <div className="ui-form-row">
        <span>Letters in</span>
        <Select
          label="Letters in"
          options={[
            { value: "en", label: "English" },
            { value: "ru", label: "Russian" },
          ]}
          value={language}
          onChange={(v) => v && onLanguage(v)}
        />
      </div>
    </>
  );
}

function ContactDialog({ space, data, onClose, reload }: { space: PortalSpace; data: CompanyPortal; onClose: () => void; reload: () => Promise<unknown> }) {
  const known = data.employees.some((e) => e.login === space.responsible);
  const [responsible, setResponsible] = useState<string | null>(known ? space.responsible : null);
  const [title, setTitle] = useState(space.title ?? "");
  const [language, setLanguage] = useState<string>(space.language);
  return (
    <FormDialog
      title="Whom guests see"
      action="Save"
      blocked={!responsible}
      onClose={onClose}
      run={async () => {
        await portalApi.setSpace(space.id, { responsible: responsible ?? undefined, title: title.trim(), language });
        await reload();
      }}
    >
      <ContactFields data={data} responsible={responsible} title={title} language={language} onResponsible={setResponsible} onTitle={setTitle} onLanguage={setLanguage} />
    </FormDialog>
  );
}

function InviteDialog({ face, company, data, space, preset, onClose, reload }: { face: Face; company: { id: string; name: string; domain?: string }; data: CompanyPortal; space?: PortalSpace; preset: { person?: string; replace?: boolean }; onClose: () => void; reload: () => Promise<unknown> }) {
  const { state } = useSales();
  const toast = useToast();
  const checkId = useId();
  const inside = new Set((space?.members ?? []).filter((m) => m.state !== "revoked").map((m) => m.person_id));
  const people = data.people.filter((p) => p.email && (!inside.has(p.id) || p.id === preset.person));
  const silent = data.people.filter((p) => !p.email);
  const can = (login: string | undefined) => (login && data.employees.some((e) => e.login === login) ? login : null);
  const [person, setPerson] = useState<string | null>(preset.person ?? (people.length === 1 ? people[0].id : null));
  const [days, setDays] = useState(data.days[face]);
  const [responsible, setResponsible] = useState<string | null>(can(space?.responsible) ?? can(state.me));
  const [title, setTitle] = useState(space?.title ?? "");
  const [language, setLanguage] = useState<string>(space?.language ?? "en");
  const [checked, setChecked] = useState(false);
  const p = people.find((x) => x.id === person);
  const warnings = p?.warnings ?? [];
  if (people.length === 0) {
    return (
      <Modal open onClose={onClose} title={`Invite to the ${FACE[face].toLowerCase()}`} width={480}>
        <p>
          {silent.length > 0
            ? `${silent.map((x) => x.name).join(", ")} ${silent.length === 1 ? "has" : "have"} no email address on record. Add it to the person's card first: it is what they sign in with.`
            : `There is nobody else from ${company.name} on record. Add the person to the company first.`}
        </p>
      </Modal>
    );
  }
  return (
    <FormDialog
      title={`Invite to the ${FACE[face].toLowerCase()}`}
      action="Send the invitation"
      blocked={!p || !responsible || (warnings.length > 0 && !checked)}
      onClose={onClose}
      run={async () => {
        if (!p?.email || !responsible) {
          return;
        }
        await portalApi.invite(company.id, { face, person_id: p.id, email: p.email, days, responsible, title: title.trim() || undefined, language, confirmed_warnings: warnings, replace: preset.replace });
        toast.toast({ tone: "success", text: `${p.name} is invited as ${p.email}.` });
        await reload();
      }}
    >
      <div className="ui-form-row">
        <span>Person</span>
        <Select
          label="Person"
          options={people.map((x) => ({ value: x.id, label: x.name, hint: [x.title, x.email].filter(Boolean).join(" · ") }))}
          value={person}
          onChange={(v) => {
            setPerson(v);
            setChecked(false);
          }}
          placeholder="Choose a person"
        />
      </div>
      {p && (
        <p>
          The letter goes to <strong>{p.email}</strong>. {p.name} signs in with this address and a code from the mail; a later change of the card does not move the access.
          {preset.replace ? " The access under the old address is closed." : ""}
        </p>
      )}
      {p && warnings.length > 0 && (
        <div className="pt-note">
          {warnings.map((w) => (
            <p key={w}>{warningText(w, p, company.name, company.domain)}</p>
          ))}
          <label className="ui-form-check" htmlFor={checkId}>
            <input id={checkId} type="checkbox" checked={checked} onChange={(e) => setChecked(e.target.checked)} />I checked that this address belongs to {p.name}
          </label>
        </div>
      )}
      <div className="ui-form-row">
        <span>Access lasts</span>
        <TermSelect usual={data.days[face]} value={days} onChange={setDays} />
      </div>
      <ContactFields data={data} responsible={responsible} title={title} language={language} onResponsible={setResponsible} onTitle={setTitle} onLanguage={setLanguage} />
      {silent.length > 0 && <p className="ui-faint">Without an email address on record: {silent.map((x) => x.name).join(", ")}.</p>}
    </FormDialog>
  );
}
