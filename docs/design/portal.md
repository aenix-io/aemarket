# Client and partner portals

A guest is a person of a client's or a partner's company who signs in to a
portal. The portal is a separate program with its own address and data. The
CRM decides who may enter and what they see, because the companies, the people
and the employees are here.

## Records

`pkg/portal` has the model and `internal/portal` the module. The records live
in the directory `portal/` of the data repository: a space for each
organization and face (`spaces/`), a membership for each guest (`members/`),
the marks of what a portal was told (`links/`) and a journal (`events/`) that
names the changed fields and never their values. The module reaches the
companies, the people and the employees through `pkg/crmapi` only, and the
linter keeps it so.

- A company has at most one space on a face that is not closed.
- The address of a membership is the one of the invitation. A later change of
  the person's card does not move it, since whoever edits a card could then
  sign in as the guest. The Portal tab shows the difference, and a new address
  takes a new invitation, which closes the old access.
- An access lasts 90 days before a purchase and a year for a client and a
  partner. The employee gets a task 14 days before the end. Without an
  extension the access ends by itself, and an extension opens it again.
- A closed membership never opens again.

## What follows the CRM

| Change in the CRM | What happens |
|---|---|
| The person left the company, was excluded or deleted | The access is closed within seconds and the responsible employee is told. The address of a deleted person is erased from the record |
| The company was deleted | Its space is closed |
| Two companies are merged | The space goes with the one that stays. If both have a space, the merge is refused until an employee closes one |
| Two cards of a person are merged, or the address changes | Nothing; the difference is shown |
| The responsible employee lost the right to manage portals | The guests stay, the administrators get a task, and nobody new is invited until another employee is named |
| A deal is won | The space passes into the project phase |

## Delivery

The CRM opens every connection, over TLS 1.3, and verifies the portal's
certificate. After each change and once a minute it asks the portal what it
holds and sends the differences together with a digest of the whole set. The
portal applies them in one transaction or not at all. `projections.yaml` lists
every field that may leave; a test compares it with the structures, and the
portal refuses a field it does not know.

Closing goes first and by a call of its own. The interface says that an access
is closed only when the portal has answered; until then the CRM repeats the
call.

Every change of the records gets a random mark, and the portal keeps the last
mark it was given. When the portal has a mark the CRM does not know, one of the
two came back from a backup. The CRM then delivers nothing and shows an
administrator whose access would change. After the confirmation the CRM's
records hold, except that whatever is closed on either side stays closed.
Closing an access works all the while. A portal without a fresh reconciliation
lets nobody in after 15 minutes.

## Who decides

The right `portal` belongs to administrators and to the role *Editor and
portals*; a custom role can have the verb too. The routes that change what a
guest sees accept only the employee's browser session with the exact `Origin`
of the CRM, and a token gets 403. An assistant reads the spaces
(`crm_portal_spaces`, `crm_portal_space`), closes an access
(`crm_portal_revoke`), which only narrows what guests can do, and proposes an
invitation or an extension, which the employee applies in the browser.
