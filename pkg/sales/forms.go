package sales

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The form engine's pure rules: checking a form definition against the CRM
// configuration, normalizing a visitor's answers, and planning what a
// submission creates or reuses. The HTTP surface and the spam guard live in
// internal/forms; the service applies the plan. Design: docs/design/crm.md,
// "Forms and submissions".

// FormBy is the author stamped on the records a submission creates.
const FormBy = "form"

// The limits of a single answer.
const (
	maxTextLen     = 500
	maxTextareaLen = 10000
)

// The built-in targets a form field maps to.
var builtinMapsTo = map[string]bool{
	"person.name": true, "person.first_name": true, "person.last_name": true, "person.email": true,
	"person.title": true, "person.linkedin": true, "person.phone": true,
	"company.name": true, "company.website": true, "company.country": true,
	"deal.title": true,
}

// builtinMapsToTypes are the form field types each built-in target accepts.
var builtinMapsToTypes = map[string][]FieldType{
	"person.email":    {FieldEmail, FieldHidden},
	"person.linkedin": {FieldURL, FieldText, FieldHidden},
	"person.phone":    {FieldPhone, FieldText, FieldHidden},
	"company.website": {FieldURL, FieldText, FieldHidden},
	"company.country": {FieldText, FieldSelect, FieldHidden},
}

// formFieldTypes are the types a form field may have: the custom field
// types without the record pickers, plus consent and hidden.
var formFieldTypes = map[FieldType]bool{
	FieldText: true, FieldTextarea: true, FieldNumber: true, FieldMoney: true, FieldPercent: true, FieldDate: true,
	FieldSelect: true, FieldMultiselect: true, FieldCheckbox: true, FieldURL: true, FieldEmail: true,
	FieldPhone: true, FieldConsent: true, FieldHidden: true, FieldSpeakers: true,
}

var formKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var placeholderRe = regexp.MustCompile(`\{[^{}]*\}`)

// titlePlaceholders are the placeholders of a deal title template.
var titlePlaceholders = map[string]bool{"{company}": true, "{person}": true, "{form}": true}

// customTypeAccepts reports whether a form field of type ft may fill a
// custom field of type ct.
func customTypeAccepts(ct, ft FieldType) bool {
	if ct == ft || ft == FieldHidden {
		return ct != FieldCompany && ct != FieldPerson
	}
	switch ct {
	case FieldTextarea:
		return ft == FieldText
	case FieldText:
		return ft == FieldSelect || ft == FieldURL || ft == FieldEmail || ft == FieldPhone
	case FieldCheckbox:
		return ft == FieldConsent
	case FieldMoney, FieldPercent:
		return ft == FieldNumber
	case FieldMultiselect:
		// A ticked box fills a field with a single option (TickValue).
		return ft == FieldSelect || ft == FieldCheckbox || ft == FieldConsent
	case FieldSelect:
		return ft == FieldCheckbox || ft == FieldConsent
	}
	return false
}

// ValidateForm checks a form definition against the CRM configuration: a
// valid slug and title, unique field keys, types a form can render, options
// of selects, each maps_to a known target (a custom field of the right
// entity and a compatible type), the target's pipeline and stage, source,
// deal type and segment, the title template, the redirect and the allowed
// origins, the deadline. Every problem is reported, joined. Options of a
// select that its target field lacks do not stop a form; FormWarnings
// reports them.
func ValidateForm(f Form, cfg CRMConfig) error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if !ValidSlug(f.Slug) {
		add("The address \"%s\" may contain only lower-case letters, digits and dashes, and must start with a letter or a digit.", f.Slug)
	}
	if strings.TrimSpace(f.Title) == "" {
		add("The form needs a title.")
	}
	if len(f.Fields) == 0 {
		add("The form needs at least one field.")
	}
	identity := validateFormFields(f, cfg, add)
	t := f.Target
	validateFormTarget(t, cfg, add)
	if t.Kind == TargetLead || t.Kind == TargetDeal {
		validateFormRecord(t, cfg, identity, add)
	}
	if t.Segment != "" && !t.Segment.Valid() {
		add("The category \"%s\" does not exist.", t.Segment)
	}
	if strings.TrimSpace(f.Deadline) != "" {
		if _, err := time.Parse(time.RFC3339, f.Deadline); err != nil {
			add("deadline %q: use a time like 2027-03-01T23:59:00-12:00", f.Deadline)
		}
	}
	if f.RedirectURL != "" && !httpURL(f.RedirectURL) {
		add("The page after sending, \"%s\", must be a full address starting with http:// or https://.", f.RedirectURL)
	}
	for _, o := range f.AllowedOrigins {
		if !ValidOrigin(o) {
			add("\"%s\" is not a site address such as https://aenix.io.", o)
		}
	}
	for _, n := range f.Notify {
		if err := checkNotify(n); err != "" {
			add("%s", err)
		}
	}
	if f.SourcePipelineID != "" {
		if _, ok := cfg.Pipeline(f.SourcePipelineID); !ok {
			add("The pipeline the proposals come from, \"%s\", does not exist any more. Choose another one.", f.SourcePipelineID)
		}
	}
	validateFormDelivery(f, add)
	return errors.Join(errs...)
}

// checkNotify says what is wrong with an entry of a notify list: a user's
// login, or an email address that gets the mail alone.
func checkNotify(n string) string {
	n = strings.TrimSpace(n)
	switch {
	case n == "":
		return "One of the people to notify is empty."
	case strings.Contains(n, "@"):
		if _, ok := NormalizeEmail(strings.TrimPrefix(n, "oidc:")); !ok {
			return fmt.Sprintf("\"%s\" in the list to notify is not an email address.", n)
		}
	case strings.ContainsAny(n, " \t\r\n<>,;"):
		return fmt.Sprintf("\"%s\" in the list to notify is neither a login nor an email address.", n)
	}
	return ""
}

// formProblem reports one problem of a form definition.
type formProblem func(format string, a ...any)

