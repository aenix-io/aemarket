// A person's dossier: who they are, where they stand on the nine stages,
// what to do next, and every touch and signal that names them.

import { useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Chip, Empty, ExternalLink, Quiet, RelDate, linkedinUrl } from "../components";
import { Link, useSales } from "../context";
import { ExcludeForm, MoveForm, PersonForm, SnoozeForm } from "../forms";
import { ContentSection, ScoresSection } from "../DossierParts";
import { EventsSection } from "../DossierV4";
import { HelpTip } from "../HelpTip";
import { PERSON_STAGES, roleLabel, segmentLabel, seniorityLabel, stageLabel } from "../kinds";
import { QuickLog } from "../QuickLog";
import { exclusionLabel, snoozeLine } from "../prep";
import { PostEditor } from "../PrepParts";
import { companyHref, crmHref, routeHref } from "../routes";
import { Timeline } from "../Timeline";
import type { PersonStage } from "../types";
import { datesInText, dayOf, formatDay, formatDayLong, formatPartialDay } from "../ui/format";
import { userName } from "../users";

export function StageStepper({ stage }: { stage: PersonStage }) {
  const at = PERSON_STAGES.indexOf(stage);
  return (
    <ol className="sales-stepper" aria-label="Stage">
      {PERSON_STAGES.map((s, i) => (
        <li
          key={s}
          className={`sales-step sales-stage-person-${s}${i < at ? " sales-step-past" : ""}${i === at ? " sales-step-now" : ""}`}
          aria-current={i === at ? "step" : undefined}
        >
          <span className="sales-step-dot" aria-hidden="true" />
          <span className="sales-step-label">{stageLabel(s)}</span>
        </li>
      ))}
    </ol>
  );
}

const BEFORE_CONNECTED = new Set<PersonStage>(["cold", "warming", "ready", "invited"]);

