// The side panel: one company or one person, the same wherever it is opened
// from (the map, a table, Actions) — where it stands, its two scores and
// their lines, what it wants, the actions, its latest signals and timeline.
// It lives in the address (?panel=c:<id> or p:<id>), so it survives a refresh
// and the back button closes it.

import { useEffect, useRef, type ReactNode } from "react";

import { salesApi } from "./api";
import { AsyncButton, AttentionMark, AttentionRing, Chip, CompanyDealLink, Empty, ExternalLink, RelDate, StageChip, linkedinUrl } from "./components";
import { Link, useSales } from "./context";
import { attentionLabel, categoryLabel, kindLabel, segmentLabel, seniorityLabel } from "./kinds";
import { HelpTip } from "./HelpTip";
import { LogButton, QuickLog } from "./QuickLog";
import { companyHref, parsePanel, personHref } from "./routes";
import { ScoreLines, useHistory } from "./ScoreLines";
import { EventPresence, UrgencyMark } from "./SignalParts";
import { CompanySequence, EnrichButtons } from "./SequenceParts";
import { byAttention, timeline } from "./tables";
import { CompanyDealButton } from "./crm/CompanyDeal";
import type { Company, Person } from "./types";
import { count, formatNumber } from "./ui/format";

const FOCUSABLE = 'a[href], button:not([disabled]), input, select, textarea, [tabindex]:not([tabindex="-1"])';

function Section({ title, fb, help, children }: { title: ReactNode; fb: string; help: string; children: ReactNode }) {
  return (
    <section className="sales-panel-section" data-fb={fb}>
      <h3 className="sales-h3">
        {title}
        <HelpTip id={help} />
      </h3>
      {children}
    </section>
  );
}

/** Scores: the two numbers that place it on the map, in words. */
export function Scores({ warmth, interest, size, sizeLabel }: { warmth: number; interest: number; size?: number; sizeLabel?: string }) {
  return (
    <dl className="sales-panel-scores" data-fb="panel.scores">
      <div>
        <dt>
          Our relationship
          <HelpTip id="panel.scores" />
        </dt>
        <dd>
          <strong>{Math.round(warmth)}</strong>
          <span className="sales-muted"> / 100</span>
        </dd>
      </div>
      <div>
        <dt>Their public interest</dt>
        <dd>
          <strong>{Math.round(interest)}</strong>
          <span className="sales-muted"> / 100</span>
        </dd>
      </div>
      {size !== undefined && (
        <div>
          <dt>Size</dt>
          <dd>{sizeLabel ?? Math.round(size)}</dd>
        </div>
      )}
    </dl>
  );
}

function Recent({ companyId, personIds, personId }: { companyId?: string; personIds?: string[]; personId?: string }) {
  const { state, people } = useSales();
  const ids = new Set(personIds ?? (personId ? [personId] : []));
  const touches = state.touches.filter((t) => (companyId && t.company_id === companyId) || (t.person_id && ids.has(t.person_id)));
  const signals = state.signals.filter((s) => (companyId && s.company_id === companyId) || (s.person_id && ids.has(s.person_id)));
  const items = timeline(touches, signals, "all").slice(0, 8);
  if (items.length === 0) {
    return <Empty>Nothing on record yet.</Empty>;
  }
  return (
    <ol className="sales-panel-tl">
      {items.map((it) => {
        const who = it.item.person_id && !personId ? people.get(it.item.person_id)?.name : undefined;
        return (
          <li key={`${it.type}-${it.item.id}`} className={it.type === "signal" ? "sales-panel-tl-signal" : undefined}>
            <span className="sales-muted">
              <RelDate at={it.at} />
            </span>
            <span>
              {it.type === "signal" && (
                <>
                  <UrgencyMark signal={it.item} />{" "}
                </>
              )}
              {it.type === "touch" ? (
                kindLabel(it.item.kind)
              ) : it.item.event_id ? (
                <EventPresence signal={it.item} />
              ) : it.item.url ? (
                <ExternalLink href={it.item.url}>{it.item.title}</ExternalLink>
              ) : (
                it.item.title
              )}
              {it.type === "signal" && <span className="sales-muted"> · {categoryLabel(it.item.category)}</span>}
              {who && <span className="sales-muted"> · {who}</span>}
            </span>
          </li>
        );
      })}
    </ol>
  );
}