// validateFormFields checks the fields of a form and reports whether one of
// them fills in who the record belongs to (a person's email or name, a
// company's name).
func validateFormFields(f Form, cfg CRMConfig, add formProblem) bool {
	defs := map[string]FieldDef{}
	for _, d := range cfg.Fields {
		defs[string(d.Entity)+"."+d.Key] = d
	}
	keys := map[string]bool{}
	mapped := map[string]string{}
	identity := false
	speakers := 0
	for i, ff := range f.Fields {
		name := fmt.Sprintf("Field %d", i+1)
		if l := strings.TrimSpace(ff.Label); l != "" {
			name = fmt.Sprintf("Field %d (%s)", i+1, l)
		}
		validateFormFieldShape(ff, name, keys, add)
		if ff.Type == FieldSpeakers {
			speakers++
			if speakers == 2 {
				add("%s: a form has one list of co-speakers", name)
			}
			if ff.MapsTo != "" {
				add("%s: the co-speakers become people of the deal and map to nothing", name)
				continue
			}
		}
		if ff.MapsTo == "" {
			continue
		}
		// Several answers may go into the note; any other target takes one.
		if prev, ok := mapped[ff.MapsTo]; ok && ff.MapsTo != MapsToNote {
			add("%s: %s is already filled by %s.", name, ff.MapsTo, prev)
			continue
		}
		mapped[ff.MapsTo] = ff.Key
		if validateFormMapsTo(f, ff, name, defs, add) {
			identity = true
		}
	}
	return identity
}

// validateFormFieldShape checks one field on its own: its short name, type,
// label, options and default value.
func validateFormFieldShape(ff FormField, name string, keys map[string]bool, add formProblem) {
	switch {
	case !formKeyRe.MatchString(ff.Key):
		add("%s: its short name must start with a letter and may contain only lower-case letters, digits and underscores.", name)
	case keys[ff.Key]:
		add("%s: its short name is already used by another field.", name)
	}
	keys[ff.Key] = true
	if !formFieldTypes[ff.Type] {
		add("%s: a form cannot have a field of the type \"%s\".", name, ff.Type)
	}
	if ff.Type != FieldHidden && strings.TrimSpace(ff.Label) == "" {
		add("%s needs a label.", name)
	}
	if ff.Type == FieldSelect || ff.Type == FieldMultiselect {
		if len(ff.Options) == 0 {
			add("%s: a list needs options.", name)
		}
		seen := map[string]bool{}
		for _, o := range ff.Options {
			if strings.TrimSpace(o.Value) == "" {
				add("%s: an option has no value.", name)
			} else if seen[o.Value] {
				add("%s: the option \"%s\" is listed twice.", name, o.Value)
			}
			seen[o.Value] = true
		}
	} else if len(ff.Options) > 0 {
		add("%s: only a list has options.", name)
	}
	if ff.Default != "" && ff.Type != FieldHidden {
		add("%s: only a hidden field has a default value.", name)
	}
}

// validateFormMapsTo checks where a field goes and reports whether it fills
// in who the record belongs to.
func validateFormMapsTo(f Form, ff FormField, name string, defs map[string]FieldDef, add formProblem) bool {
	identity := false
	entity, key, _ := strings.Cut(ff.MapsTo, ".")
	if ff.MapsTo == MapsToNote {
		switch ff.Type {
		case FieldText, FieldTextarea, FieldSelect, FieldMultiselect, FieldNumber, FieldURL, FieldPhone, FieldDate:
		default:
			add("%s: a note takes text or a choice, not a field of the type %s.", name, ff.Type)
		}
		return false
	}
	if builtinMapsTo[ff.MapsTo] {
		if ok := builtinMapsToTypes[ff.MapsTo]; ok != nil && !hasType(ok, ff.Type) {
			add("%s: %s cannot take a field of the type %s.", name, ff.MapsTo, ff.Type)
		}
		if ff.Type == FieldConsent || ff.Type == FieldCheckbox || ff.Type == FieldMultiselect {
			add("%s: %s takes text, not a field of the type %s.", name, ff.MapsTo, ff.Type)
		}
		switch ff.MapsTo {
		case "person.name", "person.first_name", "person.last_name", "person.email", "company.name":
			identity = true
		}
	} else {
		switch FieldEntity(entity) {
		case EntityPerson, EntityCompany, EntityDeal:
			d, ok := defs[ff.MapsTo]
			switch {
			case !ok || key == "":
				add("%s goes to %s, but there is no %s field \"%s\".", name, ff.MapsTo, entity, key)
			case d.Archived:
				add("%s goes to %s, which is archived.", name, ff.MapsTo)
			case !customTypeAccepts(d.Type, ff.Type):
				add("%s: the %s field \"%s\" is of the type %s and cannot take a field of the type %s.", name, entity, key, d.Type, ff.Type)
			case (ff.Type == FieldCheckbox || ff.Type == FieldConsent) && (d.Type == FieldSelect || d.Type == FieldMultiselect) && len(d.Options) != 1:
				add("%s: a tick box can fill a list only when the list has a single option, and the %s field \"%s\" has %d.", name, entity, key, len(d.Options))
			}
		default:
			add("%s goes to \"%s\", which is not a field of a person, a company or a deal.", name, ff.MapsTo)
		}
	}
	if entity == string(EntityDeal) && (f.Target.Kind == TargetNone || f.Target.Kind == "") {
		add("%s goes to %s, but the form creates no deal.", name, ff.MapsTo)
	}
	return identity
}

// validateFormTarget checks what the form creates: the kind and, for a deal
// or a lead, the pipeline and stage.
func validateFormTarget(t FormTarget, cfg CRMConfig, add formProblem) {
	switch t.Kind {
	case TargetDeal:
		p, ok := cfg.Pipeline(t.PipelineID)
		switch {
		case t.PipelineID == "":
			add("Choose the pipeline the new deals go to.")
		case !ok:
			add("The pipeline \"%s\" does not exist any more. Choose another one.", t.PipelineID)
		case p.Archived:
			add("The pipeline \"%s\" is archived. Choose another one.", t.PipelineID)
		default:
			s, _, ok := p.Stage(t.StageID)
			switch {
			case t.StageID == "":
				add("Choose the stage the new deals start in.")
			case !ok:
				add("The pipeline \"%s\" has no stage \"%s\". Choose another stage.", t.PipelineID, t.StageID)
			case !s.IsKind(StageOpen):
				add("The stage \"%s\" closes the deal. Choose a stage for deals in progress.", t.StageID)
			}
		}
	case TargetLead:
		if t.StageID != "" {
			add("A lead is not on a pipeline, so it has no stage.")
		}
		if t.PipelineID != "" {
			if _, ok := cfg.Pipeline(t.PipelineID); !ok {
				add("The pipeline \"%s\" does not exist any more. Choose another one.", t.PipelineID)
			}
		}
	case TargetNone:
	default:
		add("A form creates a lead, a deal or nothing, not \"%s\".", t.Kind)
	}
}

