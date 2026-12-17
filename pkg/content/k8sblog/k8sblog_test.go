package k8sblog

import (
	"strings"
	"testing"
	"time"
)

const goodBody = `# Running stateful workloads with fewer surprises

Stateful applications on Kubernetes fail in ways that are easy to miss in testing. This post walks through three problems I met while running databases in production clusters, and shows how I fixed each of them with standard Kubernetes features.

## Why volume binding matters

The [StorageClass](https://kubernetes.io/docs/concepts/storage/storage-classes/) decides when a volume is bound.
With ` + "`WaitForFirstConsumer`" + `, the scheduler picks the node first.

![Pods and volumes across zones](img/zones.png "Volumes follow the pods")

` + "```shell" + `
kubectl get storageclass
` + "```" + `

## Draining nodes safely

A [PodDisruptionBudget](/docs/concepts/workloads/pods/disruptions/) keeps a quorum during a drain.
The upstream [etcd guide](https://etcd.io/docs/v3.5/op-guide/) and the [Prometheus docs](https://prometheus.io/docs/) explain the quorum maths.
`

func goodInput() Input {
	return Input{
		Blog:    BlogMain,
		Title:   "Running stateful workloads with fewer surprises",
		Lang:    "en",
		Body:    goodBody,
		Authors: []Author{{Name: "Timur Tukaev", GitHub: "tym83", Affiliation: "Ænix"}},
		Images:  []Image{{Name: "img/zones.png", Alt: "unused", ContentType: "image/png", Size: 80 * 1024, Width: 1280}},
		Year:    2026,
	}
}

func codes(fs []Finding, level Level) map[string]bool {
	out := map[string]bool{}
	for _, f := range fs {
		if level == "" || f.Level == level {
			out[f.Code] = true
		}
	}
	return out
}

func TestBuildGoodArticle(t *testing.T) {
	in := goodInput()
	b := Build(in)
	if b.Slug != "running-stateful-workloads-fewer-surprises" {
		t.Fatalf("slug %q", b.Slug)
	}
	if b.IndexPath != "content/en/blog/_posts/2026/running-stateful-workloads-fewer-surprises/index.md" {
		t.Fatalf("path %q", b.IndexPath)
	}
	wantFM := `layout: blog
title: "Running Stateful Workloads with Fewer Surprises"
draft: true
slug: running-stateful-workloads-fewer-surprises
author: >
  [Timur Tukaev](https://github.com/tym83) (Ænix)
`
	if b.FrontMatter != wantFM {
		t.Fatalf("front matter:\n%s", b.FrontMatter)
	}
	if len(b.Files) != 2 || b.Files[1].Path != "content/en/blog/_posts/2026/running-stateful-workloads-fewer-surprises/zones.png" || b.Files[1].Source != "img/zones.png" {
		t.Fatalf("files %+v", b.Files)
	}
	for _, want := range []string{
		`{{< figure src="zones.png" alt="Pods and volumes across zones" caption="Volumes follow the pods" >}}`,
		"[StorageClass](/docs/concepts/storage/storage-classes/)",
		"\n\n\n## Draining nodes safely",
		"Stateful applications on Kubernetes fail in ways that are easy to miss in testing.\nThis post walks",
	} {
		if !strings.Contains(b.Body, want) {
			t.Fatalf("body lacks %q:\n%s", want, b.Body)
		}
	}
	in.Body += "\n[![Linked](img/zones.png)](https://kubernetes.io/docs/home/)\n"
	if lb := Build(in); !strings.Contains(lb.Body, `{{< figure src="zones.png" alt="Linked" caption="" link="/docs/home/" >}}`) && !strings.Contains(lb.Body, `{{< figure src="zones.png" alt="Linked" link="/docs/home/" >}}`) {
		t.Fatalf("linked image:\n%s", lb.Body)
	}
	in = goodInput()
	if strings.Contains(b.Body, "# Running") || strings.HasPrefix(b.Body, "\n") {
		t.Fatalf("title heading kept:\n%s", b.Body)
	}
	fs := Check(in, b)
	if Blocking(fs) {
		t.Fatalf("good article blocked: %+v", fs)
	}
	if w := codes(fs, LevelWarning); len(w) != 0 {
		t.Fatalf("good article warned: %+v", fs)
	}
	info := codes(fs, LevelInfo)
	if !info["title_cased"] || !info["title_heading_dropped"] || !info["links_relative"] {
		t.Fatalf("info: %+v", fs)
	}
	if !strings.HasPrefix(b.Index(), "---\nlayout: blog\n") || !strings.Contains(b.Index(), "---\n\nStateful") {
		t.Fatalf("index:\n%s", b.Index())
	}
}

