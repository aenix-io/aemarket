package content

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// TaskInput is what a button of the editor asks for.
type TaskInput struct {
	Kind string `json:"kind"`
	// To is the target language of a translation (en or ru, or another
	// code); Retake asks to reshoot the pictures for it.
	To     string `json:"to,omitempty"`
	Retake bool   `json:"retake,omitempty"`
	// Wishes are the owner's words for a draft, an announcement or the
	// posts.
	Wishes string `json:"wishes,omitempty"`
	// CommentIDs narrows a comments task to some of the open comments.
	CommentIDs []string `json:"comment_ids,omitempty"`
	// Destinations are the destinations a variants task writes posts for.
	Destinations []string `json:"destinations,omitempty"`
	// Posts are the publisher's own lines of a variants task: one per post
	// already made in the composer, with its id and the destination's
	// rules. They replace Destinations.
	Posts []string `json:"posts,omitempty"`
	// VideoID names the video of a video_meta task.
	VideoID string `json:"video_id,omitempty"`
}

// OpenNetForm is the address of OpenNet's news form.
const OpenNetForm = "https://www.opennet.ru/announce_news.shtml?cache=off"

// OpenNetRules is how OpenNet news are written: https://wiki.opennet.ru/NewsRules,
// the form's own hints and published news. The text is the dashboard's.
const OpenNetRules = `Правила новости для OpenNet (https://wiki.opennet.ru/NewsRules и подсказки формы https://www.opennet.ru/announce_news.shtml):
- Русский язык, третье лицо, нейтральный тон новостного сайта: никаких «мы», «наш», обращений к читателю, рекламы и оценок без подтверждения («лучший», «уникальный», «самый»). Автор и компания упоминаются как сторона: «компания Ænix», «разработчики проекта», «автор статьи».
- Заголовок — одна короткая фраза до 150 знаков, по которой сразу ясна суть. Типовые формы: «Выпуск X 1.2 …», «Опубликован …», «Представлен X, …», «Проект X …», «Для X подготовлен …». Без кликбейта и вырванных фраз.
- Первый абзац исчерпывает суть события. Первая ссылка в первом предложении ведёт на основной источник — конкретный материал, а не главную страницу. Для программного проекта в первом абзаце — ссылка на репозиторий, язык, на котором написан код, и лицензия («Код написан на языке Go и распространяется под лицензией Apache-2.0»).
- Без воды, канцелярита, штампов и усилителей. Длинные предложения разбивать. Перечни фактов и изменений — списком, по пункту на строку, а не в одном абзаце.
- Неочевидные термины — с английским вариантом в скобках, аббревиатуры расшифровывать. Имена команд, параметров и ресурсов — в прямых кавычках: "talosctl upgrade".
- Объём — обычно 200–600 слов: это пересказ сути источника для новостной ленты, а не перепечатка статьи. Копипаста запрещена, принимаются только оригинальные тексты, написанные для OpenNet.
- Разметка формы OpenNet, а не Markdown: ссылка в тексте — [[https://адрес текст ссылки]], пункт списка — строка, начинающаяся с «** », подзаголовок — строка с «++ ». Картинки не вставлять (при необходимости — просто ссылкой).
- Если при разработке проекта применялись AI-инструменты, OpenNet пишет об этом одной фразой («При разработке применяются AI-инструменты»).
Образец оформления — новость владельца о HeimdallOS: https://www.opennet.ru/opennews/art.shtml?num=66926`

// Errors of BuildTask; the service turns them into refusals.
var (
	ErrUnknownKind   = errors.New("unknown task kind")
	ErrNoComments    = errors.New("there are no new comments to send")
	ErrNoSource      = errors.New("there is nothing to work from: the article has no text")
	ErrSameLanguage  = errors.New("the article is already in that language and there is no other version to translate from")
	ErrNoDestination = errors.New("choose at least one destination")
	ErrNoVideo       = errors.New("a video_meta task names a video")
	ErrNoLocal       = errors.New("the article names no files in the project folders to copy its text from")
)

var langNames = map[string][2]string{
	"ru": {"русский", "русская версия"},
	"en": {"английский", "английская версия"},
}

func langName(l string) (to, version string) {
	if n, ok := langNames[l]; ok {
		return n[0], n[1]
	}
	if l == LangOpenNet {
		return "OpenNet", "новость для OpenNet"
	}
	return "язык «" + l + "»", "версия «" + l + "»"
}