// validateFormRecord checks the lead or deal a form creates: someone it
// belongs to, its source, deal type and title template.
func validateFormRecord(t FormTarget, cfg CRMConfig, identity bool, add formProblem) {
	if !identity {
		add("A %s needs someone to belong to: let a field fill in the person's email, the person's name or the company's name.", t.Kind)
	}
	if t.Source != "" && len(cfg.Lists.Sources) > 0 && !hasString(cfg.Lists.Sources, t.Source) {
		add("The source \"%s\" is not in the list of sources.", t.Source)
	}
	if t.DealType != "" && len(cfg.Lists.DealTypes) > 0 && !hasString(cfg.Lists.DealTypes, t.DealType) {
		add("The deal type \"%s\" is not in the list of deal types.", t.DealType)
	}
	for _, ph := range placeholderRe.FindAllString(t.TitleTemplate, -1) {
		if !titlePlaceholders[ph] {
			add("The deal title uses %s, which it cannot fill in. Use {company}, {person} or {form}.", ph)
		}
	}
}

// ValidOrigin reports a web origin: http or https, a host, an optional
// port, nothing after.
func ValidOrigin(s string) bool {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return false
	}
	return u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil && s == u.Scheme+"://"+u.Host
}

func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func hasType(ts []FieldType, t FieldType) bool {
	for _, x := range ts {
		if x == t {
			return true
		}
	}
	return false
}

func hasString(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// FieldErrors are the problems of a submission, a message per field key;
// the key "_form" is about the form as a whole.
type FieldErrors map[string]string

// FormErrorKey is the key of a problem with the form as a whole.
const FormErrorKey = "_form"

func (e FieldErrors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e[k])
	}
	return strings.Join(parts, "; ")
}

// The messages a visitor sees, in the form's language.
const (
	MsgRequired = "required"
	// MsgChoose is a required list of options left without a choice.
	MsgChoose   = "choose"
	MsgTooLong  = "too_long"
	MsgNumber   = "number"
	MsgPercent  = "percent"
	MsgDate     = "date"
	MsgOption   = "option"
	MsgEmail    = "email"
	MsgURL      = "url"
	MsgPhone    = "phone"
	MsgConsent  = "consent"
	MsgCheckbox = "checkbox"
	MsgExpired  = "expired"
	MsgCaptcha  = "captcha"
	MsgFailed   = "failed"
	// MsgTooMany is a list with more entries than the form takes;
	// MsgSpeakerName a co-speaker without a name.
	MsgTooMany     = "too_many"
	MsgSpeakerName = "speaker_name"
	MsgClosed      = "closed"
)

var formMessages = map[string]map[string]string{
	"fr": {
		MsgRequired:    "Veuillez remplir ce champ.",
		MsgChoose:      "Veuillez choisir une option.",
		MsgTooLong:     "Cette réponse est trop longue.",
		MsgNumber:      "Veuillez saisir un nombre.",
		MsgPercent:     "Veuillez saisir un nombre de 0 à 100.",
		MsgDate:        "Veuillez saisir une date au format AAAA-MM-JJ.",
		MsgOption:      "Veuillez choisir l'une des options.",
		MsgEmail:       "Veuillez saisir une adresse e-mail valide.",
		MsgURL:         "Veuillez saisir une adresse web valide.",
		MsgPhone:       "Veuillez saisir un numéro de téléphone valide.",
		MsgConsent:     "Veuillez donner votre accord pour continuer.",
		MsgCheckbox:    "Veuillez cocher la case ou la laisser vide.",
		MsgExpired:     "Le formulaire a expiré. Veuillez l'envoyer de nouveau.",
		MsgCaptcha:     "Veuillez confirmer que vous n'êtes pas un robot.",
		MsgFailed:      "Une erreur s'est produite. Veuillez réessayer dans une minute.",
		MsgTooMany:     "Il y a trop d'entrées ; veuillez en retirer.",
		MsgSpeakerName: "Veuillez indiquer le nom de chaque co-intervenant.",
		MsgClosed:      "Ce formulaire est clos et n'accepte plus de réponses.",
	},
	"en": {
		MsgRequired:    "Please fill in this field.",
		MsgChoose:      "Choose an option.",
		MsgTooLong:     "This answer is too long.",
		MsgNumber:      "Please enter a number.",
		MsgPercent:     "Please enter a number from 0 to 100.",
		MsgDate:        "Please enter a date as YYYY-MM-DD.",
		MsgOption:      "Please choose one of the options.",
		MsgEmail:       "Please enter a valid email address.",
		MsgURL:         "Please enter a valid web address.",
		MsgPhone:       "Please enter a valid phone number.",
		MsgConsent:     "Please give your consent to continue.",
		MsgCheckbox:    "Please tick the box or leave it empty.",
		MsgExpired:     "The form has expired. Please submit it again.",
		MsgCaptcha:     "Please confirm that you are not a robot.",
		MsgFailed:      "Something went wrong. Please try again in a minute.",
		MsgTooMany:     "There are too many entries. Remove some of them.",
		MsgSpeakerName: "Please give each co-speaker a name.",
		MsgClosed:      "This form is closed and takes no more submissions.",
	},
	"ru": {
		MsgRequired:    "Заполните это поле.",
		MsgChoose:      "Выберите вариант.",
		MsgTooLong:     "Ответ слишком длинный.",
		MsgNumber:      "Введите число.",
		MsgPercent:     "Введите число от 0 до 100.",
		MsgDate:        "Введите дату в виде ГГГГ-ММ-ДД.",
		MsgOption:      "Выберите один из вариантов.",
		MsgEmail:       "Введите правильный адрес почты.",
		MsgURL:         "Введите правильный адрес сайта.",
		MsgPhone:       "Введите правильный номер телефона.",
		MsgConsent:     "Чтобы продолжить, дайте согласие.",
		MsgCheckbox:    "Отметьте поле или оставьте его пустым.",
		MsgExpired:     "Срок действия формы истёк. Отправьте её ещё раз.",
		MsgCaptcha:     "Подтвердите, что вы не робот.",
		MsgFailed:      "Что-то пошло не так. Попробуйте ещё раз через минуту.",
		MsgTooMany:     "Записей слишком много. Удалите лишние.",
		MsgSpeakerName: "Укажите имя каждого содокладчика.",
		MsgClosed:      "Приём заявок через эту форму закрыт.",
	},
	"de": {
		MsgRequired:    "Bitte füllen Sie dieses Feld aus.",
		MsgChoose:      "Bitte wählen Sie eine Option.",
		MsgTooLong:     "Diese Antwort ist zu lang.",
		MsgNumber:      "Bitte geben Sie eine Zahl ein.",
		MsgPercent:     "Bitte geben Sie eine Zahl von 0 bis 100 ein.",
		MsgDate:        "Bitte geben Sie ein Datum als JJJJ-MM-TT ein.",
		MsgOption:      "Bitte wählen Sie eine der Optionen.",
		MsgEmail:       "Bitte geben Sie eine gültige E-Mail-Adresse ein.",
		MsgURL:         "Bitte geben Sie eine gültige Webadresse ein.",
		MsgPhone:       "Bitte geben Sie eine gültige Telefonnummer ein.",
		MsgConsent:     "Bitte stimmen Sie zu, um fortzufahren.",
		MsgCheckbox:    "Bitte setzen Sie das Häkchen oder lassen Sie das Feld leer.",
		MsgExpired:     "Das Formular ist abgelaufen. Bitte senden Sie es erneut.",
		MsgCaptcha:     "Bitte bestätigen Sie, dass Sie kein Roboter sind.",
		MsgFailed:      "Etwas ist schiefgelaufen. Bitte versuchen Sie es in einer Minute erneut.",
		MsgTooMany:     "Das sind zu viele Einträge; bitte entfernen Sie einige.",
		MsgSpeakerName: "Bitte geben Sie für jede Ko-Referentin und jeden Ko-Referenten einen Namen an.",
		MsgClosed:      "Dieses Formular ist geschlossen und nimmt keine Einsendungen mehr an.",
	},
}

