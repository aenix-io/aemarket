package service

import (
	"testing"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestLimitPerReason(t *testing.T) {
	var skips []model.AudienceSkip
	for i := 0; i < 5; i++ {
		skips = append(skips, model.AudienceSkip{PersonID: "a", Reason: model.SkipNoConsent})
	}
	skips = append(skips, model.AudienceSkip{PersonID: "b", Reason: model.SkipNoEmail})
	for _, tc := range []struct {
		name string
		n    int
		want map[model.SkipReason]int
	}{
		{"every reason keeps its people", 2, map[model.SkipReason]int{model.SkipNoConsent: 2, model.SkipNoEmail: 1}},
		{"a high limit keeps everything", 10, map[model.SkipReason]int{model.SkipNoConsent: 5, model.SkipNoEmail: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := map[model.SkipReason]int{}
			for _, s := range limitPerReason(skips, tc.n) {
				got[s.Reason]++
			}
			for r, n := range tc.want {
				if got[r] != n {
					t.Errorf("%s: got %d, want %d", r, got[r], n)
				}
			}
		})
	}
}