function CompanyBody({ company }: { company: Company }) {
  const { state, canWrite, run, toast, openPanel } = useSales();
  const people = byAttention(state.people.filter((p) => p.company_id === company.id && !p.alumni));
  const hist = useHistory({ company_id: company.id });
  const pieces = state.content.filter((c) => c.company_ids?.includes(company.id));
  return (
    <>
      <div className="sales-drawer-row">
        <StageChip stage={company.stage} of="company" />
        <span className="sales-muted">{segmentLabel(company.segment)}</span>
        {company.employees ? <span className="sales-muted">{count(company.employees, "employee")}</span> : null}
      </div>
      <div className="sales-drawer-row" data-fb="panel.attention">
        <HelpTip id="panel.attention" />
        {company.attention.length === 0 ? (
          <span className="sales-muted">Nothing wanted now</span>
        ) : (
          company.attention.map((a) => (
            <span key={a} className="sales-attn">
              <AttentionRing code={a} of="company" />
              {attentionLabel(a, "company")}
            </span>
          ))
        )}
      </div>
      <Scores warmth={company.warmth} interest={company.interest} />
      <p className="sales-muted sales-panel-coverage" data-fb="panel.coverage">
        Coverage: <strong>{formatNumber(company.covered)}</strong> of {count(company.coverage_target, "person", "people")} engaged
        <HelpTip id="panel.coverage" />
      </p>
      {company.suggest_piece && (
        <p className="sales-panel-suggest" data-fb="panel.suggest">
          Warm and loud, and nothing is written for them yet: consider a piece made for {company.name}.
        </p>
      )}
      {company.push_blocker && company.stage !== "pipedrive" && <p className="sales-muted sales-drawer-note">{company.push_blocker}</p>}
      <div className="sales-drawer-actions" data-fb="panel.actions">
        <HelpTip id="panel.actions" />
        <Link href={companyHref(company.id)} className="btn btn-primary">
          Open dossier
        </Link>
        {company.can_push && <CompanyDealButton company={company} />}
        <CompanyDealLink company={company} className="btn" />
        {canWrite && (
          <AsyncButton
            onClick={async () => {
              const r = await run(() => salesApi.pass(company.id, { people: true }));
              if (r.ok) {
                toast({ text: `People checked · ${company.name}` });
              }
            }}
          >
            People checked
          </AsyncButton>
        )}
        <LogButton kind="comment_company_post" companyId={company.id} className="btn">
          Log company touch
        </LogButton>
        <EnrichButtons company={company} />
      </div>
      <Section title="Sequence" fb="panel.sequence" help="panel.sequence">
        <CompanySequence company={company} />
      </Section>
      <Section title="Score lines" fb="panel.lines" help="panel.lines">
        <ScoreLines points={hist} compact />
      </Section>
      <Section
        title={
          <>
            People <span className="sales-count">{people.length}</span>
          </>
        }
        fb="panel.people"
        help="panel.people"
      >
        {people.length === 0 ? (
          <Empty>No people tracked here.</Empty>
        ) : (
          <ul className="sales-drawer-people">
            {people.map((p) => (
              <li key={p.id}>
                <div className="sales-drawer-person">
                  <button type="button" className="sales-linklike sales-strong" onClick={() => openPanel("person", p.id)}>
                    {p.name}
                  </button>
                  <StageChip stage={p.stage} />
                  <AttentionMark attention={p.attention} words={false} />
                  <span className="sales-drawer-log">
                    <QuickLog personId={p.id} companyId={company.id} name={p.name} />
                  </span>
                </div>
                <div className="sales-muted sales-drawer-next">{p.next_step}</div>
              </li>
            ))}
          </ul>
        )}
      </Section>
      {pieces.length > 0 && (
        <Section title="Made for them" fb="panel.content" help="dossier.content">
          <ul className="sales-panel-pieces">
            {pieces.map((c) => (
              <li key={c.id}>{c.url ? <ExternalLink href={c.url}>{c.title}</ExternalLink> : c.title}</li>
            ))}
          </ul>
        </Section>
      )}
      <Section title="Latest activity" fb="panel.timeline" help="panel.latest">
        <Recent companyId={company.id} personIds={people.map((p) => p.id)} />
      </Section>
    </>
  );
}