// FormMessage is a visitor-facing message in a language; English when the
// language has no translation.
func FormMessage(lang, msg string) string {
	if m, ok := formMessages[strings.ToLower(lang)]; ok {
		if s, ok := m[msg]; ok {
			return s
		}
	}
	return formMessages["en"][msg]
}

// rawValues turns one raw answer (a string, a list from a form-encoded
// body, a JSON value) into strings, trimmed, empty ones dropped.
func rawValues(v any) []string {
	var out []string
	push := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	switch x := v.(type) {
	case nil:
	case string:
		push(x)
	case []string:
		for _, s := range x {
			push(s)
		}
	case []any:
		for _, e := range x {
			out = append(out, rawValues(e)...)
		}
	case bool:
		push(strconv.FormatBool(x))
	case float64:
		push(strconv.FormatFloat(x, 'f', -1, 64))
	case int:
		push(strconv.Itoa(x))
	default:
		push(fmt.Sprint(x))
	}
	return out
}

var phoneRe = regexp.MustCompile(`^\+?[0-9 ().\-/]+$`)

// NormalizeSubmission checks a visitor's answers against the form and
// turns them into typed values: strings for text, email (lower-cased
// domain), url (https:// added when the scheme is missing), phone, date
// (YYYY-MM-DD) and select; float64 for number, money and percent; bool for
// checkbox and consent; []string for multiselect. A hidden field takes the
// raw value, else its default. Empty answers are left out; keys the form
// does not know are dropped. A required consent must be given. raw holds
// either a form-encoded body ([]string values) or a decoded JSON object.
func NormalizeSubmission(f Form, raw map[string]any) (map[string]any, FieldErrors) {
	answers := map[string]any{}
	errs := FieldErrors{}
	for _, ff := range f.Fields {
		var v any
		var msg string
		switch ff.Type {
		case FieldSpeakers:
			v, msg = normalizeSpeakersAnswer(ff, raw)
		default:
			vals := rawValues(raw[ff.Key])
			if ff.Type == FieldHidden && len(vals) == 0 && ff.Default != "" {
				vals = []string{ff.Default}
			}
			if ff.Type == FieldCheckbox || ff.Type == FieldConsent {
				v, msg = normalizeTickAnswer(ff, vals)
			} else {
				v, msg = normalizeValueAnswer(ff, vals, f.Language)
			}
		}
		if msg != "" {
			errs[ff.Key] = FormMessage(f.Language, msg)
			continue
		}
		if v != nil {
			answers[ff.Key] = v
		}
	}
	if len(errs) == 0 {
		return answers, nil
	}
	return answers, errs
}

// normalizeSpeakersAnswer checks the co-speakers of a speakers field. It
// returns the answer (nil when there is none) or the message of the problem.
func normalizeSpeakersAnswer(ff FormField, raw map[string]any) (any, string) {
	cs := rawCoSpeakers(raw, ff.Key)
	if len(cs) == 0 {
		if ff.Required {
			return nil, MsgRequired
		}
		return nil, ""
	}
	if len(cs) > MaxCoSpeakers {
		return nil, MsgTooMany
	}
	for i := range cs {
		c := &cs[i]
		bad := ""
		switch {
		case c.Name == "":
			bad = MsgSpeakerName
		case len([]rune(c.Name)) > maxTextLen:
			bad = MsgTooLong
		case len([]rune(c.Bio)) > maxBioLen:
			bad = MsgTooLong
		case c.Email != "":
			e, ok := NormalizeEmail(c.Email)
			if !ok {
				bad = MsgEmail
			}
			c.Email = e
		}
		if bad != "" {
			return nil, bad
		}
	}
	return coSpeakersAnswer(cs), ""
}

// normalizeTickAnswer checks a checkbox or a consent. It returns the answer
// (nil when there is none) or the message of the problem.
func normalizeTickAnswer(ff FormField, vals []string) (any, string) {
	b := false
	if len(vals) > 0 {
		var ok bool
		if b, ok = parseBool(vals[len(vals)-1]); !ok {
			return nil, MsgCheckbox
		}
	}
	if ff.Required && !b {
		if ff.Type == FieldConsent {
			return nil, MsgConsent
		}
		return nil, MsgRequired
	}
	if len(vals) > 0 {
		return b, ""
	}
	return nil, ""
}