func TestBuildWithoutImagesIsSingleFile(t *testing.T) {
	in := goodInput()
	in.Body = strings.Replace(in.Body, "![Pods and volumes across zones](img/zones.png \"Volumes follow the pods\")", "", 1)
	in.Slug = "stateful-surprises"
	b := Build(in)
	if b.IndexPath != "content/en/blog/_posts/2026/stateful-surprises.md" || len(b.Files) != 1 {
		t.Fatalf("%q %+v", b.IndexPath, b.Files)
	}
	in.Blog = BlogContributor
	if b := Build(in); b.IndexPath != "content/en/blog/2026/stateful-surprises.md" {
		t.Fatalf("contributor path %q", b.IndexPath)
	}
}

func TestBuildMirrorAndRelease(t *testing.T) {
	in := goodInput()
	in.CanonicalURL = "https://www.kubernetes.dev/blog/2026/06/26/x/"
	b := Build(in)
	if !strings.Contains(b.FrontMatter, "draft: true\ncanonicalUrl: https://www.kubernetes.dev/blog/2026/06/26/x/\nslug:") {
		t.Fatalf("mirror front matter:\n%s", b.FrontMatter)
	}
	if fs := Check(in, b); Blocking(fs) {
		t.Fatalf("allowed mirror blocked: %+v", fs)
	}
	in = goodInput()
	in.ReleaseMinor = 39
	b = Build(in)
	if b.Title != "Kubernetes v1.39: Running Stateful Workloads with Fewer Surprises" || !strings.HasPrefix(b.Slug, "kubernetes-v1-39-") {
		t.Fatalf("release %q %q", b.Title, b.Slug)
	}
	if fs := Check(in, b); Blocking(fs) {
		t.Fatalf("release blocked: %+v", fs)
	}
}

func TestAuthorsFrontMatter(t *testing.T) {
	fm := FrontMatter("T", "t", []Author{{Name: "A B", GitHub: "ab", Affiliation: "X"}, {Name: "C", Affiliation: "LFX Mentorship 2026 Term 2"}}, "")
	if !strings.HasSuffix(fm, "author: >\n  [A B](https://github.com/ab) (X),\n  C (LFX Mentorship 2026 Term 2)\n") {
		t.Fatalf("%s", fm)
	}
	if got := yamlQuote(`Say "hi" \ bye`); got != `"Say \"hi\" \\ bye"` {
		t.Fatal(got)
	}
}

