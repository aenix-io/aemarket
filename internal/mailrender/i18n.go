package mailrender

import "strings"

// The footer's words in the languages a campaign can be written in:
// English, German, Russian and French. Any other language reads the
// English.

// footerWords is the footer of one language.
type footerWords struct {
	// Unsubscribe is the text of the unsubscribe link, a whole sentence.
	Unsubscribe string
	// Reason says why the reader gets the mail; %s is the company. It is
	// the reason of a marketing consent; ReasonRelationship that of a
	// legitimate interest (a business relationship, no consent claimed),
	// ReasonRequest that of a service notice about the reader's request.
	Reason             string
	ReasonRelationship string
	ReasonRequest      string
	// Privacy is the text of the privacy notice link.
	Privacy string
}

var footers = map[string]footerWords{
	"en": {Unsubscribe: "Unsubscribe from these emails.", Reason: "You get this email because you agreed to hear from %s.",
		ReasonRelationship: "You get this email because of your business relationship with %s. If you would rather not get these emails, unsubscribe below and we will not send you any more.",
		ReasonRequest:      "You get this email because you contacted %s about a request.",
		Privacy:            "Privacy notice"},
	"de": {Unsubscribe: "Von diesen E-Mails abmelden.", Reason: "Sie erhalten diese E-Mail, weil Sie zugestimmt haben, Nachrichten von %s zu bekommen.",
		ReasonRelationship: "Sie erhalten diese E-Mail wegen Ihrer Geschäftsbeziehung mit %s. Wenn Sie diese E-Mails nicht mehr erhalten möchten, melden Sie sich unten ab, und wir schreiben Ihnen nicht mehr.",
		ReasonRequest:      "Sie erhalten diese E-Mail, weil Sie sich mit einer Anfrage an %s gewandt haben.",
		Privacy:            "Datenschutzhinweis"},
	"ru": {Unsubscribe: "Отписаться от этих писем.", Reason: "Вы получили это письмо, потому что согласились получать новости от %s.",
		ReasonRelationship: "Вы получили это письмо, потому что сотрудничаете с %s. Если вы не хотите получать такие письма, отпишитесь по ссылке ниже, и мы больше не будем их присылать.",
		ReasonRequest:      "Вы получили это письмо, потому что обращались в %s с запросом.",
		Privacy:            "Политика конфиденциальности"},
	"fr": {Unsubscribe: "Se désabonner de ces e-mails.", Reason: "Vous recevez cet e-mail parce que vous avez accepté de recevoir des nouvelles de %s.",
		ReasonRelationship: "Vous recevez cet e-mail en raison de votre relation d'affaires avec %s. Si vous ne souhaitez plus recevoir ces e-mails, désabonnez-vous ci-dessous et nous ne vous en enverrons plus.",
		ReasonRequest:      "Vous recevez cet e-mail parce que vous avez contacté %s au sujet d'une demande.",
		Privacy:            "Politique de confidentialité"},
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

// Grounds of a footer note: why the reader gets the mail.
const (
	GroundConsent      = "consent"
	GroundRelationship = "legitimate_interest"
	GroundRequest      = "service"
)

// ReasonNoteFor is the footer's note for a ground (consent, legitimate
// interest, a service notice), in the message's language; it never says
// "you agreed" to a reader who did not.
func ReasonNoteFor(lang, company, ground string) string {
	w := footerOf(lang)
	text := w.Reason
	switch ground {
	case GroundRelationship:
		text = w.ReasonRelationship
	case GroundRequest:
		text = w.ReasonRequest
	}
	return strings.Replace(text, "%s", company, 1)
}