// normalizeValueAnswer checks a field that holds a value or a list of
// options. It returns the typed answer (nil when there is none) or the
// message of the problem.
func normalizeValueAnswer(ff FormField, vals []string, lang string) (any, string) {
	if len(vals) == 0 {
		switch {
		case ff.Required && (ff.Type == FieldSelect || ff.Type == FieldMultiselect):
			return nil, MsgChoose
		case ff.Required:
			return nil, MsgRequired
		}
		return nil, ""
	}
	v := vals[0]
	switch ff.Type {
	case FieldMultiselect:
		var picked []string
		seen := map[string]bool{}
		for _, s := range vals {
			if !hasOption(ff.Options, s) {
				return nil, MsgOption
			}
			if !seen[s] {
				seen[s] = true
				picked = append(picked, s)
			}
		}
		return picked, ""
	case FieldSelect:
		if !hasOption(ff.Options, v) {
			return nil, MsgOption
		}
	case FieldNumber, FieldMoney, FieldPercent:
		n, ok := ParseFormNumber(v, lang)
		if !ok {
			return nil, MsgNumber
		}
		if ff.Type == FieldPercent && (n < 0 || n > 100) {
			return nil, MsgPercent
		}
		return n, ""
	case FieldDate:
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return nil, MsgDate
		}
	case FieldEmail:
		e, ok := NormalizeEmail(v)
		if !ok {
			return nil, MsgEmail
		}
		return e, ""
	case FieldURL:
		u, ok := normalizeURL(v)
		if !ok {
			return nil, MsgURL
		}
		return u, ""
	case FieldPhone:
		if !validPhone(v) {
			return nil, MsgPhone
		}
	case FieldTextarea:
		if len([]rune(v)) > maxTextareaLen {
			return nil, MsgTooLong
		}
	default: // text, hidden
		if len([]rune(v)) > maxTextLen {
			return nil, MsgTooLong
		}
	}
	return v, ""
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "true", "on", "1", "yes", "y":
		return true, true
	case "false", "off", "0", "no", "n":
		return false, true
	}
	return false, false
}

func hasOption(opts []Option, v string) bool {
	for _, o := range opts {
		if o.Value == v {
			return true
		}
	}
	return false
}

func normalizeURL(s string) (string, bool) {
	if strings.ContainsAny(s, " \t\n") {
		return "", false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.Contains(u.Hostname(), ".") {
		return "", false
	}
	return s, true
}

func validPhone(s string) bool {
	if !phoneRe.MatchString(s) {
		return false
	}
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n >= 7 && n <= 15
}

// freeMailDomains are the mail providers whose domain says nothing of the
// sender's employer.
var freeMailDomains = map[string]bool{}

// freeMailFamilies are providers with a domain per country (yahoo.co.uk,
// hotmail.fr): matched by the first label.
var freeMailFamilies = map[string]bool{
	"gmail": true, "googlemail": true, "yahoo": true, "ymail": true, "hotmail": true, "outlook": true, "live": true,
	"msn": true, "aol": true, "gmx": true, "yandex": true, "protonmail": true, "zoho": true, "zohomail": true,
	"mail": true, "email": true, "icloud": true, "tutanota": true,
}

func init() {
	for _, d := range strings.Fields(`
		gmail.com googlemail.com yahoo.com ymail.com rocketmail.com outlook.com hotmail.com live.com msn.com
		passport.com windowslive.com icloud.com me.com mac.com aol.com aim.com proton.me protonmail.com
		protonmail.ch pm.me tutanota.com tutanota.de tutamail.com tuta.io tuta.com keemail.me fastmail.com
		fastmail.fm hey.com zoho.com zohomail.com mail.com email.com usa.com post.com gmx.com gmx.net gmx.de
		gmx.at gmx.ch web.de freenet.de t-online.de arcor.de posteo.de posteo.net mailbox.org online.de
		yandex.ru yandex.com yandex.by yandex.kz yandex.ua ya.ru mail.ru bk.ru inbox.ru list.ru internet.ru
		rambler.ru lenta.ru autorambler.ru myrambler.ru ro.ru qip.ru ukr.net i.ua meta.ua tut.by
		mail.kz inbox.lv inbox.lt mail.ee seznam.cz email.cz centrum.cz atlas.cz post.cz volny.cz azet.sk
		zoznam.sk wp.pl o2.pl onet.pl op.pl interia.pl poczta.fm gazeta.pl libero.it virgilio.it tiscali.it
		alice.it tin.it orange.fr wanadoo.fr free.fr laposte.net sfr.fr neuf.fr bbox.fr club-internet.fr
		skynet.be telenet.be ziggo.nl kpnmail.nl planet.nl home.nl hetnet.nl xs4all.nl bluewin.ch hispeed.ch
		sunrise.ch telefonica.net terra.com terra.es btinternet.com sky.com virginmedia.com talktalk.net
		ntlworld.com blueyonder.co.uk comcast.net verizon.net att.net sbcglobal.net bellsouth.net cox.net
		charter.net earthlink.net optonline.net juno.com netzero.net rogers.com shaw.ca sympatico.ca
		bigpond.com optusnet.com.au xtra.co.nz qq.com 163.com 126.com yeah.net sina.com sina.cn sohu.com
		foxmail.com aliyun.com 139.com naver.com hanmail.net daum.net kakao.com nate.com yahoo.co.jp
		docomo.ne.jp ezweb.ne.jp softbank.ne.jp rediffmail.com sify.com uol.com.br bol.com.br ig.com.br
		hushmail.com lavabit.com runbox.com mailfence.com disroot.org riseup.net cock.li duck.com
	`) {
		freeMailDomains[d] = true
	}
}

// IsFreeMailDomain reports a public mail provider's domain (gmail.com,
// yahoo.co.uk, mail.ru, proton.me and the like) or a disposable one
// (IsDisposableDomain), which never stands for a company.
func IsFreeMailDomain(domain string) bool {
	d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if d == "" {
		return false
	}
	if freeMailDomains[d] || disposableDomains[d] {
		return true
	}
	first, rest, ok := strings.Cut(d, ".")
	if !ok || !freeMailFamilies[first] {
		return false
	}
	// A country variant of a family: yahoo.co.uk, hotmail.fr, gmx.at —
	// one or two short labels after the brand, not mail.acme.com.
	labels := strings.Split(rest, ".")
	switch len(labels) {
	case 1:
		return len(labels[0]) == 2
	case 2:
		return (labels[0] == "co" || labels[0] == "com") && len(labels[1]) == 2
	}
	return false
}

// SubmissionPlan is what a submission creates and reuses, decided purely.
// The service assigns ids to new records (Link), writes them, merges the
// custom field values into the person and the company, and stores the
// submission with the ids.
type SubmissionPlan struct {
	// Person is the person the submission is from: an existing one (ID
	// set) or one to create (PersonNew, ID empty); nil when the answers
	// name no one. PersonChanged marks an existing person whose empty
	// fields the answers fill in; PersonMatch says how they were found
	// (email, linkedin, name).
	Person        *Person `json:"person,omitempty"`
	PersonNew     bool    `json:"person_new,omitempty"`
	PersonChanged bool    `json:"person_changed,omitempty"`
	PersonMatch   string  `json:"person_match,omitempty"`
	// Company is the account, existing or to create, as for the person;
	// CompanyMatch is domain, name or person (the reused person's company).
	Company        *Company `json:"company,omitempty"`
	CompanyNew     bool     `json:"company_new,omitempty"`
	CompanyChanged bool     `json:"company_changed,omitempty"`
	CompanyMatch   string   `json:"company_match,omitempty"`
	// PersonFields and CompanyFields are the custom field values the
	// answers set, by key.
	PersonFields  map[string]any `json:"person_fields,omitempty"`
	CompanyFields map[string]any `json:"company_fields,omitempty"`
	// Deal is the lead or deal to create; nil for a form that creates none.
	Deal *Deal `json:"deal,omitempty"`
	// Touch is the engaged touch to log on the person (or the company).
	Touch *Touch `json:"touch,omitempty"`
	// Repeat is the open deal or lead an earlier submission of the same
	// person to the same form opened within the repeat window: this one is
	// added to it (a note and a touch) instead of opening another, and
	// Deal is nil. RepeatOf is that earlier submission.
	Repeat   *Deal  `json:"repeat,omitempty"`
	RepeatOf string `json:"repeat_of,omitempty"`
	// CoSpeakers are the people the co-speakers answer names: found by
	// email or to create (New), all put on the deal.
	CoSpeakers []PlannedPerson `json:"co_speakers,omitempty"`
	// linkPerson moves the person to the company once both have ids.
	linkPerson bool
}

// PlannedPerson is a person a submission names besides its sender.
type PlannedPerson struct {
	Person Person `json:"person"`
	New    bool   `json:"new,omitempty"`
}

// Link gives the new person and company their ids and the submission its
// id, and wires the records to each other: the person to the company, the
// deal to both and to the submission, the touch to both. An id for a
// record the plan does not create is ignored.
func (p *SubmissionPlan) Link(personID, companyID, submissionID string) {
	if p.PersonNew && p.Person != nil {
		p.Person.ID = personID
	}
	if p.CompanyNew && p.Company != nil {
		p.Company.ID = companyID
	}
	cid := ""
	if p.Company != nil {
		cid = p.Company.ID
	}
	pid := ""
	if p.Person != nil {
		pid = p.Person.ID
		if p.linkPerson && cid != "" {
			p.Person.CompanyID = cid
		}
	}
	if p.Deal != nil {
		p.Deal.SubmissionID = submissionID
		p.Deal.CompanyID = cid
		p.Deal.PersonIDs = nil
		p.Deal.PrimaryPersonID = ""
		if pid != "" {
			p.Deal.PersonIDs = []string{pid}
			p.Deal.PrimaryPersonID = pid
		}
	}
	if p.Touch != nil {
		p.Touch.PersonID = pid
		p.Touch.CompanyID = cid
	}
}

// formAnswers reads the answers by where they map to.
type formAnswers struct {
	builtin map[string]string
	custom  map[FieldEntity]map[string]any
}

func readFormAnswers(f Form, answers map[string]any) formAnswers {
	fa := formAnswers{builtin: map[string]string{}, custom: map[FieldEntity]map[string]any{}}
	for _, ff := range f.Fields {
		v, ok := answers[ff.Key]
		if !ok || ff.MapsTo == "" || ff.MapsTo == MapsToNote {
			continue
		}
		if builtinMapsTo[ff.MapsTo] {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				fa.builtin[ff.MapsTo] = s
			}
			continue
		}
		entity, key, _ := strings.Cut(ff.MapsTo, ".")
		e := FieldEntity(entity)
		if fa.custom[e] == nil {
			fa.custom[e] = map[string]any{}
		}
		fa.custom[e][key] = v
	}
	return fa
}

