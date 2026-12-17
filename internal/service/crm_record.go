package service

import model "github.com/aenix-io/aemarket/pkg/sales"

// DealRecordView is what a deal's page reads: the deal, the other deals of
// its company and the deal's open activities — instead of every deal and
// every activity of the CRM.
type DealRecordView struct {
	Deal model.DealView `json:"deal"`
	// Related are the company's other deals, as the page lists them.
	Related []model.DealView `json:"related"`
	// Activities are the deal's open activities, for its next task.
	Activities []model.Activity `json:"activities"`
}

// DealRecord is a deal with what its page shows around it.
func (s *Service) DealRecord(id string) (DealRecordView, error) {
	deal, err := s.Deal(id)
	if err != nil {
		return DealRecordView{}, err
	}
	out := DealRecordView{Deal: deal, Related: []model.DealView{}, Activities: []model.Activity{}}
	if deal.CompanyID != "" {
		related, err := s.Deals(DealFilter{CompanyID: deal.CompanyID})
		if err != nil {
			return DealRecordView{}, err
		}
		for _, x := range related {
			if x.ID != id && x.CompanyID == deal.CompanyID {
				out.Related = append(out.Related, x)
			}
		}
	}
	for _, a := range s.store.Data().CRM.Activities {
		if a.DealID == id && !a.Done {
			out.Activities = append(out.Activities, a)
		}
	}
	return out, nil
}
