package mailrender

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func newsletter() Message {
	return Message{
		Subject:   "Cozystack 1.9: GPU sharing & faster backups",
		Preheader: "What changed in December",
		Blocks: []sales.Block{
			{Type: sales.BlockHeading, Text: "December in Cozystack"},
			{Type: sales.BlockText, Text: "Hello,\n\nThis month **Cozystack 1.9** ships *GPU sharing* and [faster backups](https://cozystack.io/blog/1-9).\n\n- time-sliced GPUs\n- backups to S3\n\n1. upgrade\n2. enjoy\n\nDetails: https://cozystack.io/docs. Questions <welcome> & answered."},
			{Type: sales.BlockImage, URL: "https://cozystack.io/img/dashboard.png", Alt: "The new dashboard", Width: 480, Link: "https://cozystack.io"},
			{Type: sales.BlockButton, Label: "Read the release notes", URL: "https://cozystack.io/blog/1-9?utm_source=news&utm_medium=email"},
			{Type: sales.BlockDivider},
			{Type: sales.BlockColumns, Columns: [][]sales.Block{
				{{Type: sales.BlockHeading, Text: "Webinar", Level: 3}, {Type: sales.BlockText, Text: "GPU clouds on Cozystack, 20 January."}},
				{{Type: sales.BlockImage, URL: "https://cozystack.io/img/webinar.png", Alt: "Webinar cover"}, {Type: sales.BlockButton, Label: "Register", URL: "https://aenix.io/webinar"}},
			}},
			{Type: sales.BlockSpacer, Height: 16},
			{Type: sales.BlockQuote, Text: "Cozystack let us launch a cloud in a month.", Cite: "A provider"},
		},
		PostalAddress: "Na Poříčí 1\n110 00 Praha, Czech Republic",
		FooterNote:    "You get this because you subscribed on aenix.io.",
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file; run go test ./internal/mailrender -update and review the diff", name)
	}
}

func TestRenderGolden(t *testing.T) {
	r, err := Render(newsletter(), DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "newsletter.html", r.HTML)
	golden(t, "newsletter.txt", r.Text)
}

func TestRenderedHTMLIsSafeAndComplete(t *testing.T) {
	r, err := Render(newsletter(), DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	h := r.HTML
	if err := Validate(h); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(h), "<script") {
		t.Fatal("a script")
	}
	imgs := regexp.MustCompile(`<img [^>]*>`).FindAllString(h, -1)
	if len(imgs) != 3 {
		t.Fatalf("images: %d", len(imgs))
	}
	for _, img := range imgs {
		if !regexp.MustCompile(`alt="[^"]+"`).MatchString(img) {
			t.Errorf("no alt: %s", img)
		}
	}
	for _, want := range []string{
		`<meta name="color-scheme" content="light dark" />`,
		`<meta name="supported-color-schemes" content="light dark" />`,
		"@media (prefers-color-scheme: dark)",
		"<!--[if mso]>",
		"<v:roundrect",
		`<!--[if !mso]><!--><a href="https://cozystack.io/blog/1-9?utm_source=news&amp;utm_medium=email"`,
		`width="600"`,
		"What changed in December",
		"mso-hide:all",
		"#0971EB",
		`href="{{unsubscribe_url}}"`,
		"Ænix<br />Na Poříčí 1<br />110 00 Praha, Czech Republic",
		"<strong>Cozystack 1.9</strong>",
		"<em>GPU sharing</em>",
		`<ul style=`, `<ol style=`,
		`>https://cozystack.io/docs</a>.`,
		"Questions &lt;welcome&gt; &amp; answered.",
		`alt="The new dashboard" width="480"`,
		`alt="Webinar cover" width="260"`,
		`class="col"`,
		"&mdash; A provider",
		`<title>Cozystack 1.9: GPU sharing &amp; faster backups</title>`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(h, "font-family:Lato, 'Helvetica Neue'") {
		t.Error("the font stack starts with Lato")
	}
	if issues := sales.LintCampaign(sales.Campaign{Subject: newsletter().Subject, Preheader: "x", Blocks: newsletter().Blocks}, r.Parts()); sales.LintBlocking(issues) {
		t.Fatalf("the rendered newsletter fails the content check: %+v", issues)
	}
}

func TestPlainText(t *testing.T) {
	r, err := Render(newsletter(), DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"December in Cozystack\n=====================",
		"This month Cozystack 1.9 ships GPU sharing and faster backups\n(https://cozystack.io/blog/1-9).",
		"- time-sliced GPUs\n- backups to S3",
		"1. upgrade\n2. enjoy",
		"[The new dashboard] (https://cozystack.io)",
		"Read the release notes: https://cozystack.io/blog/1-9?utm_source=news&utm_medium=email",
		"Webinar\n-------",
		"> Cozystack let us launch a cloud in a month.\n> -- A provider",
		"Ænix\nNa Poříčí 1\n110 00 Praha, Czech Republic",
		"Unsubscribe from these emails: {{unsubscribe_url}}",
	} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("missing %q in\n%s", want, r.Text)
		}
	}
	for _, l := range strings.Split(r.Text, "\n") {
		if len([]rune(l)) > TextWidth && !strings.Contains(l, "http") {
			t.Errorf("line longer than %d: %q", TextWidth, l)
		}
	}
	if strings.Contains(r.Text, "<") && !strings.Contains(r.Text, "<welcome>") {
		t.Error("markup in plain text")
	}
}

