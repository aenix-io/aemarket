package content

import "regexp"

// WordRule is one word or phrase the owner's text rules forbid or ask to
// check: the global rules ("Ответы в чате", "Тексты для людей") and the
// dictionary of calques in his writing notes.
type WordRule struct {
	// Pattern matches the word forms, lower case, as a whole word.
	Pattern string
	// Level is warning for a word the rules forbid and note for one that
	// is right only with a meaning ("ровно n единиц").
	Level string
	// Message says what is wrong and what the rules write instead.
	Message string
}

// RussianWordRules are checked in Russian texts.
var RussianWordRules = []WordRule{
	// empty intensifiers
	{`честн\p{L}*`, LevelWarning, "An empty intensifier: drop «честно» unless it states a fact."},
	{`по-настоящему`, LevelWarning, "An empty intensifier: drop «по-настоящему»."},
	{`реально`, LevelWarning, "An empty intensifier: drop «реально»."},
	{`именно`, LevelWarning, "An empty intensifier: drop «именно»."},
	{`буквально`, LevelWarning, "An empty intensifier: drop «буквально»."},
	{`по сути`, LevelWarning, "An empty intensifier: drop «по сути»."},
	{`ровно`, LevelNote, "«Ровно» stays only with a measure («ровно n единиц времени»); otherwise drop it."},
	{`конкретно`, LevelNote, "«Конкретно» stays only when it specifies something; otherwise drop it."},
	{`прямо`, LevelNote, "«Прямо» as an intensifier: drop it unless it means a direction."},
	{`действительно`, LevelNote, "«Действительно» as an intensifier: drop it."},
	{`просто`, LevelNote, "«Просто» as an intensifier: drop it unless it means simple."},
	{`конечно`, LevelNote, "«Конечно» as an intensifier: drop it."},
	{`разумеется`, LevelNote, "«Разумеется» as an intensifier: drop it."},
	{`кстати`, LevelNote, "«Кстати» as an intensifier: drop it."},
	{`совсем`, LevelNote, "«Совсем» as an intensifier: drop it unless it carries meaning."},
	{`очень`, LevelNote, "«Очень» as an intensifier: drop it or say how much."},
	{`куда сильнее`, LevelWarning, "An empty intensifier: say how much stronger."},
	{`на редкость`, LevelWarning, "An empty intensifier: drop «на редкость»."},
	// decoration
	{`пожалуй`, LevelWarning, "A decorative opener: drop «пожалуй»."},
	{`наконец`, LevelWarning, "A decorative opener: drop «наконец» unless it ends a list."},
	{`куда важнее`, LevelWarning, "A decorative phrase: say what matters and why."},
	// calques
	{`молча`, LevelWarning, "«Молча» about a program is a calque of “silently”: say what it does («принимает запрос без ошибки», «пропускает, ничего не сообщая»)."},
	{`против`, LevelNote, "«Против» in the sense of a comparison or a check is forbidden: «сравнили A с Б», «сверили с эталоном». It stays only for real opposition."},
	{`плоскост\p{L}* управления|управляющ\p{L}* плоскост\p{L}*`, LevelWarning, "Write «control plane» (masculine), never «плоскость управления»."},
	{`сервер\p{L}* api`, LevelWarning, "Write «API-сервер», never «сервер API»."},
	{`планировщик\p{L}*`, LevelWarning, "Write «скедулер», not «планировщик»."},
	{`контрольн\p{L}* групп\p{L}*`, LevelWarning, "Write «cgroups», not «контрольные группы»."},
	{`механизм\p{L}* агрегации|агрегаци\p{L}* api|сло\p{L}* агрегации`, LevelWarning, "Write «API Aggregation Layer»; the term is not translated."},
	{`плоскост\p{L}* данных`, LevelNote, "Engineers say «data plane»; check whether the term should stay in English."},
	{`флот\p{L}*`, LevelWarning, "For many sites and clusters write «мультикластер» or «центр управления площадками», never «флот»."},
	{`выпуск\p{L}*`, LevelNote, "In the sense of a release write «версия» or «новая версия системы»."},
	{`слот\p{L}*`, LevelWarning, "Write «системный раздел», not «слот»."},
	{`раздел\p{L}* состояния`, LevelWarning, "Write «раздел с данными узла», not «раздел состояния»."},
	{`идентичност\p{L}* узла`, LevelWarning, "Write «ключи и сертификаты, по которым кластер узнаёт узел»."},
	{`настоящ\p{L}* корень`, LevelWarning, "Write «делает найденную файловую систему корнем системы»."},
	{`погиб\p{L}*|умер(?:ш\p{L}*|л\p{L}*|еть)?|умира\p{L}*`, LevelWarning, "A calque of “dies”: «завершилась аварийно», «прервана»."},
	{`отпуст\p{L}* (?:замок|блокировк\p{L}*|мьютекс\p{L}*)`, LevelWarning, "A calque of “release a lock”: «освободить блокировку»."},
	{`замок|замка|замком|замку`, LevelNote, "If this is a lock in code, write «блокировка»."},
	{`уме(?:ет|ют) в`, LevelWarning, "A calque: «поддерживает BFD», not «умеет в BFD»."},
	{`говорит по`, LevelNote, "About a protocol: «обменивается маршрутами по BGP», not «говорит по BGP»."},
	{`ноги`, LevelNote, "About builds write «сборка под arm64», not «ноги»."},
	{`вебхук\p{L}*`, LevelNote, "Slang: describe the action, or keep «admission webhooks» as the term."},
	{`публикатор\p{L}*`, LevelNote, "Slang: describe the action."},
	{`тенантск\p{L}*`, LevelWarning, "Write «тенантный», not «тенантский»."},
	{`кандидатн\p{L}* конфигурац\p{L}*|подтверждаем\p{L}* применени\p{L}*`, LevelNote, "Slang: describe the action."},
	{`отваливал\p{L}*|мигани\p{L}* линка`, LevelNote, "Slang: «по истечении времени ожидания», «обрыв связи»."},
}

type wordMatcher struct {
	rule WordRule
	re   *regexp.Regexp
}

var russianMatchers = compileRules(RussianWordRules)

func compileRules(rules []WordRule) []wordMatcher {
	out := make([]wordMatcher, 0, len(rules))
	for _, r := range rules {
		re := regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_-])(` + r.Pattern + `)(?:$|[^\p{L}\p{N}_])`)
		out = append(out, wordMatcher{rule: r, re: re})
	}
	return out
}
