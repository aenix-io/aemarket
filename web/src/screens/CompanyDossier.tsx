// A company's dossier: who it is, where it stands, its people, its timeline,
// and the hand-over to Pipedrive.

import { useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Chip, Empty, ExternalLink, RelDate, StageChip, linkedinUrl } from "../components";
import { Link, useSales } from "../context";
import { CompanyForm, MoveForm, PersonForm, PushForm, SignalForm } from "../forms";
import { ContentSection, ScoresSection } from "../DossierParts";
import { CustomersSection, DeliveredThrough, EventsSection } from "../DossierV4";
import { CompanyDealButton } from "../crm/CompanyDeal";
import { HelpTip } from "../HelpTip";
import { attentionLabel, segmentLabel } from "../kinds";
import { PeopleRows } from "../PeopleRows";
import { LogButton } from "../QuickLog";
import { crmHref, dealUrl, routeHref } from "../routes";
import { Timeline } from "../Timeline";
import type { Person } from "../types";

type Open = null | "edit" | "push" | "person" | "signal" | { move: Person };

export function CompanyDossier({ id }: { id: string }) {
  const { state, companies, canWrite, run } = useSales();
  const [open, setOpen] = useState<Open>(null);
  const company = companies.get(id);
  if (!company) {
    return (
      <div className="sales-page">
        <Empty>
          This company is not on the list.{" "}
          <Link href={routeHref({ view: "companies", query: {} })}>Back to Companies</Link>
        </Empty>
      </div>
    );
  }
  const people = state.people.filter((p) => p.company_id === id && !p.alumni);
  // The company's history with its people's merged in, each labelled with the person.
  const ids = new Set(people.map((p) => p.id));
  const touches = state.touches.filter((t) => t.company_id === id || (t.person_id && ids.has(t.person_id)));
  const signals = state.signals.filter((s) => s.company_id === id || (!s.company_id && s.person_id && ids.has(s.person_id)));
  const deal = dealUrl(state.pipedrive.url, company.pipedrive?.deal_id);
  // A demo or staging server reads Pipedrive but creates nothing there.
  const pushBlocker = state.pipedrive.read_only ? "Pipedrive is read-only on this server" : company.push_blocker;
  const canPush = company.can_push && !state.pipedrive.read_only;
  const pushed = !!company.pipedrive?.deal_id;

  return (
    <div className="sales-page">
      <header className="sales-dossier-head" data-fb="company.head">
        <div className="sales-dossier-title">
          <h1>{company.name}</h1>
          <HelpTip id="nav.company" className="help-screen" />
          <StageChip stage={company.stage} of="company" />
          <Chip>{segmentLabel(company.segment)}</Chip>
          {company.tier && <Chip>Tier {company.tier}</Chip>}
          <HelpTip id="company.badges" />
        </div>
        <div className="sales-dossier-meta">
          {company.domain && <ExternalLink href={`https://${company.domain.replace(/^https?:\/\//, "")}`}>{company.domain}</ExternalLink>}
          {company.linkedin && <ExternalLink href={linkedinUrl(company.linkedin)}>LinkedIn</ExternalLink>}
          <Link href={crmHref("accounts", company.id)}>CRM record</Link>
          {company.owner && <span className="sales-muted">Owner: {company.owner}</span>}
          {company.employees ? <span className="sales-muted">{company.employees.toLocaleString("en")} employees</span> : null}
          {company.industry && <span className="sales-muted">{company.industry}</span>}
          {company.country && <span className="sales-muted">{company.country}</span>}
          <span className="sales-muted">
            Research: <RelDate at={company.researched_at} empty="never" />
          </span>
          <span className="sales-muted">
            People pass: <RelDate at={company.people_checked_at} empty="never" />
          </span>
          <HelpTip id="company.passes" />
        </div>
        <div className="sales-dossier-actions" data-fb="company.actions">
          {canWrite && (
            <>
              <button type="button" className="btn" onClick={() => setOpen("edit")}>
                Edit
              </button>
              <HelpTip id="company.edit" />
              <AsyncButton className="btn" onClick={() => run(() => salesApi.updateCompany(company.id, { parked: !company.parked }))}>
                {company.parked ? "Unpark" : "Park"}
              </AsyncButton>
              <HelpTip id="company.park" />
              <LogButton kind="comment_company_post" companyId={company.id} className="btn">
                Commented on a company post
              </LogButton>
              <HelpTip id="company.page_touch" />
            </>
          )}
          <CompanyDealButton company={company} />
          <span className="sales-push">
            {pushed ? (
              deal ? (
                <ExternalLink href={deal} className="btn">
                  Deal in Pipedrive
                </ExternalLink>
              ) : (
                <span className="sales-muted">In Pipedrive (deal {company.pipedrive?.deal_id})</span>
              )
            ) : (
              canWrite && (
                <>
                  <button type="button" className="btn btn-primary" disabled={!canPush} onClick={() => setOpen("push")}>
                    Push to Pipedrive
                  </button>
                  <HelpTip id="company.push" />
                  {!canPush && pushBlocker && <span className="sales-blocker">{pushBlocker}</span>}
                </>
              )
            )}
          </span>
        </div>
      </header>

      {(company.research_note || company.notes) && (
        <div className="sales-notes">
          {company.research_note && (
            <div>
              <h2 className="sales-h3">
                Research note
                <HelpTip id="company.research_note" />
              </h2>
              <p>{company.research_note}</p>
            </div>
          )}
          {company.notes && (
            <div>
              <h2 className="sales-h3">Notes</h2>
              <p>{company.notes}</p>
            </div>
          )}
        </div>
      )}

      <ScoresSection target={{ company_id: company.id }} warmth={company.warmth} interest={company.interest} />

      <section className="sales-section" aria-label="People" data-fb="dossier.people">
        <div className="sales-section-head">
          <h2 className="sales-h2">
            People <span className="sales-count">{people.length}</span>
            <HelpTip id="company.people" />
          </h2>
          <span className={company.attention.includes("coverage") ? "sales-quiet-stale" : "sales-muted"} data-fb="dossier.coverage">
            {company.covered} of {company.coverage_target} people engaged
            {company.attention.includes("coverage") && ` — ${attentionLabel("coverage", "company")}`}
            <HelpTip id="company.coverage" />
          </span>
          {canWrite && (
            <button type="button" className="btn" onClick={() => setOpen("person")}>
              Add person
            </button>
          )}
        </div>
        <PeopleRows
          people={people}
          showRole
          help="company.people"
          empty={<Empty>No people tracked here yet.</Empty>}
          extra={(p) =>
            canWrite && (
              <button type="button" className="btn sales-btn-sm sales-btn-quiet" onClick={() => setOpen({ move: p })}>
                Left
              </button>
            )
          }
        />
      </section>

      <ContentSection
        companyId={company.id}
        peopleIds={[...ids]}
        suggest={company.suggest_piece ? `Warm and loud, and nothing is written for ${company.name} yet: a piece made for them would land now.` : undefined}
      />

      <EventsSection companyId={company.id} personIds={[...ids]} />

      <DeliveredThrough company={company} />

      <CustomersSection company={company} />

      <Timeline
        touches={touches}
        signals={signals}
        action={
          canWrite && (
            <button type="button" className="btn" onClick={() => setOpen("signal")}>
              Add signal
            </button>
          )
        }
      />

      {open === "edit" && <CompanyForm company={company} onClose={() => setOpen(null)} />}
      {open === "push" && <PushForm company={company} onClose={() => setOpen(null)} />}
      {open === "person" && <PersonForm companyId={company.id} onClose={() => setOpen(null)} />}
      {open === "signal" && <SignalForm companyId={company.id} onClose={() => setOpen(null)} />}
      {open && typeof open === "object" && <MoveForm person={open.move} onClose={() => setOpen(null)} />}
    </div>
  );
}
