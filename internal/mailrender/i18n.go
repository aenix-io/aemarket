package mailrender

import "strings"

// The footer's words in the languages a campaign can be written in:
// English, German and Russian. Any other language reads the English.

// footerWords is the footer of one language.
type footerWords struct {
	// Unsubscribe is the text of the unsubscribe link, a whole sentence.
	Unsubscribe string
	// Reason says why the reader gets the mail; %s is the company.
	Reason string
}

var footers = map[string]footerWords{
	"en": {Unsubscribe: "Unsubscribe from these emails.", Reason: "You get this email because you agreed to hear from %s."},
	"de": {Unsubscribe: "Von diesen E-Mails abmelden.", Reason: "Sie erhalten diese E-Mail, weil Sie zugestimmt haben, Nachrichten von %s zu bekommen."},
	"ru": {Unsubscribe: "Отписаться от этих писем.", Reason: "Вы получили это письмо, потому что согласились получать новости от %s."},
}

// BaseLanguage is the language of a tag that the footer is written in:
// "de-AT" reads "de"; a language without a footer of its own reads "en".
func BaseLanguage(tag string) string {
	base := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(base, "-_"); i >= 0 {
		base = base[:i]
	}
	if _, ok := footers[base]; ok {
		return base
	}
	return "en"
}

func footerOf(lang string) footerWords { return footers[BaseLanguage(lang)] }

// ReasonNote is the footer's note on why the reader gets the mail, in the
// message's language.
func ReasonNote(lang, company string) string {
	return strings.Replace(footerOf(lang).Reason, "%s", company, 1)
}
