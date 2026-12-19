// What every sales screen reads: the server's state, indexes over it, the
// route, and the two ways to act — navigate, and run a mutation (which
// refetches the state after it, or toasts the problem's detail).

import { createContext, useContext, type MouseEvent, type ReactNode } from "react";

import type { Route } from "./routes";
import type { Company, Person, SalesState } from "./types";

export interface ToastInput {
  text: string;
  tone?: "info" | "error";
  action?: { label: string; run: () => void };
  ms?: number;
}

export type RunResult<T> = { ok: true; value: T } | { ok: false };

export interface SalesCtx {
  state: SalesState;
  today: string;
  companies: ReadonlyMap<string, Company>;
  people: ReadonlyMap<string, Person>;
  canWrite: boolean;
  route: Route;
  /** navigate opens an address; with replace it takes the place of the
   *  current history entry (an old address that now names another record). */
  navigate: (href: string, opts?: { replace?: boolean }) => void;
  setQuery: (patch: Record<string, string | undefined>) => void;
  /** run: perform a mutation, then refetch the state. Resolves to the
   *  mutation's answer, or to {ok: false} after toasting its error. */
  run: <T>(fn: () => Promise<T>) => Promise<RunResult<T>>;
  toast: (t: ToastInput) => void;
  /** feedbackMode: the sales team is commenting on the interface (Shift+F). */
  feedbackMode: boolean;
  setFeedbackMode: (on: boolean) => void;
  /** openPanel: the side panel of a company or a person, over any screen (?panel=). */
  openPanel: (kind: "company" | "person", id: string) => void;
}

const Ctx = createContext<SalesCtx | null>(null);

export function SalesProvider({ value, children }: { value: SalesCtx; children: ReactNode }) {
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** useSalesMaybe: the context, or null outside SalesProvider (kit-level
 *  parts that also render alone in tests). */
export function useSalesMaybe(): SalesCtx | null {
  return useContext(Ctx);
}

export function useSales(): SalesCtx {
  const c = useContext(Ctx);
  if (!c) {
    throw new Error("useSales outside SalesProvider");
  }
  return c;
}

export function indexState(state: SalesState): Pick<SalesCtx, "companies" | "people"> {
  return {
    // A reviewer's state carries no companies or people.
    companies: new Map((state.companies ?? []).map((c) => [c.id, c])),
    // The excluded are in no list but keep their names and dossiers.
    people: new Map([...(state.people ?? []), ...(state.excluded_people ?? [])].map((p) => [p.id, p])),
  };
}

/** A link inside the module: a plain click navigates in place, a modified
 *  click (new tab, new window) is left to the browser. */
export function Link({
  href,
  className,
  children,
  title,
  "data-truncate": truncate,
}: {
  href: string;
  className?: string;
  children: ReactNode;
  title?: string;
  "data-truncate"?: string;
}) {
  const { navigate } = useSales();
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return;
    }
    e.preventDefault();
    navigate(href);
  };
  return (
    <a href={href} className={className} onClick={onClick} title={title} data-truncate={truncate}>
      {children}
    </a>
  );
}