function PersonBody({ person }: { person: Person }) {
  const { companies, state, openPanel } = useSales();
  const co = person.company_id ? companies.get(person.company_id) : undefined;
  const hist = useHistory({ person_id: person.id });
  const pieces = state.content.filter((c) => c.person_ids?.includes(person.id));
  return (
    <>
      <div className="sales-drawer-row">
        <StageChip stage={person.stage} />
        <span className="sales-muted">{segmentLabel(person.category)}</span>
        {person.level && (
          <Chip title={person.level_inferred ? "Inferred from the title" : undefined}>
            {seniorityLabel(person.level)}
            {person.level_inferred ? " (from title)" : ""}
          </Chip>
        )}
      </div>
      <div className="sales-drawer-row sales-muted">
        {person.title}
        {co ? (
          <>
            {" · "}
            <button type="button" className="sales-linklike" onClick={() => openPanel("company", co.id)}>
              {co.name}
            </button>
          </>
        ) : (
          person.employer && ` · ${person.employer}`
        )}
        {person.linkedin && (
          <>
            {" · "}
            <ExternalLink href={linkedinUrl(person.linkedin)}>LinkedIn</ExternalLink>
          </>
        )}
      </div>
      <div className="sales-drawer-row" data-fb="panel.attention">
        <HelpTip id="panel.attention" />
        <AttentionMark attention={person.attention} />
      </div>
      <Scores warmth={person.warmth} interest={person.interest} />
      <p className="sales-panel-next" data-fb="panel.next">
        <span className="sales-field-label">Next step</span> {person.next_step}
      </p>
      {person.offer_reasons.length > 0 && (
        <ul className="sales-reasons">
          {person.offer_reasons.map((r, i) => (
            <li key={i}>{r}</li>
          ))}
        </ul>
      )}
      {person.suggest_piece && (
        <p className="sales-panel-suggest" data-fb="panel.suggest">
          Warm and loud, and nothing is written for them yet: consider a piece made for {person.name}.
        </p>
      )}
      <div className="sales-drawer-actions" data-fb="panel.actions">
        <HelpTip id="panel.actions" />
        <Link href={personHref(person.id)} className="btn btn-primary">
          Open dossier
        </Link>
        <QuickLog personId={person.id} companyId={person.company_id} name={person.name} />
      </div>
      <Section title="Score lines" fb="panel.lines" help="panel.lines">
        <ScoreLines points={hist} compact />
      </Section>
      {pieces.length > 0 && (
        <Section title="Made for them" fb="panel.content" help="dossier.content">
          <ul className="sales-panel-pieces">
            {pieces.map((c) => (
              <li key={c.id}>{c.url ? <ExternalLink href={c.url}>{c.title}</ExternalLink> : c.title}</li>
            ))}
          </ul>
        </Section>
      )}
      <Section title="Latest activity" fb="panel.timeline" help="panel.latest">
        <Recent personId={person.id} />
      </Section>
    </>
  );
}

export function SidePanel({ value }: { value: string }) {
  const { companies, people, setQuery } = useSales();
  const ref = useRef<HTMLElement>(null);
  const target = parsePanel(value);
  const company = target?.kind === "company" ? companies.get(target.id) : undefined;
  const person = target?.kind === "person" ? people.get(target.id) : undefined;
  const close = () => setQuery({ panel: "" });

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    ref.current?.querySelector<HTMLElement>(FOCUSABLE)?.focus({ preventScroll: true });
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape" && !document.querySelector(".sales-ql, .sales-dialog")) {
        setQuery({ panel: "" });
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      before?.focus?.({ preventScroll: true });
    };
    // On open only: the panel keeps its focus while the state refreshes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value]);

  if (!company && !person) {
    return null;
  }
  const name = company?.name ?? person?.name ?? "";
  return (
    <aside ref={ref} className="sales-drawer sales-panel" role="dialog" aria-modal="false" aria-label={`${name} summary`} data-fb="panel">
      <header className="sales-drawer-head">
        <h2>{name}</h2>
        <button type="button" className="sales-icon-btn" aria-label="Close" onClick={close}>
          ×
        </button>
      </header>
      <div className="sales-drawer-body">{company ? <CompanyBody company={company} /> : person && <PersonBody person={person} />}</div>
    </aside>
  );
}

