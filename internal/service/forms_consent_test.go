package service

import (
	"testing"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestConsentFromAFormSubmission(t *testing.T) {
	f := model.Form{Title: "News", Marketing: true, Fields: []model.FormField{{Key: "consent", Label: "Send me the news", Type: model.FieldConsent}}}
	c := model.MergeConsent(nil, model.ConsentFromSubmission(f, map[string]any{"consent": true}, "2026-12-17T10:00:00Z", "https://aenix.io/news"))
	if c == nil || !c.Marketing || c.Page != "https://aenix.io/news" || c.Method != model.ConsentCheckbox {
		t.Fatalf("consent: %+v", c)
	}
	// A later form without marketing never takes it back.
	g := model.Form{Title: "Demo", Fields: []model.FormField{{Key: "consent", Label: "Contact me", Type: model.FieldConsent}}}
	if got := model.MergeConsent(c, model.ConsentFromSubmission(g, map[string]any{"consent": true}, "2026-12-18T10:00:00Z", "")); !got.Marketing {
		t.Fatalf("withdrawn: %+v", got)
	}
}