// DealAnswers are the answers a form puts on its deal: the title (the
// answer mapped to deal.title, "" without one) and the deal.* custom
// field values by key.
func DealAnswers(f Form, answers map[string]any) (string, map[string]any) {
	fa := readFormAnswers(f, answers)
	return fa.builtin["deal.title"], fa.custom[EntityDeal]
}

// PlanSubmission decides what a normalized submission creates and reuses.
//
// The company: by the website's domain, else the email's domain unless it
// is a free mail provider's, then by the given name (NameKey); a company the
// reused person already works at, when the answers name none; else a new
// one named as given (or after its domain), in the target's segment. A
// target in a person-centred segment never creates a company: the name
// becomes the person's employer.
//
// The person: by email, then LinkedIn, then the full name at the same
// company; else a new one (the name, or first and last joined, or the
// email), in the target's segment. A reused person and company get their
// empty fields filled from the answers.
//
// The lead or deal (unless the target is none): the title from the answer
// mapped to deal.title or the target's template ({company}, {person},
// {form}; "{company} — {form}" by default), pipeline, stage, source,
// deal type and owner from the target, the UTM, the deal.* custom fields,
// and the form's id. And an engaged touch with the form's title.
func PlanSubmission(f Form, answers map[string]any, utm UTM, d Dataset, now time.Time) SubmissionPlan {
	fa := readFormAnswers(f, answers)
	p := &submissionPlanner{f: f, d: d, b: fa.builtin, t: f.Target, at: now.UTC().Format(time.RFC3339), source: "form:" + f.Slug}
	p.plan = SubmissionPlan{PersonFields: fa.custom[EntityPerson], CompanyFields: fa.custom[EntityCompany]}
	p.readIdentity()
	p.matchPersonByContact()
	p.matchCompany()
	p.planCompany()
	p.matchPersonByName()
	p.planPerson()
	plan := &p.plan
	t := p.t

	// A repeat: the person's earlier submission of this form within the
	// window opened a deal or lead that is still open. A call for papers
	// (a form the committee reviews) takes several talks from one speaker,
	// each a deal of its own.
	if (t.Kind == TargetLead || t.Kind == TargetDeal) && plan.Person != nil && !plan.PersonNew && !f.Review {
		if w := d.Settings.CRM.RepeatWindow(); w > 0 {
			plan.Repeat, plan.RepeatOf = repeatDeal(d, f, plan.Person.ID, now, w)
		}
	}
	p.planCoSpeakers(answers)

	// The lead or deal.
	if (t.Kind == TargetLead || t.Kind == TargetDeal) && (plan.Person != nil || plan.Company != nil) && plan.Repeat == nil {
		plan.Deal = p.newDeal(utm, fa.custom[EntityDeal])
	}

	// The touch.
	if plan.Person != nil || plan.Company != nil {
		plan.Touch = &Touch{At: p.at, Kind: TouchEngaged, By: FormBy, Note: "Form: " + f.Title}
	}
	pid, cid := "", ""
	if plan.Person != nil {
		pid = plan.Person.ID
	}
	if plan.Company != nil {
		cid = plan.Company.ID
	}
	plan.Link(pid, cid, "")
	return p.plan
}

