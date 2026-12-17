// The Companies and People tabs: the list, or the full record of
// /crm/accounts/<id> and /crm/contacts/<id>.

import { CompanyPage } from "./CompanyRecord";
import { PersonPage } from "./PersonRecord";
import { RecordList } from "./RecordList";
import type { CrmScreenProps } from "./screens";

export function CompaniesScreen({ id }: CrmScreenProps) {
  return id ? <CompanyPage id={id} /> : <RecordList entity="company" />;
}

export function PeopleScreen({ id }: CrmScreenProps) {
  return id ? <PersonPage id={id} /> : <RecordList entity="person" />;
}