// header opens every task: what article, where its versions are and how to
// reach them through the aemarket MCP.
func header(a Article) []string {
	lines := []string{
		"# Задание из редактора статей aemarket", "",
		fmt.Sprintf("Статья: «%s». Проект: %s. Номер статьи в aemarket: %s.", a.ShownTitle(), orDash(a.Project), a.ID),
	}
	for _, l := range versionLangs(a) {
		_, v := langName(l)
		state := "есть в aemarket"
		if !a.HasLang(l) {
			state = "пока нет"
		}
		local := ""
		if p := a.Local[l]; p != "" {
			local = ", локальная копия: " + p
		}
		lines = append(lines, fmt.Sprintf("%s: %s%s.", capitalize(v), state, local))
	}
	lines = append(lines, "",
		"Работай через MCP aemarket: прочитай статью инструментом content_get, а каждую правку сохраняй через content_put "+
			"с hash той версии, которую прочитал. Если content_put ответит, что текст изменился, перечитай статью и внеси правку "+
			"в новую версию: владелец правит текст в редакторе одновременно с тобой, и его правки откатывать нельзя. "+
			"Если MCP aemarket недоступен, правь локальную копию: мост синхронизирует её обратно.",
		"Тексты пиши по правилам «Тексты для людей» из ~/.claude/CLAUDE.md.", "")
	return lines
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

func orDash(s string) string {
	if s == "" {
		return "не указан"
	}
	return s
}

// versionLangs are ru and en and every other language on file, opennet
// last when it is there.
func versionLangs(a Article) []string {
	out := []string{"ru", "en"}
	for _, l := range a.Langs {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	SortLangs(out)
	return out
}

func footer(taskID string) []string {
	return []string{"", fmt.Sprintf("Когда закончишь, закрой задание инструментом content_done (task_id %s) с короткой запиской о том, что сделано.", taskID)}
}

// publishedLinks lists the publications as "destination: url".
func publishedLinks(a Article, skip string) string {
	var parts []string
	for _, p := range a.Publications {
		if p.Destination == skip || p.URL == "" {
			continue
		}
		parts = append(parts, DestinationLabel(p.Destination)+": "+p.URL)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

// BuildTask writes the text of a task for an article: the lines and the
// comment ids it covers. The task id goes into the closing line.
func BuildTask(a Article, taskID string, in TaskInput) ([]string, []string, error) {
	lines := header(a)
	switch in.Kind {
	case TaskComments:
		return taskComments(a, taskID, in, lines)
	case TaskTranslate:
		return taskTranslate(a, taskID, in, lines)
	case TaskDraft:
		lang := "ru"
		lines = append(lines, fmt.Sprintf("Напиши черновик статьи и сохрани его через content_put с lang %q. "+
			"Картинки — реальные скриншоты и GIF со стенда; клади их в папку img/ рядом с локальной копией, мост загрузит их в aemarket.", lang))
		about := a.Note
		if about == "" {
			about = a.ShownTitle()
		}
		lines = append(lines, "Что о статье сказано в роадмапе: "+about)
		if w := strings.TrimSpace(in.Wishes); w != "" {
			lines = append(lines, "", "Пожелания владельца: "+w)
		}
		return append(lines, footer(taskID)...), nil, nil
	case TaskOpenNet:
		return taskOpenNet(a, taskID, lines)
	case TaskAnnounce:
		links := publishedLinks(a, "")
		if links == "" {
			links = "ссылок пока нет"
		}
		lines = append(lines, "Подготовь анонс статьи для соцсетей: пост для Telegram по правилам площадки из ~/.claude/CLAUDE.md, "+
			"пост для LinkedIn на английском и короткий пост для X.",
			"Ссылки на публикации: "+links+".")
		if w := strings.TrimSpace(in.Wishes); w != "" {
			lines = append(lines, "Пожелания владельца к анонсу: "+w)
		}
		lines = append(lines, "Анонсы только подготовь и покажи в записке к content_done, сам не публикуй.")
		return append(lines, footer(taskID)...), nil, nil
	case TaskVariants:
		return taskVariants(a, taskID, in, lines)
	case TaskVideoMeta:
		if strings.TrimSpace(in.VideoID) == "" {
			return nil, nil, ErrNoVideo
		}
		lines = append(lines, fmt.Sprintf("Напиши для видео %s название, описание и главы по его расшифровке и сохрани их через content_video_put. "+
			"Название — до 100 знаков, описание — до 5000, главы начинаются с 00:00, их не меньше трёх, каждая не короче 10 секунд.", in.VideoID))
		return append(lines, footer(taskID)...), nil, nil
	case TaskSyncLocal:
		return taskSyncLocal(a, taskID, lines)
	}
	return nil, nil, fmt.Errorf("%w %q (%s)", ErrUnknownKind, in.Kind, strings.Join(TaskKinds, ", "))
}

// taskComments writes the task lines for TaskComments.
func taskComments(a Article, taskID string, in TaskInput, lines []string) ([]string, []string, error) {
	var picked []Comment
	for _, c := range a.OpenComments() {
		if len(in.CommentIDs) == 0 || slices.Contains(in.CommentIDs, c.ID) {
			picked = append(picked, c)
		}
	}
	if len(picked) == 0 {
		return nil, nil, ErrNoComments
	}
	lines = append(lines, "Владелец оставил комментарии к фрагментам текста. Внеси правки по каждому. "+
		"Если правка касается смысла, поправь и другие языковые версии, если они есть.", "")
	ids := make([]string, 0, len(picked))
	for n, c := range picked {
		_, v := langName(c.Lang)
		lines = append(lines, fmt.Sprintf("%d. [%s, %s] Фрагмент: «%s»", n+1, c.ID, v, c.Quote), "   Комментарий: "+c.Text, "")
		ids = append(ids, c.ID)
	}
	lines = append(lines, "Каждый отработанный комментарий закрой инструментом content_resolve (article_id и ids) "+
		"с короткой запиской, как он решён; если по комментарию нужно что-то сказать владельцу, напиши это в записке.")
	return append(lines, footer(taskID)...), ids, nil
}

// taskTranslate writes the task lines for TaskTranslate.
func taskTranslate(a Article, taskID string, in TaskInput, lines []string) ([]string, []string, error) {
	to := in.To
	if to == "" {
		to = "en"
	}
	if !ValidLang(to) || to == LangOpenNet {
		return nil, nil, fmt.Errorf("%w: %q is not a language", ErrUnknownKind, to)
	}
	src := ""
	for _, l := range []string{"ru", "en"} {
		if l != to && a.Texts[l] != "" {
			src = l
			break
		}
	}
	if src == "" {
		for _, l := range a.Langs {
			if l != to && l != LangOpenNet && a.Texts[l] != "" {
				src = l
				break
			}
		}
	}
	if src == "" {
		if a.Texts[to] != "" {
			return nil, nil, ErrSameLanguage
		}
		return nil, nil, ErrNoSource
	}
	toName, _ := langName(to)
	_, srcName := langName(src)
	lines = append(lines, fmt.Sprintf("Переведи статью на %s (исходный текст — %s) и сохрани перевод через content_put с lang %q.", toName, srcName, to))
	if a.HasLang(to) {
		lines = append(lines, "Перевод уже есть: возьми его заново целиком по текущей исходной версии.")
	}
	rule := "Перевод должен читаться как текст, написанный на этом языке: без подстрочника и калек, с той же структурой разделов и теми же ссылками."
	if to == "en" {
		rule += " Английский текст — по правилам английских текстов владельца."
	}
	lines = append(lines, rule, "")
	if in.Retake {
		lines = append(lines, "Картинки нужно переснять для этой версии: скриншоты и GIF с интерфейсом и текстом на языке перевода. "+
			"Снимай на стенде по правилам из ~/.claude/CLAUDE.md и ссылайся на новые файлы из перевода; "+
			fmt.Sprintf("клади их в папку img-%s рядом с локальной копией статьи, мост загрузит их в aemarket. ", to)+
			"То, что переснять нельзя, оставь из исходной версии.")
	} else {
		lines = append(lines, "Картинки оставь те же, что в исходной версии.")
	}
	return append(lines, footer(taskID)...), nil, nil
}

// taskOpenNet writes the task lines for TaskOpenNet.
func taskOpenNet(a Article, taskID string, lines []string) ([]string, []string, error) {
	if a.Texts["ru"] == "" && a.Texts["en"] == "" {
		return nil, nil, ErrNoSource
	}
	links := publishedLinks(a, "opennet")
	source := "статья ещё нигде не опубликована, поэтому во второй строке оставь «Источник: (появится после публикации)» — публикатор подставит адрес."
	if links != "" {
		source = links + ". Возьми русскую публикацию, если она есть, иначе каноническую английскую."
	}
	lines = append(lines, fmt.Sprintf("Собери из статьи новость для OpenNet и сохрани её через content_put с lang %q.", LangOpenNet), "",
		"Формат текста: первая строка — заголовок новости; вторая — «Источник: <адрес>»; дальше пустая строка и "+
			"текст новости в разметке формы OpenNet. Этот текст владелец правит в редакторе, а публикатор переносит "+
			"в форму как есть: заголовок — в поле «Название», текст — в «Текст», адрес источника — в «Ссылка».",
		"Источник — опубликованная статья: "+source, "",
		OpenNetRules, "",
		"Новость пиши сам, своими словами, по фактам статьи: не сокращай и не пересказывай статью абзац за абзацем.")
	return append(lines, footer(taskID)...), nil, nil
}

// taskVariants writes the task lines for TaskVariants.
func taskVariants(a Article, taskID string, in TaskInput, lines []string) ([]string, []string, error) {
	if len(in.Destinations) == 0 && len(in.Posts) == 0 {
		return nil, nil, ErrNoDestination
	}
	if a.Texts["ru"] == "" && a.Texts["en"] == "" {
		return nil, nil, ErrNoSource
	}
	lines = append(lines, "Напиши варианты публикации статьи для площадок ниже, каждый в родном формате своей площадки, "+
		"и сохрани каждый через content_variant_put. Проверь каждый вариант через content_checks и исправь ошибки. "+
		"Публикует владелец после своего одобрения, сам ничего не публикуй.", "")
	for n, d := range in.Destinations {
		lines = append(lines, fmt.Sprintf("%d. %s", n+1, DestinationLabel(d)))
	}
	for n, p := range in.Posts {
		lines = append(lines, fmt.Sprintf("%d. %s", len(in.Destinations)+n+1, p))
	}
	if w := strings.TrimSpace(in.Wishes); w != "" {
		lines = append(lines, "", "Пожелания владельца: "+w)
	}
	return append(lines, footer(taskID)...), nil, nil
}

// taskSyncLocal writes the task lines for TaskSyncLocal.
func taskSyncLocal(a Article, taskID string, lines []string) ([]string, []string, error) {
	var missing []string
	for _, l := range versionLangs(a) {
		if a.Local[l] != "" && !a.HasLang(l) {
			missing = append(missing, l)
		}
	}
	if len(missing) == 0 {
		return nil, nil, ErrNoLocal
	}
	lines = append(lines, "Текст этой статьи есть только в файлах папки проекта, а в aemarket его нет. "+
		"Перенеси его в aemarket, ничего в нём не меняя:", "")
	for n, l := range missing {
		_, v := langName(l)
		lines = append(lines, fmt.Sprintf("%d. %s: прочитай файл %s и сохрани его текст через content_put с lang %q и пустым hash.", n+1, capitalize(v), a.Local[l], l))
	}
	lines = append(lines, "",
		"Если файла нет по этому пути, папку проекта, скорее всего, перенесли в папку группы внутри ~/projects: найди файл с тем же именем и тем же хвостом пути, "+
			"сохрани его текст и укажи новый путь в записке к content_done. Если файла нет нигде, ничего не сохраняй и напиши об этом в записке.",
		"Картинки, на которые ссылается текст, загрузит мост синхронизации (aemarket content sync), когда путь станет верным.")
	return append(lines, footer(taskID)...), nil, nil
}

// AddPosts adds the publisher's lines of more posts to a variants task
// that is still queued, numbered after the posts it has, so a second
// "Write the posts" joins the task Claude has not taken yet instead of
// being refused. ok is false for any other task.
func AddPosts(t Task, posts []string) (Task, bool) {
	if t.Kind != TaskVariants || t.Status != TaskQueued || len(posts) == 0 {
		return t, false
	}
	end := len(t.Lines)
	if f := footer(t.ID); end >= len(f) && slices.Equal(t.Lines[end-len(f):], f) {
		end -= len(f)
	}
	n := 0
	last := 0
	for i, l := range t.Lines[:end] {
		if m := numbered.FindStringSubmatch(l); m != nil {
			n, last = n+1, i
		}
	}
	if n == 0 {
		return t, false
	}
	var add []string
	for i, p := range posts {
		add = append(add, fmt.Sprintf("%d. %s", n+i+1, p))
	}
	lines := append(slices.Clone(t.Lines[:last+1]), add...)
	t.Lines = append(lines, t.Lines[last+1:]...)
	return t, true
}

var numbered = regexp.MustCompile(`^(\d+)\. `)
