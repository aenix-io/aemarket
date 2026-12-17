// What a failed request says to people. The server answers with a stable
// code, a detail and, for administrators, a technical `debug` part (Go
// errors, environment variable names, raw values). People see a sentence
// that says what happened and what to do; the code and the technical part
// stay behind a "Technical details" disclosure that only administrators
// get. Pure, apart from the one switch that says whether the visitor is an
// administrator.

let technical = false;

/** showTechnical: whether error states offer the technical details
 *  (administrators only). */
export function showTechnical(on: boolean): void {
  technical = on;
}

export function technicalAllowed(): boolean {
  return technical;
}

/** CODE_TEXT: the sentence for each code whose detail is not for people. */
export const CODE_TEXT: Record<string, string> = {
  network: "The server could not be reached. Check the connection and try again.",
  timeout: "The server took too long to answer. Try again in a moment.",
  internal: "Something went wrong on the server. Try again; if it keeps happening, tell an administrator.",
  badJSON: "Some of the values are not in the form this screen expects. Reload the page and try again.",
  tooLarge: "This is too large to save. Make it smaller and try again.",
  notAuthenticated: "You are signed out. Sign in again to continue.",
  noSalesAccess: "This account has no access to aemarket. Ask an administrator for access.",
  readOnly: "This account can view but not change anything here. Ask an administrator for edit access.",
  unknownRoute: "This action is not available on this server. Reload the page; if it keeps happening, tell an administrator.",
  pipedriveNotConfigured: "Pipedrive is not connected to this server. An administrator needs to connect it.",
  relayNotConfigured: "Campaign mail cannot be sent yet: the server has no outgoing mail server set up. An administrator needs to configure it.",
  unsubscribeNotConfigured: "The server has no secret key for unsubscribe links yet. An administrator needs to configure it.",
  mailNotHeld: "The server could not keep the message for sending, so nothing was sent. Try again.",
  noStateDir: "The server has no place to keep this history. Ask an administrator to set it up.",
  publicURLMissing: "The server does not know its public address, so unsubscribe links cannot be built. An administrator needs to configure it.",
  notHeld: "Sending is not on hold, so there is nothing to resume.",
  noSeeds: "No seed inboxes are set yet. An administrator adds them in Sending settings.",
  erased: "This address belongs to a person erased on a data subject request, so its suppression stays.",
};

/** CODE_FALLBACK: the sentence for codes whose detail people read (it
 *  names the reason or the address), used when the detail is missing or
 *  technical. */
export const CODE_FALLBACK: Record<string, string> = {
  adminRequired: "Only an administrator can do this. Ask an administrator.",
  sendingHeld: "Campaign sending is on hold because too many messages bounced or were marked as spam. An administrator resumes it on the Deliverability screen.",
  alreadySuppressed: "This address is already on the suppression list.",
  badToken: "The link is not valid. Open it again from the email.",
};

/** looksTechnical: text a person should not read — environment variables,
 *  Go types, decoder messages, stack-like fragments. */
export function looksTechnical(s: string): boolean {
  return /AEMARKET_[A-Z_]+|Go struct|json: |cannot unmarshal|unexpected EOF|runtime error|nil pointer|sales\.yaml|\bpanic\b|dial tcp|context deadline/.test(s);
}

/** sentence: a server fragment as a sentence — a capital letter at the
 *  start and a full stop at the end. */
export function sentence(s: string): string {
  const t = s.trim();
  if (!t) {
    return t;
  }
  const first = t.charAt(0).toLocaleUpperCase("en");
  const body = first + t.slice(1);
  return /[.?!:…]$/.test(body) ? body : `${body}.`;
}

/** humanError: the sentence a failed request shows. */
export function humanError(status: number, code: string, detail: string): string {
  if (code === "timeout" && detail && !looksTechnical(detail)) {
    return sentence(detail);
  }
  if (CODE_TEXT[code]) {
    return CODE_TEXT[code];
  }
  if (status === 0) {
    return CODE_TEXT.network;
  }
  if ((!detail || looksTechnical(detail)) && CODE_FALLBACK[code]) {
    return CODE_FALLBACK[code];
  }
  if (!detail || looksTechnical(detail)) {
    if (status === 404) {
      return "This was not found. It may have been deleted.";
    }
    if (status === 409) {
      return "Someone changed this at the same time. Reload the page and try again.";
    }
    if (status >= 500) {
      return CODE_TEXT.internal;
    }
    return "The server could not do this. Reload the page and try again; if it keeps happening, tell an administrator.";
  }
  return sentence(detail);
}