// submissionPlanner holds what PlanSubmission reads from the answers and the
// dataset while it builds the plan step by step.
type submissionPlanner struct {
	f      Form
	d      Dataset
	b      map[string]string
	t      FormTarget
	at     string
	source string
	plan   SubmissionPlan

	email, name, linkedin   string
	companyName             string
	siteDomain, mailDomain  string
	employer                string
	personIdx, companyIndex int
}

// readIdentity reads who submitted the form: the email, the name, LinkedIn,
// the company's name and domains.
func (p *submissionPlanner) readIdentity() {
	b := p.b
	p.personIdx, p.companyIndex = -1, -1
	p.email, _ = NormalizeEmail(b["person.email"])
	p.name = strings.TrimSpace(b["person.name"])
	if p.name == "" {
		p.name = strings.TrimSpace(strings.Join(strings.Fields(b["person.first_name"]+" "+b["person.last_name"]), " "))
	}
	p.linkedin = b["person.linkedin"]
	p.companyName = strings.TrimSpace(b["company.name"])
	p.siteDomain = NormalizeDomain(b["company.website"])
	p.mailDomain = EmailDomain(p.email)
	// A free or disposable mail domain never stands for a company, nor
	// does a placeholder typed as the company ("-", "n/a", "freelance").
	if IsFreeMailDomain(p.mailDomain) {
		p.mailDomain = ""
	}
	if IsFreeMailDomain(p.siteDomain) {
		p.siteDomain = ""
	}
	if IsPlaceholderCompany(p.companyName) {
		p.companyName = ""
	}
}

// matchPersonByContact finds the person by email or LinkedIn first: their
// company helps when the answers name none.
func (p *submissionPlanner) matchPersonByContact() {
	if p.email != "" {
		for i, x := range p.d.People {
			if strings.EqualFold(strings.TrimSpace(x.Email), p.email) {
				p.personIdx, p.plan.PersonMatch = i, "email"
				return
			}
		}
	}
	if k := LinkedInKey(p.linkedin); k != "" {
		for i, x := range p.d.People {
			if LinkedInKey(x.LinkedIn) == k {
				p.personIdx, p.plan.PersonMatch = i, "linkedin"
				return
			}
		}
	}
}

// matchCompany finds the company by domain, then by name, then the one the
// matched person works at when the answers name none.
func (p *submissionPlanner) matchCompany() {
	d := p.d
	for _, dom := range []string{p.siteDomain, p.mailDomain} {
		if p.companyIndex >= 0 || dom == "" {
			continue
		}
		for i, c := range d.Companies {
			if NormalizeDomain(c.Domain) == dom {
				p.companyIndex, p.plan.CompanyMatch = i, "domain"
				break
			}
		}
	}
	if k := NameKey(p.companyName); p.companyIndex < 0 && k != "" {
		for i, c := range d.Companies {
			if NameKey(c.Name) == k {
				p.companyIndex, p.plan.CompanyMatch = i, "name"
				break
			}
		}
	}
	pi := p.personIdx
	if p.companyIndex < 0 && pi >= 0 && p.companyName == "" && p.siteDomain == "" && d.People[pi].CompanyID != "" {
		for i, c := range d.Companies {
			if c.ID == d.People[pi].CompanyID {
				p.companyIndex, p.plan.CompanyMatch = i, "person"
				break
			}
		}
	}
}

// planCompany reuses the matched company, fills its empty fields, or plans
// a new one; in a person-centred segment the name becomes the employer.
func (p *submissionPlanner) planCompany() {
	plan, t, b := &p.plan, p.t, p.b
	domain := p.siteDomain
	if domain == "" {
		domain = p.mailDomain
	}
	switch {
	case p.companyIndex >= 0:
		c := p.d.Companies[p.companyIndex]
		changed := false
		if c.Domain == "" && domain != "" {
			c.Domain, changed = domain, true
		}
		if c.Country == "" && b["company.country"] != "" {
			c.Country, changed = b["company.country"], true
		}
		plan.Company, plan.CompanyChanged = &c, changed
	case t.Segment.PersonCentred():
		p.employer = p.companyName
	case p.companyName != "" || domain != "":
		n := p.companyName
		if n == "" {
			n = domain
		}
		seg := t.Segment
		if seg == "" {
			seg = SegmentOther
		}
		plan.Company = &Company{Name: n, Domain: domain, Country: b["company.country"], Segment: seg,
			Owner: t.Owner, Source: p.source, CreatedAt: p.at, CreatedBy: FormBy}
		plan.CompanyNew, plan.CompanyMatch = true, ""
	}
	if plan.Company == nil {
		plan.CompanyFields = nil
	}
}

// matchPersonByName finds the person by name at the same company when
// neither email nor LinkedIn found them.
func (p *submissionPlanner) matchPersonByName() {
	plan := &p.plan
	k := PersonNameKey(p.name)
	if p.personIdx >= 0 || k == "" || (plan.Company == nil && p.employer == "") {
		return
	}
	for i, x := range p.d.People {
		if PersonNameKey(x.Name) != k {
			continue
		}
		sameCompany := false
		switch {
		case plan.Company != nil && !plan.CompanyNew:
			sameCompany = x.CompanyID == plan.Company.ID ||
				(x.CompanyID == "" && NameKey(x.Employer) != "" && NameKey(x.Employer) == NameKey(plan.Company.Name))
		case plan.Company != nil:
			sameCompany = x.CompanyID == "" && NameKey(x.Employer) != "" && NameKey(x.Employer) == NameKey(plan.Company.Name)
		default:
			sameCompany = x.CompanyID == "" && NameKey(x.Employer) == NameKey(p.employer)
		}
		if sameCompany {
			p.personIdx, plan.PersonMatch = i, "name"
			return
		}
	}
}