func TestInlineMarkdown(t *testing.T) {
	r := renderer{t: DefaultTheme().withDefaults()}
	cases := map[string]string{
		"a **b** c":                      "a <strong>b</strong> c",
		"a __b__ c":                      "a <strong>b</strong> c",
		"*x* and _y_":                    "<em>x</em> and <em>y</em>",
		"snake_case_name stays":          "snake_case_name stays",
		"2 * 3 * 4":                      "2 * 3 * 4",
		"[bad](javascript:alert(1))":     "bad",
		"[ok](https://a.io/x_y_z)":       `<a class="dm-link" href="https://a.io/x_y_z"`,
		"<b>raw</b>":                     "&lt;b&gt;raw&lt;/b&gt;",
		"see https://a.io/a_b_c, please": `href="https://a.io/a_b_c" style="color:#0971EB;text-decoration:underline;">https://a.io/a_b_c</a>, please`,
	}
	for in, want := range cases {
		if got := r.inline(in); !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := r.inline("[bad](javascript:alert(1))"); strings.Contains(got, "href") {
		t.Errorf("a javascript link must not become a link: %s", got)
	}
}

func TestRenderRejects(t *testing.T) {
	m := newsletter()
	m.PostalAddress = ""
	if _, err := Render(m, DefaultTheme()); err == nil || !strings.Contains(err.Error(), "postal address") {
		t.Fatal(err)
	}
	m = newsletter()
	m.Blocks = []sales.Block{{Type: sales.BlockImage, URL: "https://a.io/x.png"}}
	if _, err := Render(m, DefaultTheme()); err == nil || !strings.Contains(err.Error(), "alt") {
		t.Fatal(err)
	}
	th := DefaultTheme()
	th.Primary = "red;background:url(x)"
	if _, err := Render(newsletter(), th); err == nil || !strings.Contains(err.Error(), "primary") {
		t.Fatal(err)
	}
	th = DefaultTheme()
	th.FontStack = `Lato"><script>`
	if _, err := Render(newsletter(), th); err == nil {
		t.Fatal("a font stack that breaks the attribute")
	}
	m = newsletter()
	m.Lang = `en"><x`
	if _, err := Render(m, DefaultTheme()); err == nil {
		t.Fatal("language")
	}
	th = Theme{LogoURL: ""}
	r, err := Render(newsletter(), th)
	if err != nil || !strings.Contains(r.HTML, ">Ænix</span>") {
		t.Fatalf("an empty theme falls back to the defaults with a text header: %v", err)
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]string{
		`<table><tr><td>x</td></tr></table>`:               "",
		`<p><img src="a" alt="A" /><br></p>`:               "",
		`<!--[if mso]><table><tr><td><![endif]--><p>x</p>`: "",
		`<script>alert(1)</script>`:                        "not allowed",
		`<p><img src="a"></p>`:                             "no alt",
		`<p><img src="a" alt=" "></p>`:                     "no alt",
		`<a href="javascript:x">x</a>`:                     "javascript",
		`<p onclick="x">x</p>`:                             "event handler",
		`<table><tr><td>x</tr></table>`:                    "closes <td>",
		`<div><p>x</div>`:                                  "closes <p>",
		`<div>`:                                            "unclosed",
		`<form action="x"></form>`:                         "not allowed",
		`<iframe src="https://a.io"></iframe>`:             "not allowed",
	}
	for in, want := range cases {
		err := Validate(in)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestFooterSpeaksTheMessageLanguage(t *testing.T) {
	for _, c := range []struct{ lang, link, text, reason string }{
		{"", "Unsubscribe from these emails.", "Unsubscribe from these emails: {{unsubscribe_url}}", "You get this email because you agreed to hear from Ænix."},
		{"en-GB", "Unsubscribe from these emails.", "Unsubscribe from these emails: {{unsubscribe_url}}", "You get this email because you agreed to hear from Ænix."},
		{"de", "Von diesen E-Mails abmelden.", "Von diesen E-Mails abmelden: {{unsubscribe_url}}", "Sie erhalten diese E-Mail, weil Sie zugestimmt haben, Nachrichten von Ænix zu bekommen."},
		{"ru", "Отписаться от этих писем.", "Отписаться от этих писем: {{unsubscribe_url}}", "Вы получили это письмо, потому что согласились получать новости от Ænix."},
		{"fr", "Se désabonner de ces e-mails.", "Se désabonner de ces e-mails: {{unsubscribe_url}}", "Vous recevez cet e-mail parce que vous avez accepté de recevoir des nouvelles de Ænix."},
		{"pt", "Unsubscribe from these emails.", "Unsubscribe from these emails: {{unsubscribe_url}}", "You get this email because you agreed to hear from Ænix."},
	} {
		m := newsletter()
		m.Lang = c.lang
		m.FooterNote = ReasonNote(c.lang, "Ænix")
		r, err := Render(m, DefaultTheme())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.HTML, ">"+c.link+"</a>") || !strings.Contains(r.Text, c.text) || !strings.Contains(r.HTML, c.reason) {
			t.Errorf("%q: the footer is not in the language:\n%s", c.lang, r.Text)
		}
	}
}

func TestFooterReasonFollowsTheGround(t *testing.T) {
	for _, lang := range []string{"en", "de", "ru", "fr"} {
		consent := ReasonNoteFor(lang, "Ænix", GroundConsent)
		rel := ReasonNoteFor(lang, "Ænix", GroundRelationship)
		req := ReasonNoteFor(lang, "Ænix", GroundRequest)
		if consent != ReasonNote(lang, "Ænix") || rel == consent || req == consent || rel == req ||
			!strings.Contains(rel, "Ænix") || !strings.Contains(req, "Ænix") {
			t.Errorf("%s: %q / %q / %q", lang, consent, rel, req)
		}
	}
	m := newsletter()
	m.Lang, m.PrivacyURL = "de", "https://aenix.io/privacy"
	r, err := Render(m, DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.HTML, ">Datenschutzhinweis</a>") || !strings.Contains(r.Text, "Datenschutzhinweis: https://aenix.io/privacy") {
		t.Errorf("the privacy link is not in the language:\n%s", r.Text)
	}
}
