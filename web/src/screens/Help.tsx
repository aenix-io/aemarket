// Help: the longer guide to aemarket — a table of contents, then one
// section per screen and per idea, from help.ts (the English guide).
// Sections not yet written are left out.

import { useEffect } from "react";

import { Empty } from "../components";
import { HELP_PAGE, type HelpSection } from "../help";
import { HelpTip, helpParagraphs } from "../HelpTip";

/** writtenSections: the sections with a title or a body, trimmed, in order. Pure. */
export function writtenSections(sections: readonly HelpSection[]): HelpSection[] {
  return sections
    .map((s) => ({ id: s.id, title: s.title.trim(), body: s.body.trim() }))
    .filter((s) => s.title || s.body);
}

export function HelpScreen({ sections = HELP_PAGE }: { sections?: readonly HelpSection[] }) {
  const shown = writtenSections(sections);
  const titled = shown.filter((s) => s.title);

  // Open at the section the address names (/help#help-scores): the page is
  // drawn after the state loads, too late for the browser's own jump.
  useEffect(() => {
    const id = window.location.hash.slice(1);
    if (id) {
      document.getElementById(id)?.scrollIntoView();
    }
  }, []);

  return (
    <div className="sales-page help-page" data-fb="help">
      <div className="sales-filters" data-fb="help.head">
        <h1 className="sales-h2">Help</h1>
        <HelpTip id="nav.help" className="help-screen" />
      </div>
      {shown.length === 0 ? (
        <Empty>The guide is not written yet.</Empty>
      ) : (
        <>
          {titled.length > 1 && (
            <nav aria-label="Contents" data-fb="help.toc">
              <ol className="help-toc">
                {titled.map((s) => (
                  <li key={s.id}>
                    <a href={`#help-${s.id}`}>{s.title}</a>
                  </li>
                ))}
              </ol>
            </nav>
          )}
          {shown.map((s) => (
            <section key={s.id} id={`help-${s.id}`} className="help-section" aria-label={s.title || undefined} data-fb={`help.${s.id}`}>
              {s.title && <h2 className="sales-h2">{s.title}</h2>}
              {helpParagraphs(s.body).map((p, i) => (
                <p key={i}>{p}</p>
              ))}
            </section>
          ))}
        </>
      )}
    </div>
  );
}
