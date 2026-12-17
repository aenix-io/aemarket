package content

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestHash(t *testing.T) {
	x1, x2 := Hash("x"), Hash("x")
	if Hash("a") == Hash("b") || len(Hash("a")) != 16 || x1 != x2 {
		t.Fatal("hash must be a stable 16-hex mark that tells texts apart")
	}
}

func TestTitleOf(t *testing.T) {
	cases := []struct{ in, want string }{
		{"# Заголовок\n\nтекст", "Заголовок"},
		{"\n\n![pic](img/01.png)\n**Title** here", "Title** here"},
		{"---\ntitle: \"From front\"\nslug: x\n---\n# Other", "From front"},
		{"---\nslug: x\n---\n## Body title", "Body title"},
		{"", ""},
		{"<!-- c -->\n> quote\n| t |\nPlain", "Plain"},
	}
	for _, c := range cases {
		if got := TitleOf(c.in); got != c.want {
			t.Errorf("TitleOf(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestImagesSkipCode(t *testing.T) {
	text := "![a](img/01.png)\n```\n![x](img/99.png)\n```\nsee ![](https://x/y.png \"t\")"
	got := Images(text)
	if len(got) != 2 || got[0].Src != "img/01.png" || got[0].Line != 1 || got[1].Title != "t" || got[1].Line != 5 {
		t.Fatalf("Images = %+v", got)
	}
}

func TestCleanImageName(t *testing.T) {
	cases := map[string]string{
		"img/01.png": "img/01.png", "./img/a.png": "img/a.png", "../x.png": "../x.png", "../../img/x.png": "../../img/x.png",
		"../../../x.png": "", "..": "", "../..": "", "/etc/passwd": "", "img/../../x": "../x", "img/../../../../x": "", "a\\b.png": "", "": "", "img//b.png": "img/b.png",
	}
	for in, want := range cases {
		if got := CleanImageName(in); got != want {
			t.Errorf("CleanImageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNextImageName(t *testing.T) {
	cases := []struct {
		have map[string]Image
		ext  string
		want string
	}{
		{nil, "png", "img/01.png"},
		{map[string]Image{"img/01.png": {}, "img/07.gif": {}, "pic.png": {}}, ".jpeg", "img/08.jpg"},
		{map[string]Image{"img/09.png": {}}, "", "img/10.png"},
	}
	for _, c := range cases {
		if got := NextImageName(c.have, c.ext); got != c.want {
			t.Errorf("NextImageName(%v, %q) = %q, want %q", c.have, c.ext, got, c.want)
		}
	}
}

func TestSlugOf(t *testing.T) {
	cases := map[string]string{
		"Kubernetes Is the Kernel!": "kubernetes-is-the-kernel",
		"Облако на Raspberry Pi":    "oblako-na-raspberry-pi",
		"  --  ":                    "",
	}
	for in, want := range cases {
		if got := SlugOf(in); got != want {
			t.Errorf("SlugOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLangs(t *testing.T) {
	ls := []string{LangOpenNet, "pt-br", "en", "de", "ru"}
	SortLangs(ls)
	if !reflect.DeepEqual(ls, []string{"ru", "en", "de", "pt-br", LangOpenNet}) {
		t.Fatalf("SortLangs = %v", ls)
	}
	for l, ok := range map[string]bool{"ru": true, "pt-br": true, "opennet": true, "RU": false, "../x": false, "": false} {
		if ValidLang(l) != ok {
			t.Errorf("ValidLang(%q) = %v", l, !ok)
		}
	}
	for id, ok := range map[string]bool{"5f09bfd14f6023e2": true, "01HZ-ab_c": true, "../x": false, "": false, "a/b": false} {
		if ValidID(id) != ok {
			t.Errorf("ValidID(%q) = %v", id, !ok)
		}
	}
}

func TestArticleText(t *testing.T) {
	var a Article
	a.SetText("en", "# Hello\n")
	a.SetText("ru", "# Привет\n")
	if !reflect.DeepEqual(a.Langs, []string{"ru", "en"}) || a.Hash["ru"] != Hash("# Привет\n") || a.ShownTitle() != "Привет" || a.MainLang() != "ru" {
		t.Fatalf("article after SetText: %+v", a)
	}
	b := a.Clone()
	b.Texts["ru"] = "changed"
	if a.Texts["ru"] == "changed" {
		t.Fatal("Clone shares the texts")
	}
	a.DropText("ru")
	if a.HasLang("ru") || a.MainLang() != "en" {
		t.Fatalf("DropText left %v", a.Langs)
	}
	if (Article{}).ShownTitle() != "Untitled" || (Article{Title: "T"}).ShownTitle() != "T" {
		t.Fatal("ShownTitle fallbacks")
	}
}

func TestEffectiveStage(t *testing.T) {
	text := map[string]string{"ru": "x"}
	cases := []struct {
		name  string
		a     Article
		tasks []Task
		want  Stage
	}{
		{"no text is an idea", Article{ID: "a"}, nil, StageIdea},
		{"text is a draft", Article{ID: "a", Langs: []string{"ru"}, Texts: text}, nil, StageDraft},
		{"only opennet is still an idea", Article{ID: "a", Langs: []string{LangOpenNet}, Texts: map[string]string{LangOpenNet: "x"}}, nil, StageIdea},
		{"comments mean review", Article{ID: "a", Langs: []string{"ru"}, Texts: text, Comments: []Comment{{ID: "c"}}}, nil, StageReview},
		{"set by hand wins", Article{ID: "a", Stage: StageReady}, nil, StageReady},
		{"published by hand", Article{ID: "a", Stage: StagePublished}, nil, StagePublished},
		{"a publication publishes", Article{ID: "a", Stage: StageReady, Publications: []Publication{{Destination: "habr"}}}, nil, StagePublished},
		{"a taken task is agent", Article{ID: "a", Stage: StageReady, Publications: []Publication{{Destination: "habr"}}}, []Task{{ArticleID: "a", Status: TaskTaken}}, StageAgent},
		{"a queued task is not yet agent", Article{ID: "a", Stage: StageReady}, []Task{{ArticleID: "a", Status: TaskQueued}}, StageReady},
		{"another article's task", Article{ID: "a", Stage: StageDraft}, []Task{{ArticleID: "b", Status: TaskTaken}}, StageDraft},
		{"a stored agent stage is derived again", Article{ID: "a", Stage: StageAgent, Langs: []string{"ru"}, Texts: text}, nil, StageDraft},
	}
	for _, c := range cases {
		if got := EffectiveStage(c.a, c.tasks); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if !StageReady.Settable() || StageAgent.Settable() || StagePublished.Settable() || Stage("x").Valid() {
		t.Error("stage rules")
	}
}

func TestActiveTask(t *testing.T) {
	ts := []Task{{ID: "1", ArticleID: "a", Status: TaskDone}, {ID: "2", ArticleID: "a", Status: TaskQueued}, {ID: "3", ArticleID: "a", Status: TaskTaken}}
	if got := ActiveTask("a", ts); got == nil || got.ID != "3" {
		t.Fatalf("ActiveTask prefers the taken one: %+v", got)
	}
	if ActiveTask("b", ts) != nil || !ts[1].Active() || ts[0].Active() {
		t.Fatal("ActiveTask of another article")
	}
	if (Task{Lines: []string{"a", "b"}}).Text() != "a\nb\n" {
		t.Fatal("Task.Text")
	}
}

func TestCommentRules(t *testing.T) {
	cs := []Comment{{ID: "1", Status: CommentOpen}, {ID: "2", Status: CommentOpen}, {ID: "3", Status: CommentDone, Reply: "old"}}
	sent := MarkSent(cs, []string{"1"})
	if sent[0].Status != CommentSent || sent[1].Status != CommentOpen || cs[0].Status != CommentOpen {
		t.Fatalf("MarkSent: %+v (original %+v)", sent, cs)
	}
	back := Reopen(sent, []string{"1", "2"})
	if back[0].Status != CommentOpen {
		t.Fatal("Reopen")
	}
	all, n := Resolve(sent, nil, "fixed", "claude:s1", "t")
	if n != 2 || all[0].Status != CommentDone || all[0].Reply != "fixed" || all[0].ResolvedBy != "claude:s1" || all[2].Reply != "old" {
		t.Fatalf("Resolve all: %d %+v", n, all)
	}
	one, n := Resolve(cs, []string{"2"}, "", "tym83", "t")
	if n != 1 || one[1].Status != CommentDone || one[0].Status != CommentOpen {
		t.Fatalf("Resolve one: %d %+v", n, one)
	}
	a := Article{Comments: cs}
	if len(a.OpenComments()) != 2 {
		t.Fatal("OpenComments")
	}
	if c, ok := a.Comment("3"); !ok || c.Reply != "old" {
		t.Fatal("Comment lookup")
	}
}

func article() Article {
	a := Article{ID: "art1", Project: "dream100", Local: map[string]string{"ru": "~/projects/dream100/a/article.ru.md"},
		Comments:     []Comment{{ID: "c1", Lang: "ru", Quote: "фрагмент", Text: "поправь", Status: CommentOpen}, {ID: "c2", Lang: "en", Quote: "q", Text: "t", Status: CommentOpen}, {ID: "c3", Status: CommentDone}},
		Publications: []Publication{{Destination: "habr", URL: "https://habr.com/x"}}}
	a.SetText("ru", "# Статья\n\nТекст.\n")
	return a
}

func TestBuildTask(t *testing.T) {
	a := article()
	cases := []struct {
		name    string
		in      TaskInput
		art     Article
		err     error
		want    []string
		wantIDs []string
	}{
		{"comments", TaskInput{Kind: TaskComments}, a, nil, []string{"[c1, русская версия] Фрагмент: «фрагмент»", "Комментарий: поправь", "content_resolve", "content_done (task_id T1)"}, []string{"c1", "c2"}},
		{"some comments", TaskInput{Kind: TaskComments, CommentIDs: []string{"c2"}}, a, nil, []string{"[c2, английская версия]"}, []string{"c2"}},
		{"no comments", TaskInput{Kind: TaskComments}, Article{ID: "x"}, ErrNoComments, nil, nil},
		{"translate", TaskInput{Kind: TaskTranslate, To: "en"}, a, nil, []string{"Переведи статью на английский (исходный текст — русская версия)", `lang "en"`, "Картинки оставь те же", "правилам английских текстов"}, nil},
		{"translate retake", TaskInput{Kind: TaskTranslate, To: "en", Retake: true}, a, nil, []string{"переснять", "img-en"}, nil},
		{"translate without text", TaskInput{Kind: TaskTranslate, To: "en"}, Article{ID: "x"}, ErrNoSource, nil, nil},
		{"translate to opennet", TaskInput{Kind: TaskTranslate, To: LangOpenNet}, a, ErrUnknownKind, nil, nil},
		{"draft", TaskInput{Kind: TaskDraft, Wishes: "про GPU"}, Article{ID: "x", Note: "«Статья» — идея"}, nil, []string{"Напиши черновик", "«Статья» — идея", "Пожелания владельца: про GPU"}, nil},
		{"opennet", TaskInput{Kind: TaskOpenNet}, a, nil, []string{`lang "opennet"`, "Habr: https://habr.com/x", "wiki.opennet.ru/NewsRules"}, nil},
		{"opennet without text", TaskInput{Kind: TaskOpenNet}, Article{ID: "x"}, ErrNoSource, nil, nil},
		{"announce", TaskInput{Kind: TaskAnnounce, Wishes: "коротко"}, a, nil, []string{"Telegram", "LinkedIn", "Пожелания владельца к анонсу: коротко", "сам не публикуй"}, nil},
		{"variants", TaskInput{Kind: TaskVariants, Destinations: []string{"x", "mastodon"}}, a, nil, []string{"1. X", "2. Mastodon", "content_variant_put"}, nil},
		{"variants without destinations", TaskInput{Kind: TaskVariants}, a, ErrNoDestination, nil, nil},
		{"video meta", TaskInput{Kind: TaskVideoMeta, VideoID: "v1"}, a, nil, []string{"видео v1", "content_video_put"}, nil},
		{"video meta without video", TaskInput{Kind: TaskVideoMeta}, a, ErrNoVideo, nil, nil},
		{"sync local", TaskInput{Kind: TaskSyncLocal}, Article{ID: "x", Local: map[string]string{"en": "/p/a.en.md", "ru": "/p/a.ru.md"}}, nil,
			[]string{"есть только в файлах", `1. Русская версия: прочитай файл /p/a.ru.md`, `lang "en"`, "~/projects", "content_done (task_id T1)"}, nil},
		{"sync local without files", TaskInput{Kind: TaskSyncLocal}, a, ErrNoLocal, nil, nil},
		{"unknown", TaskInput{Kind: "publish"}, a, ErrUnknownKind, nil, nil},
	}
	for _, c := range cases {
		lines, ids, err := BuildTask(c.art, "T1", c.in)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%s: err %v, want %v", c.name, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		text := strings.Join(lines, "\n")
		if !strings.Contains(text, "Номер статьи в aemarket") || !strings.Contains(text, "content_get") {
			t.Errorf("%s: no header in\n%s", c.name, text)
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q not in\n%s", c.name, w, text)
			}
		}
		if !slices.Equal(ids, c.wantIDs) {
			t.Errorf("%s: ids %v, want %v", c.name, ids, c.wantIDs)
		}
	}
	lines, _, _ := BuildTask(a, "T1", TaskInput{Kind: TaskDraft})
	if !strings.Contains(strings.Join(lines, "\n"), "локальная копия: ~/projects/dream100/a/article.ru.md") {
		t.Error("the header names the local copy")
	}
}

func findingCodes(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Code)
	}
	return out
}

func find(fs []Finding, code, text string) *Finding {
	for i := range fs {
		if fs[i].Code == code && (text == "" || strings.EqualFold(fs[i].Text, text)) {
			return &fs[i]
		}
	}
	return nil
}

func TestCheckImages(t *testing.T) {
	text := "Title\n\n![](img/01.jpg)\n![ok](img/02.png)\n![remote](https://x/a.png)\n"
	fs := Readiness("ru", text, map[string]Image{"img/02.png": {}})
	if f := find(fs, "imageNoAlt", "img/01.jpg"); f == nil || f.Line != 3 {
		t.Errorf("imageNoAlt: %+v", fs)
	}
	if find(fs, "imageMissing", "img/01.jpg") == nil || find(fs, "imageMissing", "img/02.png") != nil || find(fs, "imageMissing", "https://x/a.png") != nil {
		t.Errorf("imageMissing: %v", findingCodes(fs))
	}
	if f := find(fs, "imageType", "img/01.jpg"); f == nil || f.Destinations[0] != "habr" {
		t.Errorf("Habr takes PNG and GIF: %+v", fs)
	}
	on := Readiness(LangOpenNet, "Title\nИсточник: x\n\n![a](img/02.png)\n", map[string]Image{"img/02.png": {}})
	if find(on, "imageNotTaken", "") == nil {
		t.Errorf("OpenNet takes no pictures: %v", findingCodes(on))
	}
}

func TestCheckTitleAndHeadings(t *testing.T) {
	long := "# " + strings.Repeat("д", 121) + "\n\n# A\n## B\n### C\n"
	fs := Readiness("ru", long, nil)
	if f := find(fs, "titleTooLong", ""); f == nil || f.Line != 1 || !strings.Contains(f.Message, "121") {
		t.Errorf("titleTooLong: %+v", fs)
	}
	if f := find(fs, "headingLevels", ""); f == nil || f.Line != 5 {
		t.Errorf("Habr takes two levels: %+v", fs)
	}
	en := Readiness("en", "# Title\n\n# Section\n\n#### Deep [link](x)\n\n## Further reading\n\n{{< note >}}\n\nok 🚀\n", nil)
	h1 := find(en, "headingH1", "")
	if h1 == nil || h1.Line != 3 || len(h1.Destinations) != 3 {
		t.Errorf("an H1 in the body is one finding for the three blogs: %+v", h1)
	}
	if find(en, "headingTooDeep", "") == nil || find(en, "headingLink", "") == nil || find(en, "furtherReading", "") == nil || find(en, "callout", "") == nil {
		t.Errorf("k8s checks: %v", findingCodes(en))
	}
	if f := find(en, "emoji", ""); f == nil || f.Destinations[0] != "cozystack_blog" {
		t.Errorf("emoji: %+v", en)
	}
	if find(en, "word", "") != nil || find(en, "shortSentence", "") != nil {
		t.Error("the Russian word checks run on Russian texts only")
	}
	on := Readiness(LangOpenNet, strings.Repeat("x", 151)+"\n\n## Sub\n", nil)
	if find(on, "titleTooLong", "") == nil || find(on, "headingMarkup", "") == nil {
		t.Errorf("OpenNet: %v", findingCodes(on))
	}
}

func TestCheckWords(t *testing.T) {
	text := "Заголовок статьи\n\n" +
		"Платформа молча принимает запрос и отдаёт его дальше по цепочке без задержек.\n" +
		"Сравнили k3s против Talos на одинаковых машинах в одной стойке.\n" +
		"Умеренный рост нагрузки не мешает серверу API работать в любом режиме.\n" +
		"Код `молча` и [ссылка](https://x/молча) не считаются словами текста статьи.\n" +
		"Наш планировщик и плоскость управления живут на трёх узлах этого кластера.\n" +
		"Короткая фраза тут.\n" +
		"```\nмолча в коде\n```\n"
	fs := Readiness("ru", text, nil)
	for _, w := range []string{"молча", "против", "серверу API", "планировщик", "плоскость управления"} {
		if find(fs, "word", w) == nil {
			t.Errorf("%q not flagged: %+v", w, fs)
		}
	}
	n := 0
	for _, f := range fs {
		if f.Code == "word" && strings.EqualFold(f.Text, "молча") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("«молча» flagged %d times; inline code, link targets and code blocks are not prose", n)
	}
	if find(fs, "word", "Умеренный") != nil {
		t.Error("«умеренный» is not «умер»")
	}
	if f := find(fs, "shortSentence", "Короткая фраза тут."); f == nil || f.Level != LevelNote {
		t.Errorf("short sentence: %+v", fs)
	}
	if find(fs, "shortSentence", "Заголовок статьи") != nil {
		t.Error("the title line is not a sentence")
	}
	for i := 1; i < len(fs); i++ {
		if fs[i].Line < fs[i-1].Line {
			t.Fatal("findings come in the order of the text")
		}
	}
}

func TestParseBacklog(t *testing.T) {
	text := "# Роадмап: X\n\nintro\n\n## Дальше\n\n- [ ] step\n\n## Статьи\n\n### Серия\n- [ ] «Первая» — черновик — ~/projects/x/a/article.ru.md\n- [x] 2026-12-01 — «Вторая» — опубликована\n\n## Сделано\n- [x] done\n"
	items := ParseBacklog(text)
	if len(items) != 4 {
		t.Fatalf("items: %+v", items)
	}
	a := items[1]
	if a.Kind != "articles" || a.Section != "Статьи · Серия" || a.Done || a.ID != BacklogItemID("«Первая» — черновик — ~/projects/x/a/article.ru.md") {
		t.Errorf("article item: %+v", a)
	}
	if b := items[2]; !b.Done || b.Date != "2026-12-01" || b.Text != "«Вторая» — опубликована" {
		t.Errorf("dated item: %+v", b)
	}
	if items[0].Kind != "next" || items[3].Kind != "done" {
		t.Error("section kinds")
	}
	if ItemTitle(a.Text) != "Первая" || ItemTitle("Plain — rest") != "Plain" {
		t.Error("ItemTitle")
	}
	if len(DashboardID("x")) != 16 || len(BacklogItemID("x")) != 12 {
		t.Error("id lengths")
	}
}

func TestPathCandidates(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"«A» — черновик — ~/projects/x/a/article.ru.md", []string{"~/projects/x/a/article.ru.md"}},
		{"файл ~/projects/x/a.{en,ru}.md, готова", []string{"~/projects/x/a.ru.md", "~/projects/x/a.en.md"}},
		{"«B» — articles/b/ (черновик)", []string{"articles/b/"}},
		{"материалы ~/projects/x/notes/ — текста нет", nil},
		{"see https://example.com/a/b.md and README.md", []string{"README.md"}},
		{"plain words only", nil},
	}
	for _, c := range cases {
		if got := PathCandidates(c.in); !slices.Equal(got, c.want) {
			t.Errorf("PathCandidates(%q) = %v, want %v", c.in, got, c.want)
		}
	}
	if !slices.Equal(ExpandBraces("a.{en,ru}.md"), []string{"a.ru.md", "a.en.md"}) || !slices.Equal(ExpandBraces("x"), []string{"x"}) {
		t.Error("ExpandBraces")
	}
}

func TestHints(t *testing.T) {
	cases := map[string]string{
		"«A» — идея":                  "planned",
		"«A» — черновика нет":         "planned",
		"«A» — готова к публикации":   "ready",
		"«A» — на вычитке":            "ready",
		"«A» — пишется, часть 2":      "work",
		"«A» — черновик в папке":      "work",
		"«A» — готовность неизвестна": "planned",
	}
	for in, want := range cases {
		if got := ArticleHint(in, "articles"); got != want {
			t.Errorf("ArticleHint(%q) = %s, want %s", in, got, want)
		}
	}
	if ArticleHint("Статья про A", "next") != "work" || ArticleHint("Статья про A — идея", "next") != "planned" {
		t.Error("a step of Дальше is work in progress")
	}
	if !NoTextYet("текста пока нет") || NoTextYet("текст есть") {
		t.Error("NoTextYet")
	}
	if !IsRussian("Это русский текст with words") || IsRussian("English text only") || IsRussian("123") {
		t.Error("IsRussian")
	}
}

func TestDestinations(t *testing.T) {
	ids := func(ds []ArticleDestination) []string {
		var out []string
		for _, d := range ds {
			out = append(out, d.ID)
		}
		return out
	}
	if got := ids(DestinationsFor("ru")); !slices.Equal(got, []string{"habr", "reddit"}) {
		t.Errorf("ru: %v", got)
	}
	if got := ids(DestinationsFor(LangOpenNet)); !slices.Equal(got, []string{"opennet"}) {
		t.Errorf("opennet: %v", got)
	}
	if DestinationLabel("k8s_blog") != "Kubernetes blog" || DestinationLabel("zzz") != "zzz" || DashboardSite("aenix") != "aenix_blog" || DashboardSite("habr") != "habr" {
		t.Error("labels")
	}
}