export function PersonDossier({ id }: { id: string }) {
  const { state, people, companies, canWrite, run, toast } = useSales();
  const [open, setOpen] = useState<null | "edit" | "move" | "exclude" | "snooze">(null);
  const [editPost, setEditPost] = useState(false);
  const person = people.get(id);
  if (!person) {
    return (
      <div className="sales-page">
        <Empty>
          This person is not on the list. <Link href={routeHref({ view: "people", query: {} })}>Back to People</Link>
        </Empty>
      </div>
    );
  }
  const company = person.company_id ? companies.get(person.company_id) : undefined;
  const touches = state.touches.filter((t) => t.person_id === id);
  const signals = state.signals.filter((s) => s.person_id === id);
  const st = state.settings;

  return (
    <div className="sales-page">
      <header className="sales-dossier-head" data-fb="person.head">
        <div className="sales-dossier-title">
          <h1>{person.name}</h1>
          <HelpTip id="nav.person" className="help-screen" />
          {person.excluded && <Chip>Excluded</Chip>}
          {person.snoozed_now && <Chip>Snoozed</Chip>}
          {person.alumni && <Chip>Alumni</Chip>}
          {person.role && <Chip>{roleLabel(person.role)}</Chip>}
          <Chip title={person.segment ? "Their own category" : "Their company's category"}>{segmentLabel(person.category)}</Chip>
          {person.level && (
            <Chip title={person.level_inferred ? "Inferred from the title" : "Seniority"}>
              {seniorityLabel(person.level)}
              {person.level_inferred ? " (from title)" : ""}
            </Chip>
          )}
          <HelpTip id="person.badges" />
        </div>
        <div className="sales-dossier-meta">
          {person.title && <span>{person.title}</span>}
          {company ? (
            <Link href={companyHref(company.id)}>{company.name}</Link>
          ) : (
            person.employer && <span>{person.employer}</span>
          )}
          {person.location && <span className="sales-muted">{person.location}</span>}
          {person.linkedin && <ExternalLink href={linkedinUrl(person.linkedin)}>LinkedIn</ExternalLink>}
          {person.email && <a href={`mailto:${person.email}`}>{person.email}</a>}
          <Link href={crmHref("contacts", person.id)}>CRM record</Link>
          {person.owner && <span className="sales-muted">Owner: {userName(person.owner)}</span>}
        </div>
        {person.history && person.history.length > 0 && (
          <div className="sales-dossier-meta">
            <span className="sales-muted">
              Before:
              <HelpTip id="person.history" />
            </span>
            {person.history.map((h, i) => (
              <span key={i} title={h.until ? `Until ${formatDayLong(h.until)}` : undefined}>
                {h.company_id && companies.has(h.company_id) ? (
                  <Link href={companyHref(h.company_id)}>{h.company_name}</Link>
                ) : (
                  h.company_name
                )}
                {h.title && <span className="sales-muted"> · {h.title}</span>}
                {h.until && <span className="sales-muted"> · until {formatPartialDay(h.until.length > 7 ? h.until.slice(0, 7) : h.until)}</span>}
              </span>
            ))}
          </div>
        )}
        {person.excluded && (
          <div className="sales-dossier-meta sales-excluded" data-fb="person.excluded">
            <span>
              <strong>{`Excluded: ${exclusionLabel(person.excluded.reason)}`}</strong>
              {person.excluded.note && ` · ${person.excluded.note}`}
            </span>
            <span className="sales-muted">
              {[person.excluded.by && `by ${person.excluded.by}`, person.excluded.at && `on ${formatDay(dayOf(person.excluded.at), state.today.date)}`].filter(Boolean).join(" ")}
            </span>
            {canWrite && (
              <AsyncButton
                className="btn sales-btn-sm"
                onClick={async () => {
                  if ((await run(() => salesApi.restorePerson(person.id))).ok) {
                    toast({ text: `Restored: ${person.name}` });
                  }
                }}
              >
                Restore
              </AsyncButton>
            )}
            <HelpTip id="person.exclude" />
          </div>
        )}
        {!person.excluded && snoozeLine(person, state.today.date) && (
          <div className="sales-dossier-meta sales-snoozed" data-fb="person.snoozed">
            <span>
              <strong>{snoozeLine(person, state.today.date)}</strong>
              {person.snoozed?.note && ` · ${person.snoozed.note}`}
            </span>
            {canWrite && (
              <AsyncButton
                className="btn sales-btn-sm"
                onClick={async () => {
                  if ((await run(() => salesApi.unsnoozePerson(person.id))).ok) {
                    toast({ text: `Back in the work: ${person.name}` });
                  }
                }}
              >
                Unsnooze
              </AsyncButton>
            )}
            <HelpTip id="person.snooze" />
          </div>
        )}
        <div className="sales-dossier-actions" data-fb="person.actions">
          <QuickLog personId={person.id} companyId={person.company_id} name={person.name} />
          <HelpTip id="person.quick_log" />
          {canWrite && (
            <>
              <button type="button" className="btn" onClick={() => setOpen("edit")}>
                Edit
              </button>
              <button type="button" className="btn" onClick={() => setOpen("move")}>
                Left the company
              </button>
              <HelpTip id="person.left" />
              {!person.excluded && (
                <>
                  <button type="button" className="btn" onClick={() => setOpen("exclude")}>
                    Exclude
                  </button>
                  <HelpTip id="person.exclude" />
                  {!person.snoozed_now && (
                    <>
                      <button type="button" className="btn" onClick={() => setOpen("snooze")}>
                        Snooze
                      </button>
                      <HelpTip id="person.snooze" />
                    </>
                  )}
                </>
              )}
            </>
          )}
        </div>
      </header>

      <div className="sales-stepper-row">
        <StageStepper stage={person.stage} />
        <HelpTip id="person.stepper" />
      </div>

      <div className="sales-person-now">
        <div className="sales-next-step">
          <span className="sales-field-label">
            Next step
            <HelpTip id="person.next_step" />
          </span>
          <p>{datesInText(person.next_step) || "—"}</p>
        </div>
        {BEFORE_CONNECTED.has(person.stage) && (
          <div className="sales-thresholds">
            <span>
              Public touches{" "}
              <strong>
                {person.our_touches} of {st.connect_after_touches}
              </strong>
            </span>
            <span>
              Reactions{" "}
              <strong>
                {person.their_reactions} of {st.connect_after_reactions}
              </strong>
            </span>
            <HelpTip id="person.thresholds" />
          </div>
        )}
        <div className="sales-thresholds">
          <span>
            Last touch <RelDate at={person.last_touch?.at} />
            {person.last_touch?.by && <span className="sales-muted"> · {person.last_touch.by}</span>}
          </span>
          <span>
            Quiet <Quiet days={person.quiet_days} />
          </span>
          <HelpTip id="person.last_quiet" />
        </div>
      </div>

      {(person.post || canWrite) && (
        <section className="sales-section" aria-label="The post to comment on" data-fb="person.post">
          <h2 className="sales-h2">
            The post to comment on
            <HelpTip id="person.post" />
          </h2>
          {editPost ? (
            <PostEditor personId={person.id} post={person.post} onDone={() => setEditPost(false)} />
          ) : person.post ? (
            <p className="sales-dossier-meta">
              <ExternalLink href={person.post.url}>{person.post.about || person.post.url}</ExternalLink>
              {person.post.by && <span className="sales-muted">{`picked by ${person.post.by}`}</span>}
              {canWrite && (
                <>
                  <button type="button" className="btn sales-btn-sm" onClick={() => setEditPost(true)}>
                    Replace
                  </button>
                  <AsyncButton className="btn sales-btn-sm" onClick={async () => void (await run(() => salesApi.clearPost(person.id)))}>
                    Clear
                  </AsyncButton>
                </>
              )}
            </p>
          ) : (
            <p className="sales-dossier-meta">
              <span className="sales-muted">None picked.</span>
              <button type="button" className="btn sales-btn-sm" onClick={() => setEditPost(true)}>
                Add post
              </button>
            </p>
          )}
        </section>
      )}

      {person.offer_reasons.length > 0 && (
        <section className="sales-section" aria-label="Reasons to write">
          <h2 className="sales-h2">
            Reasons to write
            <HelpTip id="person.reasons" />
          </h2>
          <ul className="sales-reasons">
            {person.offer_reasons.map((r, i) => (
              <li key={i}>{r}</li>
            ))}
          </ul>
        </section>
      )}

      {person.notes && (
        <div className="sales-notes">
          <div>
            <h2 className="sales-h3">Notes</h2>
            <p>{person.notes}</p>
          </div>
        </div>
      )}

      <ScoresSection target={{ person_id: person.id }} warmth={person.warmth} interest={person.interest} />

      <ContentSection
        personId={person.id}
        suggest={person.suggest_piece ? `Warm and loud, and nothing is written for ${person.name} yet: a piece made for them would land now.` : undefined}
      />

      <EventsSection personIds={[person.id]} />

      <Timeline touches={touches} signals={signals} showPerson={false} showCompany />

      {open === "edit" && <PersonForm person={person} onClose={() => setOpen(null)} />}
      {open === "move" && <MoveForm person={person} onClose={() => setOpen(null)} />}
      {open === "exclude" && <ExcludeForm person={person} onClose={() => setOpen(null)} />}
      {open === "snooze" && <SnoozeForm person={person} onClose={() => setOpen(null)} />}
    </div>
  );
}