// planPerson reuses the matched person, fills their empty fields and links
// them to the company, or plans a new person.
func (p *submissionPlanner) planPerson() {
	plan, t, b := &p.plan, p.t, p.b
	switch {
	case p.personIdx >= 0:
		x := p.d.People[p.personIdx]
		changed := false
		fill := func(dst *string, v string) {
			if *dst == "" && v != "" {
				*dst, changed = v, true
			}
		}
		fill(&x.Email, p.email)
		fill(&x.LinkedIn, p.linkedin)
		fill(&x.Title, b["person.title"])
		fill(&x.Phone, b["person.phone"])
		if x.CompanyID == "" {
			switch {
			case plan.Company != nil:
				plan.linkPerson, changed = true, true
				if x.Employer != "" && NameKey(x.Employer) == NameKey(plan.Company.Name) {
					x.Employer = ""
				}
				if !plan.CompanyNew {
					x.CompanyID = plan.Company.ID
				}
			default:
				fill(&x.Employer, p.employer)
			}
		}
		plan.Person, plan.PersonChanged = &x, changed
	case p.name != "" || p.email != "":
		n := p.name
		if n == "" {
			n = p.email
		}
		x := Person{Name: n, Title: b["person.title"], Email: p.email, LinkedIn: p.linkedin, Phone: b["person.phone"],
			Employer: p.employer, Segment: t.Segment, Owner: t.Owner, Source: p.source, CreatedAt: p.at, CreatedBy: FormBy}
		if x.Segment == "" && plan.Company == nil {
			x.Segment = SegmentOther
		}
		if plan.Company != nil {
			plan.linkPerson = true
			if !plan.CompanyNew {
				x.CompanyID = plan.Company.ID
			}
		}
		plan.Person, plan.PersonNew = &x, true
	}
	if plan.Person == nil {
		plan.PersonFields = nil
	}
}

// planCoSpeakers finds or plans the co-speakers the answers list, leaving
// out the person who submitted the form.
func (p *submissionPlanner) planCoSpeakers(answers map[string]any) {
	plan, t := &p.plan, p.t
	for _, ff := range p.f.Fields {
		if ff.Type != FieldSpeakers {
			continue
		}
		for _, c := range CoSpeakersOf(answers[ff.Key]) {
			pp := PlannedPerson{}
			found := false
			if c.Email != "" {
				for _, x := range p.d.People {
					if strings.EqualFold(strings.TrimSpace(x.Email), c.Email) {
						pp.Person, found = x, true
						break
					}
				}
			}
			if plan.Person != nil && ((c.Email != "" && strings.EqualFold(c.Email, plan.Person.Email)) || (found && pp.Person.ID == plan.Person.ID)) {
				continue
			}
			if !found {
				seg := t.Segment
				if seg == "" {
					seg = SegmentOther
				}
				pp.Person = Person{Name: c.Name, Email: c.Email, Segment: seg, Owner: t.Owner, Source: p.source, CreatedAt: p.at, CreatedBy: FormBy}
				pp.New = true
			}
			plan.CoSpeakers = append(plan.CoSpeakers, pp)
		}
	}
}

// newDeal builds the lead or deal the submission opens.
func (p *submissionPlanner) newDeal(utm UTM, fields map[string]any) *Deal {
	t, at, by := p.t, p.at, FormBy
	deal := Deal{
		Title:        dealTitle(p.f, p.b["deal.title"], p.plan),
		Owner:        t.Owner,
		Source:       t.Source,
		SourceDetail: p.f.Title,
		DealType:     t.DealType,
		FormID:       p.f.ID,
		UTM:          utm,
		Fields:       fields,
		CreatedAt:    at,
		CreatedBy:    by,
	}
	if deal.Source == "" {
		deal.Source = "inbound"
	}
	if t.Kind == TargetLead {
		deal.Status = DealLead
	} else {
		deal.Status = DealOpen
		deal.PipelineID, deal.StageID = t.PipelineID, t.StageID
		deal.StageHistory = []StageEntry{{PipelineID: t.PipelineID, StageID: t.StageID, At: at, By: by}}
	}
	return &deal
}

// repeatDeal finds the open deal or lead that the person's latest earlier
// submission of the form within the window opened (or joined), and that
// submission's id.
func repeatDeal(d Dataset, f Form, personID string, now time.Time, window time.Duration) (*Deal, string) {
	open := map[string]int{}
	for i, dl := range d.CRM.Deals {
		if dl.Status == DealOpen || dl.Status == DealLead {
			open[dl.ID] = i
		}
	}
	var best *Submission
	for i := range d.CRM.Submissions {
		x := &d.CRM.Submissions[i]
		if x.FormID != f.ID || x.PersonID != personID || x.DealID == "" || x.Status == SubmissionSpam || x.Status == SubmissionHeld {
			continue
		}
		if _, ok := open[x.DealID]; !ok {
			continue
		}
		at, err := time.Parse(time.RFC3339, x.At)
		if err != nil || now.Sub(at) > window || at.After(now) {
			continue
		}
		if best == nil || x.At > best.At {
			best = x
		}
	}
	if best == nil {
		return nil, ""
	}
	c := d.CRM.Deals[open[best.DealID]]
	return &c, best.ID
}

// dealTitle fills the title template; a placeholder without a value takes
// the next best name, and dangling separators are trimmed.
func dealTitle(f Form, given string, plan SubmissionPlan) string {
	if given != "" {
		return given
	}
	person := ""
	if plan.Person != nil {
		person = plan.Person.Name
	}
	company := ""
	if plan.Company != nil {
		company = plan.Company.Name
	} else if plan.Person != nil && plan.Person.Employer != "" {
		company = plan.Person.Employer
	}
	tpl := f.Target.TitleTemplate
	if tpl == "" {
		tpl = "{company} — {form}"
	}
	if company == "" && !strings.Contains(tpl, "{person}") {
		company = person
	}
	if person == "" {
		person = company
	}
	s := strings.NewReplacer("{company}", company, "{person}", person, "{form}", f.Title).Replace(tpl)
	s = strings.Join(strings.Fields(s), " ")
	for _, sep := range []string{"—", "–", "-", "|", "/", ":", ","} {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), sep), sep))
	}
	if s == "" {
		s = f.Title
	}
	return s
}
