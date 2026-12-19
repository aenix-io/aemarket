// The Companies and People tabs: the list, the full record of
// /crm/accounts/<id> and /crm/contacts/<id>, the possible duplicates
// (/crm/accounts/duplicates) and the merge screen (/crm/accounts/merge).

import { CompanyPage } from "./CompanyRecord";
import { DuplicatesPage, MergeScreen } from "./Merge";
import { PersonPage } from "./PersonRecord";
import { RecordList } from "./RecordList";
import type { CrmScreenProps } from "./screens";

export function CompaniesScreen({ id }: CrmScreenProps) {
  if (id === "merge") {
    return <MergeScreen kind="company" />;
  }
  if (id === "duplicates") {
    return <DuplicatesPage kind="company" />;
  }
  return id ? <CompanyPage id={id} /> : <RecordList entity="company" />;
}

export function PeopleScreen({ id }: CrmScreenProps) {
  if (id === "merge") {
    return <MergeScreen kind="person" />;
  }
  if (id === "duplicates") {
    return <DuplicatesPage kind="person" />;
  }
  return id ? <PersonPage id={id} /> : <RecordList entity="person" />;
}
