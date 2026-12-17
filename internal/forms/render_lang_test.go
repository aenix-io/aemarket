package forms

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// A switched-off form answers in its own language; an unknown one in the
// visitor's.
func TestUnavailablePageLanguage(t *testing.T) {
	hs := newHarness(t, nil)
	off := testForm()
	off.Slug, off.Active, off.Language = "workshop-ru", false, "ru"
	hs.b.forms["workshop-ru"] = off
	offDE := testForm()
	offDE.Slug, offDE.Active, offDE.Language = "demo-de", false, "de"
	hs.b.forms["demo-de"] = offDE
	for _, c := range []struct{ path, accept, lang, text string }{
		{"/f/workshop-ru", "en", "ru", "Эта форма недоступна."},
		{"/f/demo-de", "", "de", "Dieses Formular ist nicht verfügbar."},
		{"/f/old", "de", "en", "This form is not available."},
		{"/f/nope", "de-AT,de;q=0.9,en;q=0.5", "de", "Dieses Formular ist nicht verfügbar."},
		{"/f/nope", "fr, ru;q=0.4", "fr", "Ce formulaire n&#39;est pas disponible."},
		{"/f/nope", "es, ru;q=0.4", "ru", "Эта форма недоступна."},
		{"/f/nope", "", "en", "This form is not available."},
	} {
		r := httptest.NewRequest(http.MethodGet, c.path, nil)
		if c.accept != "" {
			r.Header.Set("Accept-Language", c.accept)
		}
		w := hs.do(r)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `<html lang="`+c.lang+`">`) || !strings.Contains(w.Body.String(), c.text) {
			t.Errorf("%s (%s): %d %s", c.path, c.accept, w.Code, w.Body)
		}
	}
}

func TestPublicPageWordsAndFonts(t *testing.T) {
	for _, c := range []struct{ lang, thanks, honeypot string }{
		{"en", "Thank you. We will be in touch soon.", "Leave this field empty"},
		{"de", "Vielen Dank. Wir melden uns in Kürze.", "Lassen Sie dieses Feld leer"},
		{"ru", "Спасибо. Мы скоро свяжемся с вами.", "Оставьте это поле пустым"},
	} {
		f := testForm()
		f.Language, f.ThankYou = c.lang, ""
		if strings.Contains(thankYou(f), "!") || thankYou(f) != c.thanks {
			t.Errorf("%s: %q", c.lang, thankYou(f))
		}
		page, err := renderPage(f, nil, nil, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		body := string(page)
		if !strings.Contains(body, `<label for="aemarket-hp">`+c.honeypot+`</label>`) {
			t.Errorf("%s: the trap field's label is not in the form's language", c.lang)
		}
		if strings.Contains(body, "fonts.googleapis.com") || !strings.Contains(body, `url("/fonts/Lato-Regular.woff2")`) ||
			!strings.Contains(body, `url("/fonts/Lato-Bold.woff2")`) {
			t.Errorf("%s: the page loads the self-hosted Lato 2.0", c.lang)
		}
	}
}

func TestRequiredChoiceSaysChoose(t *testing.T) {
	f := sales.Form{Language: "de", Fields: []sales.FormField{
		{Key: "size", Label: "Größe", Type: sales.FieldSelect, Required: true, Options: []sales.Option{{Value: "s"}}},
		{Key: "topics", Label: "Themen", Type: sales.FieldMultiselect, Required: true, Options: []sales.Option{{Value: "vm"}}},
		{Key: "name", Label: "Name", Type: sales.FieldText, Required: true},
	}}
	for lang, want := range map[string]string{"en": "Choose an option.", "de": "Bitte wählen Sie eine Option.", "ru": "Выберите вариант."} {
		f.Language = lang
		_, errs := sales.NormalizeSubmission(f, map[string]any{"size": []string{""}, "topics": []string{}})
		if errs["size"] != want || errs["topics"] != want || errs["name"] != sales.FormMessage(lang, sales.MsgRequired) {
			t.Errorf("%s: %v", lang, errs)
		}
	}
}