// TestChecks mutates the good article and expects one finding per rule.
func TestChecks(t *testing.T) {
	cases := []struct {
		name  string
		mod   func(*Input)
		code  string
		level Level
	}{
		{"unknown blog", func(in *Input) { in.Blog = "x" }, "blog_unknown", LevelError},
		{"contributor topic on main", func(in *Input) {
			in.Title = "Meet the team: SIG Storage"
			in.Body = strings.ReplaceAll(strings.ReplaceAll(in.Body, "```shell", ""), "```", "")
		}, "blog_contributor_topic", LevelWarning},
		{"tutorial on contributor blog", func(in *Input) { in.Blog = BlogContributor; in.Title = "How to run databases" }, "blog_tutorial_on_contributor", LevelError},
		{"published on habr", func(in *Input) { in.Publications = []Publication{{Destination: "habr", URL: "https://habr.com/x"}} }, "published_elsewhere", LevelError},
		{"full text on linkedin", func(in *Input) {
			in.Publications = []Publication{{Destination: "linkedin_profile", Text: in.Body}}
		}, "published_elsewhere", LevelError},
		{"post of unknown text", func(in *Input) { in.Publications = []Publication{{Destination: "x"}} }, "published_unknown", LevelWarning},
		{"Russian version", func(in *Input) { in.Lang = "ru" }, "not_english", LevelError},
		{"Cyrillic text", func(in *Input) {
			in.Lang = ""
			in.Body += "\nЭто длинный абзац на русском языке, который не должен попасть в блог Kubernetes, потому что блог принимает только английский текст и ничего больше.\n"
		}, "not_english", LevelError},
		{"German text", func(in *Input) {
			in.Body = "## Einleitung\n\nDieser Beitrag zeigt, wie man Datenbanken im Cluster betreibt. Wir sehen uns drei Probleme an, die im Betrieb auftreten, und wie man sie mit Bordmitteln behebt. Jedes Problem hat eine eigene Ursache und eine eigene Lösung, die man leicht übersieht, wenn man nur im Testsystem arbeitet und nie einen echten Ausfall erlebt hat.\n\nSiehe [Dokumentation](/docs/home/).\n"
			in.Images = nil
		}, "not_english", LevelError},
		{"product mention", func(in *Input) {
			in.Products = []string{"Cozystack"}
			in.Body += "\nI run this on Cozystack.\n"
		}, "product_mention", LevelWarning},
		{"no disclosure", func(in *Input) {
			in.Products = []string{"Cozystack"}
			in.Body += "\nI run this on Cozystack.\n"
		}, "no_disclosure", LevelWarning},
		{"call to action", func(in *Input) { in.Body += "\nContact sales to get started.\n" }, "call_to_action", LevelWarning},
		{"links to one company", func(in *Input) {
			in.Body = strings.NewReplacer("https://etcd.io/docs/v3.5/op-guide/", "https://aenix.io/a", "https://prometheus.io/docs/", "https://blog.aenix.io/b").Replace(in.Body) + "\nSee [more](https://aenix.io/c).\n"
		}, "links_one_company", LevelError},
		{"no docs link", func(in *Input) {
			in.Body = strings.NewReplacer("https://kubernetes.io/docs/concepts/storage/storage-classes/", "https://example.org/sc", "/docs/concepts/workloads/pods/disruptions/", "https://example.net/pdb").Replace(in.Body)
		}, "no_docs_link", LevelWarning},
		{"single cloud", func(in *Input) {
			in.Body += "\nOn AWS, EKS uses EBS. AWS bills per hour. EKS nodes run in AWS regions.\n"
		}, "single_cloud", LevelWarning},
		{"h1 in body", func(in *Input) { in.Body += "\n# Another title\n" }, "heading_h1", LevelError},
		{"first heading ###", func(in *Input) {
			in.Body = strings.Replace(in.Body, "## Why volume", "### Why volume", 1)
		}, "heading_first_level", LevelError},
		{"h5", func(in *Input) { in.Body += "\n##### Deep\n" }, "heading_deep", LevelError},
		{"h4", func(in *Input) { in.Body += "\n#### Deeper detail\n" }, "heading_h4", LevelWarning},
		{"heading link", func(in *Input) { in.Body += "\n## About [PDB](/docs/x/)\n" }, "heading_link", LevelError},
		{"heading title case", func(in *Input) { in.Body += "\n## Draining Nodes Without Downtime\n" }, "heading_case", LevelWarning},
		{"bold heading", func(in *Input) { in.Body += "\n**Results**\n" }, "bold_heading", LevelWarning},
		{"author line", func(in *Input) { in.Body = "**Author:** Timur (Ænix)\n\n" + in.Body }, "author_in_body", LevelError},
		{"note shortcode", func(in *Input) { in.Body += "\n{{< note >}}\nCareful.\n{{< /note >}}\n" }, "callout", LevelWarning},
		{"github callout", func(in *Input) { in.Body += "\n> [!WARNING]\n> Careful.\n" }, "callout", LevelWarning},
		{"further reading", func(in *Input) { in.Body += "\n## Further reading\n\n- [x](/docs/y/)\n" }, "further_reading", LevelWarning},
		{"fence without language", func(in *Input) { in.Body += "\n```\nls\n```\n" }, "code_no_lang", LevelError},
		{"prompt in shell", func(in *Input) { in.Body += "\n```bash\n$ kubectl get pods\n```\n" }, "shell_prompt", LevelError},
		{"mermaid", func(in *Input) { in.Body += "\n```mermaid\ngraph TD; A-->B\n```\n" }, "mermaid", LevelError},
		{"html anchor", func(in *Input) { in.Body += "\nSee <a href=\"/docs/x/\">this</a>.\n" }, "html_link", LevelError},
		{"target blank", func(in *Input) { in.Body += "\n<span target=\"_blank\">x</span>\n" }, "link_target", LevelError},
		{"link split over lines", func(in *Input) { in.Body += "\nRead [the long\nguide](/docs/x/) now.\n" }, "link_split", LevelError},
		{"shortcode split", func(in *Input) { in.Body += "\n{{< figure src=\"zones.png\"\nalt=\"x\" >}}\n" }, "shortcode_split", LevelError},
		{"unwrappable long line", func(in *Input) {
			in.Body += "\nThisisaverylonglinewithoutanysentenceendorcommathatcannotbewrappedbythebuilderatallbecauseithasnobreakpointswhatsoever\n"
		}, "long_lines", LevelWarning},
		{"we with one author", func(in *Input) { in.Body += "\nWe fixed it in our clusters.\n" }, "we_single_author", LevelWarning},
		{"bad slug", func(in *Input) { in.Slug = "Bad_Slug" }, "slug_invalid", LevelError},
		{"release slug", func(in *Input) { in.ReleaseMinor = 39; in.Slug = "x"; in.Title = "Kubernetes v1.38: X" }, "release_title", LevelError},
		{"no author", func(in *Input) { in.Authors = nil }, "no_author", LevelError},
		{"no affiliation", func(in *Input) { in.Authors[0].Affiliation = "" }, "author_affiliation", LevelError},
		{"bad login", func(in *Input) { in.Authors[0].GitHub = "-bad login" }, "author_github", LevelError},
		{"no login", func(in *Input) { in.Authors[0].GitHub = "" }, "author_no_github", LevelInfo},
		{"canonical not https", func(in *Input) { in.CanonicalURL = "http://example.com/x" }, "canonical_invalid", LevelError},
		{"canonical company blog", func(in *Input) { in.CanonicalURL = "https://aenix.io/blog/x" }, "canonical_third_party", LevelWarning},
		{"markdown image left", func(in *Input) { in.Body += "\n![x][ref]\n\n[ref]: img/zones.png\n" }, "image_markdown", LevelWarning},
		{"image without alt", func(in *Input) {
			in.Body = strings.Replace(in.Body, "![Pods and volumes across zones]", "![]", 1)
			in.Images[0].Alt = ""
		}, "image_alt", LevelError},
		{"remote image", func(in *Input) { in.Body += "\n![x](https://example.com/a.png)\n" }, "image_remote", LevelError},
		{"missing image", func(in *Input) { in.Body += "\n![x](img/nope.png)\n" }, "image_missing", LevelError},
		{"figure number", func(in *Input) {
			in.Body = strings.Replace(in.Body, "Volumes follow the pods", "Figure 1: volumes", 1)
		}, "figure_number", LevelError},
		{"raster diagram", func(in *Input) { in.Images[0].Diagram = true }, "raster_diagram", LevelWarning},
		{"large image", func(in *Input) { in.Images[0].Width = 3000 }, "image_large", LevelWarning},
		{"embargo", func(in *Input) { in.Embargoed = true }, "embargoed", LevelError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := goodInput()
			in.Authors = append([]Author(nil), in.Authors...)
			in.Images = append([]Image(nil), in.Images...)
			c.mod(&in)
			fs := Check(in, Build(in))
			if !codes(fs, c.level)[c.code] {
				t.Fatalf("want %s %s, got %+v", c.level, c.code, fs)
			}
		})
	}
}

