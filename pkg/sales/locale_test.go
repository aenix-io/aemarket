package sales

import "testing"

func TestValidLocale(t *testing.T) {
	for tag, want := range map[string]bool{
		"en-GB": true, "en-US": true, "de-DE": true, "ru": true, "sr-Latn-RS": true, "es-419": true,
		"": false, "e": false, "english": false, "en_GB": false, "en-": false, "1n-GB": false, "en-G B": false,
	} {
		if got := ValidLocale(tag); got != want {
			t.Errorf("ValidLocale(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestNormalizedLocale(t *testing.T) {
	if got := (Settings{}).Normalized().Locale; got != DefaultLocale {
		t.Errorf("empty locale normalised to %q", got)
	}
	if got := (Settings{Locale: "not a tag"}).Normalized().Locale; got != DefaultLocale {
		t.Errorf("bad locale normalised to %q", got)
	}
	if got := (Settings{Locale: "de-DE"}).Normalized().Locale; got != "de-DE" {
		t.Errorf("de-DE normalised to %q", got)
	}
}
