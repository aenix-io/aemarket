package sales

import "strings"

// MarketingConsentKey is the key of a consent field that is consent to
// marketing mail on any form.
const MarketingConsentKey = "marketing_consent"

// ConsentFromSubmission is the consent a normalized submission records:
// nil when no consent field of the form is checked. The text is the label
// of each checked consent field, as the visitor saw it; the source is
// "form:<slug>". It is marketing consent when a checked field is keyed
// marketing_consent, or when the form is a marketing form (Form.Marketing:
// a newsletter sign-up) and any consent field is checked. The forms
// service calls it on every real submission and stores the result with
// MergeConsent on the person.
func ConsentFromSubmission(f Form, answers map[string]any, at, ip string) *Consent {
	var texts []string
	marketing := false
	for _, ff := range f.Fields {
		if ff.Type != FieldConsent || !checked(answers[ff.Key]) {
			continue
		}
		texts = append(texts, strings.TrimSpace(ff.Label))
		if ff.Key == MarketingConsentKey || f.Marketing {
			marketing = true
		}
	}
	if len(texts) == 0 {
		return nil
	}
	return &Consent{Source: "form:" + f.Slug, Text: strings.Join(texts, "\n"), At: at, IP: ip, Marketing: marketing}
}

func checked(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, ok := parseBool(x)
		return ok && b
	}
	return false
}

// MergeConsent is the consent a person keeps when a new one is given: the
// new one, except that consent to the request only never replaces earlier
// marketing consent (unsubscribing is how marketing consent ends). A nil
// new consent keeps the old.
func MergeConsent(old, given *Consent) *Consent {
	switch {
	case given == nil:
		return old
	case old != nil && old.Marketing && !given.Marketing:
		return old
	}
	c := *given
	return &c
}