func TestCheckBundleCatchesHandEdits(t *testing.T) {
	b := Build(goodInput())
	b.FrontMatter = strings.Replace(b.FrontMatter, "draft: true\n", "draft: true\ndate: 2026-12-01\nevergreen: true\n", 1)
	got := codes(CheckBundle(b), LevelError)
	if !got["front_matter_field"] {
		t.Fatalf("%v", got)
	}
	b = Build(goodInput())
	b.FrontMatter = strings.Replace(b.FrontMatter, `"Running Stateful Workloads with Fewer Surprises"`, `"running stateful workloads"`, 1)
	b.IndexPath = "content/en/blog/_posts/2026/2026-12-01-x.md"
	got = codes(CheckBundle(b), LevelError)
	if !got["title_case"] || !got["path"] {
		t.Fatalf("%v", got)
	}
	b.FrontMatter = "layout: [\n"
	if !codes(CheckBundle(b), LevelError)["front_matter_yaml"] {
		t.Fatal("bad yaml passes")
	}
}

func TestTitleCaseAndSlug(t *testing.T) {
	for in, want := range map[string]string{
		"running stateful workloads with fewer surprises": "Running Stateful Workloads with Fewer Surprises",
		"kubectl tips for the impatient":                  "kubectl Tips for the Impatient",
		"what's new in eBPF: a look at the kernel":        "What's New in eBPF: A Look at the Kernel",
		"multi-cluster networking in `v1.39`":             "Multi-Cluster Networking in `v1.39`",
		"Gateway API vs. ingress":                         "Gateway API vs. Ingress",
		"where to go from":                                "Where to Go From",
	} {
		if got := TitleCase(in); got != want {
			t.Errorf("TitleCase(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Running Stateful Workloads with Fewer Surprises": "running-stateful-workloads-fewer-surprises",
		"The C++ & Go story, 2026!":                       "the-c-plus-plus-go-story-2026",
		"What’s new":                                      "whats-new",
	} {
		if got := Slugify(in); got != want || !SlugPattern.MatchString(got) {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWrapProse(t *testing.T) {
	long := "- First sentence of the item that is long enough to matter here. Second sentence links [a page. With dot](/docs/x/) and ends, e.g. here. Third."
	got := wrapProse(long)
	if len(got) != 3 || !strings.HasPrefix(got[1], "  Second sentence links [a page. With dot](/docs/x/) and ends, e.g. here.") || got[2] != "  Third." {
		t.Fatalf("%q", got)
	}
	if got := wrapProse("short"); len(got) != 1 {
		t.Fatal(got)
	}
	comma := strings.Repeat("word ", 12) + "and then, " + strings.Repeat("more ", 12) + "and again, " + strings.Repeat("tail ", 8)
	if got := wrapProse(comma); len(got) < 2 {
		t.Fatalf("comma split: %q", got)
	}
	if got := wrapProse("    " + strings.Repeat("code ", 30)); len(got) != 1 {
		t.Fatal("indented line wrapped")
	}
}

func TestCommitMessage(t *testing.T) {
	good := "Add blog post on stateful workloads\n\nThe post explains volume binding and drains.\n\nCo-authored-by: Andrei Kvapil <kvapss@gmail.com>\nSigned-off-by: Timur Tukaev <t@example.com>"
	if fs := CheckCommitMessage(good); len(fs) != 0 {
		t.Fatalf("good message: %+v", fs)
	}
	cases := map[string]string{
		"":                                       "commit_empty",
		"add blog post on x":                     "commit_capital",
		"Add blog post on x.":                    "commit_period",
		"Add blog post":                          "commit_vague",
		"Initial commit":                         "commit_vague",
		strings.Repeat("Add very long ", 6):      "commit_subject_long",
		"Add blog post on x\nbody":               "commit_blank",
		"Add blog post on x for #123":            "commit_reference",
		"Add blog post on x\n\ncc @kvaps":        "commit_reference",
		"Add blog post on x\n\nAssisted-by: LLM": "commit_ai_trailer",
		"Add blog post on x\n\nCo-authored-by: Claude <noreply@anthropic.com>": "commit_ai_trailer",
		"Add blog post on x\n\nCo-developed-by: Someone":                       "commit_ai_trailer",
		"Added blog post on x": "commit_imperative",
		"Adds blog post on x":  "commit_imperative",
	}
	for msg, code := range cases {
		if !codes(CheckCommitMessage(msg), "")[code] {
			t.Errorf("%q: want %s, got %+v", msg, code, CheckCommitMessage(msg))
		}
	}
	if fs := CheckCommitMessage("Focus blog post on x"); len(fs) != 0 {
		t.Fatalf("Focus is imperative: %+v", fs)
	}
	long := CheckCommitMessage("Add blog post on stateful workloads in clusters ok")
	if len(long) != 0 {
		t.Fatalf("50 chars is fine: %+v", long)
	}
	if fs := CheckCommitMessage("Add blog post on stateful workloads in the clusters"); fs[0].Level != LevelWarning {
		t.Fatalf("51 chars warns: %+v", fs)
	}
}

func TestIdentity(t *testing.T) {
	if fs := CheckIdentity(Identity{Name: "Timur", Email: "t@example.com"}, "T@example.com"); len(fs) != 0 {
		t.Fatal(fs)
	}
	got := codes(CheckIdentity(Identity{Email: "nope"}, ""), LevelError)
	if !got["identity_name"] || !got["identity_email"] {
		t.Fatal(got)
	}
	if !codes(CheckIdentity(Identity{Name: "T", Email: "a@b.c"}, "x@y.z"), LevelError)["identity_cla"] {
		t.Fatal("cla mismatch passes")
	}
}

func TestPRTextAndPitch(t *testing.T) {
	in := goodInput()
	in.PitchURL = "https://kubernetes.slack.com/archives/CJDHVD54J/p1"
	b := Build(in)
	title := PRTitle(b)
	if title != "Add blog post on Running Stateful Workloads" || runeLen(title) > PRTitleMax {
		t.Fatalf("title %q", title)
	}
	body := PRBody(in, b)
	if fs := CheckPR(title, body); len(fs) != 0 {
		t.Fatalf("generated PR fails: %+v\n%s", fs, body)
	}
	for _, want := range []string{"### Description", "### Issue", in.PitchURL, "Stateful applications on Kubernetes fail", "generative AI"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Assisted-by") {
		t.Fatal("trailer in PR body")
	}
	got := codes(CheckPR(strings.Repeat("x", 51), "### Description\nhello"), LevelError)
	for _, c := range []string{"pr_title", "pr_issue", "pr_draft", "pr_original", "pr_ai_disclosure"} {
		if !got[c] {
			t.Errorf("missing %s: %v", c, got)
		}
	}
	p := Pitch(in, b)
	if !strings.HasPrefix(p, "Hi #sig-docs-blog team!") || !strings.Contains(p, b.Title) || !strings.Contains(p, "published anywhere else") {
		t.Fatalf("pitch:\n%s", p)
	}
	in.Blog = BlogContributor
	in.DraftURL = "https://hackmd.io/x"
	if p := Pitch(in, Build(in)); !strings.HasPrefix(p, "Hi #sig-contribex-comms team!") || !strings.Contains(p, "https://hackmd.io/x") {
		t.Fatalf("contributor pitch:\n%s", p)
	}
	if n := len(Checklist(BlogMain)); n != 7 {
		t.Fatal(n)
	}
}

func TestSchedule(t *testing.T) {
	b := Build(goodInput())
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	mon := time.Date(2027, 1, 11, 9, 30, 0, 0, Pacific)
	r := Schedule(ScheduleInput{Index: b.Index(), Date: mon, Now: now})
	if len(r.Findings) != 0 || !strings.Contains(r.Index, "\ndate: 2027-01-11T09:30:00-08:00\nslug:") || strings.Contains(r.Index, "draft:") {
		t.Fatalf("%+v\n%s", r.Findings, r.Index)
	}
	if d, ok := PostDate(r.Index); !ok || !d.Equal(mon) {
		t.Fatalf("PostDate %v %v", d, ok)
	}
	if !strings.HasSuffix(r.Index, b.Body) {
		t.Fatal("body changed")
	}
	cases := []struct {
		in   ScheduleInput
		code string
	}{
		{ScheduleInput{Index: b.Index(), Date: mon.AddDate(0, 0, -2), Now: now}, "schedule_weekend"},
		{ScheduleInput{Index: b.Index(), Date: time.Date(2026, 12, 1, 9, 0, 0, 0, Pacific), Now: now}, "schedule_past"},
		{ScheduleInput{Index: b.Index(), Date: mon, Now: now, Taken: []time.Time{mon.Add(3 * time.Hour)}}, "schedule_taken"},
		{ScheduleInput{Index: b.Index(), Date: mon, Now: now, OriginalDate: mon.Add(-13 * time.Hour)}, "schedule_mirror_date"},
		{ScheduleInput{Index: r.Index, Date: mon, Now: now}, "schedule_has_date"},
		{ScheduleInput{Index: "no front matter", Date: mon, Now: now}, "schedule_no_front_matter"},
		{ScheduleInput{Index: b.Index()}, "schedule_no_date"},
	}
	for _, c := range cases {
		if !codes(Schedule(c.in).Findings, LevelError)[c.code] {
			t.Errorf("want %s: %+v", c.code, Schedule(c.in).Findings)
		}
	}
	if fs := Schedule(ScheduleInput{Index: b.Index(), Date: mon, Now: now, OriginalDate: mon.Add(-2 * time.Hour)}).Findings; len(fs) != 0 {
		t.Fatalf("mirror two hours later: %+v", fs)
	}
	if got := ScheduleTitle(b.Title); got != "Schedule Running Stateful Workloads blog post" {
		t.Fatal(got)
	}
	if body := ScheduleBody(b.Title, r.Date, "kubernetes/website#1"); !strings.Contains(body, "generative AI") || !strings.Contains(body, r.Date) {
		t.Fatal(body)
	}
	if u := CanonicalURL(BlogMain, b.Slug, mon); u != "https://kubernetes.io/blog/2027/01/11/running-stateful-workloads-fewer-surprises/" {
		t.Fatal(u)
	}
}

func TestHoldUntilK8s(t *testing.T) {
	article := goodBody
	vs := []HoldVariant{
		{ID: "k8s", Destination: "k8s_blog", Text: article},
		{ID: "habr", Destination: "habr"},
		{ID: "devto", Destination: "devto", Text: article},
		{ID: "li-full", Destination: "linkedin_profile", Text: article},
		{ID: "li-link", Destination: "linkedin_profile", Text: "I wrote about stateful workloads on Kubernetes: three problems and their fixes. Link in the first comment."},
		{ID: "x-empty", Destination: "x"},
	}
	want := map[string]bool{"k8s": false, "habr": true, "devto": true, "li-full": true, "li-link": false, "x-empty": false}
	for _, d := range HoldUntilK8s(Hold{Pending: true}, article, vs) {
		if d.Blocked != want[d.VariantID] {
			t.Errorf("%s blocked=%v", d.VariantID, d.Blocked)
		}
		if d.Blocked && (d.Finding == nil || !strings.Contains(d.Finding.Message, HoldMessage) || d.Finding.Level != LevelError) {
			t.Errorf("%s finding %+v", d.VariantID, d.Finding)
		}
		if d.CanonicalURL != "" {
			t.Errorf("canonical while pending: %+v", d)
		}
	}
	url := "https://kubernetes.io/blog/2027/01/11/x/"
	for _, d := range HoldUntilK8s(Hold{Pending: true, PublishedURL: url}, article, vs) {
		if d.Blocked {
			t.Errorf("%s blocked after publication", d.VariantID)
		}
		if (d.VariantID == "k8s") != (d.CanonicalURL == "") {
			t.Errorf("%s canonical %q", d.VariantID, d.CanonicalURL)
		}
	}
	for _, d := range HoldUntilK8s(Hold{}, article, vs) {
		if d.Blocked || d.CanonicalURL != "" {
			t.Errorf("no hold: %+v", d)
		}
	}
	if (Hold{Pending: true}).Active() != true || (Hold{Pending: true, PublishedURL: url}).Active() {
		t.Fatal("Active")
	}
}

func TestPreviewAndMeasure(t *testing.T) {
	in := goodInput()
	sub := Submission{CommitMessage: "Add blog post on stateful workloads", Author: Identity{Name: "Timur Tukaev", Email: "t@example.com"}}
	p := NewPreview(in, sub)
	if p.Blocked || p.Branch != "blog-running-stateful-workloads-fewer-surprises" || len(p.Tree) != 2 || p.PRTitle == "" || p.Pitch == "" || p.PitchChannel != "#sig-docs-blog" || len(p.Checklist) != 7 {
		t.Fatalf("%+v", p)
	}
	p = NewPreview(in, Submission{})
	if !p.Blocked || !codes(p.CommitFindings, LevelError)["commit_empty"] {
		t.Fatalf("empty commit message must block: %+v", p.CommitFindings)
	}
	// A 1x1 PNG.
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")
	img := MeasureImage(Image{Name: "a.png"}, png)
	if img.Width != 1 || img.Height != 1 || img.ContentType != "image/png" || img.Size != int64(len(png)) {
		t.Fatalf("%+v", img)
	}
	if svg := MeasureImage(Image{Name: "d.svg"}, []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")); svg.ContentType != "image/svg+xml" {
		t.Fatal(svg.ContentType)
	}
}

func TestTextKind(t *testing.T) {
	if TextKind("medium", "", goodBody) != TextFull || TextKind("x", "", goodBody) != TextUnknown {
		t.Fatal("destinations")
	}
	quote := "New post: \"Stateful applications on Kubernetes fail in ways that are easy to miss in testing.\" https://kubernetes.io/blog/x"
	if TextKind("x", quote, goodBody) != TextLinkOnly {
		t.Fatal("one quoted sentence is an announcement")
	}
}
