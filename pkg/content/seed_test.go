package content

import (
	"strings"
	"testing"
)

const seedArticle = `# How we keep **clusters** alive

![The three sites](img/01.png)

Every cluster in the platform survives the loss of a whole site. This article shows how the [control plane](https://example.com/cp) keeps quorum and what we changed to make it work.

## The setup

We run three sites with one etcd member each, and the ` + "`kube-apiserver`" + ` talks to the local member first.

- a list item
- another

` + "```" + `
code that a post never shows
` + "```" + `

The rest of the article walks through the failures we met on the way.
`

var seedImages = map[string]Image{"img/01.png": {SHA256: "abc", Size: 10, Type: "image/png", Alt: "Three sites on a map"}}

func TestPlain(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"**bold** and *italic* and _under_", "bold and italic and under"},
		{"see [the docs](https://x.io/a) now", "see the docs now"},
		{"![pic](a.png) text", "text"},
		{"`code` here", "code here"},
		{"snake_case_name stays", "snake_case_name stays"},
		{"<b>tag</b>  spaced", "tag spaced"},
		{"2 * 3 * 4", "2 * 3 * 4"},
	} {
		if got := Plain(c.in); got != c.want {
			t.Errorf("Plain(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSeedFor(t *testing.T) {
	link := "https://blog.example.com/alive"
	in := SeedInput{Original: seedArticle, Link: link, Images: seedImages}
	for _, c := range []struct {
		d     Destination
		check func(t *testing.T, s Seed)
	}{
		{DestX, func(t *testing.T, s Seed) {
			if len(s.Parts) < 2 || len(s.Parts) > 4 {
				t.Fatalf("a short thread, got %d parts", len(s.Parts))
			}
			if !strings.HasPrefix(s.Parts[0].Text, "How we keep clusters alive") {
				t.Errorf("the title is the hook: %q", s.Parts[0].Text)
			}
			if len(s.Parts[0].Media) != 1 || s.Parts[0].Media[0].Alt != "Three sites on a map" {
				t.Errorf("the first picture with its alt text: %+v", s.Parts[0].Media)
			}
			linked := 0
			for _, p := range s.Parts {
				if strings.Contains(p.Text, "http") {
					linked++
				}
				if n, l := Count(DestX, p.Text, nil); n > l {
					t.Errorf("part over the limit: %d", n)
				}
				if strings.ContainsAny(p.Text, "*`[]#") {
					t.Errorf("markup in a post: %q", p.Text)
				}
			}
			if linked != 1 || !strings.Contains(s.Parts[len(s.Parts)-1].Text, link) {
				t.Errorf("one link, in the last part: %+v", s.Parts)
			}
		}},
		{DestBluesky, func(t *testing.T, s Seed) {
			if s.Fields["card_url"] != link || s.Fields["card_title"] == "" {
				t.Errorf("the link card: %v", s.Fields)
			}
		}},
		{DestMastodon, func(t *testing.T, s Seed) {
			if len(s.Parts) != 1 || !strings.HasSuffix(s.Parts[0].Text, link) {
				t.Errorf("one toot ending with the link: %+v", s.Parts)
			}
			if strings.Contains(s.Parts[0].Text, "code that a post never shows") || strings.Contains(s.Parts[0].Text, "a list item") {
				t.Errorf("only running text: %q", s.Parts[0].Text)
			}
		}},
		{DestLinkedInPage, func(t *testing.T, s Seed) {
			if strings.Contains(s.Parts[0].Text, "http") || !strings.Contains(s.FirstComment, link) {
				t.Errorf("the link goes to the first comment: %q / %q", s.Parts[0].Text, s.FirstComment)
			}
			if s.Fields["content"] != "image" {
				t.Errorf("the picture is the attachment: %v", s.Fields)
			}
		}},
		{DestFacebookPage, func(t *testing.T, s Seed) {
			if s.Fields["link"] != link || len(s.Parts[0].Media) != 0 {
				t.Errorf("a link post with the page preview: %+v", s)
			}
		}},
		{DestTelegram, func(t *testing.T, s Seed) {
			if s.Fields["parse_mode"] != "plain" || !strings.HasSuffix(s.Parts[0].Text, link) {
				t.Errorf("plain text with the link: %+v", s)
			}
		}},
		{DestDevTo, func(t *testing.T, s Seed) {
			if s.Fields["title"] != "How we keep clusters alive" || s.Fields["canonical_url"] != link {
				t.Errorf("title and canonical address in fields: %v", s.Fields)
			}
			if strings.Contains(s.Parts[0].Text, "How we keep") || !strings.Contains(s.Parts[0].Text, "## The setup") {
				t.Errorf("the body without the title, Markdown kept: %q", s.Parts[0].Text[:40])
			}
		}},
		{DestK8sBlog, func(t *testing.T, s Seed) {
			if s.Fields["canonical_url"] != "" {
				t.Error("the Kubernetes blog takes no canonical address unless it is a mirror")
			}
		}},
	} {
		t.Run(string(c.d), func(t *testing.T) { c.check(t, SeedFor(c.d, in)) })
	}
}

func TestSeedLongLeadIsCut(t *testing.T) {
	long := "Title\n\n" + strings.Repeat("A sentence that goes on. ", 40)
	s := SeedFor(DestX, SeedInput{Original: long})
	for _, p := range s.Parts {
		if n, l := Count(DestX, p.Text, nil); n > l {
			t.Fatalf("over the limit: %d %q", n, p.Text)
		}
	}
	m := SeedFor(DestMastodon, SeedInput{Original: long, Link: "https://e.com/x"})
	if n, l := Count(DestMastodon, m.Parts[0].Text, nil); n > l || !strings.HasSuffix(m.Parts[0].Text, "https://e.com/x") {
		t.Fatalf("cut and still linked: %d %q", n, m.Parts[0].Text)
	}
}

func TestArticleLink(t *testing.T) {
	a := Article{Publications: []Publication{{Destination: "telegram", URL: "https://t.me/x/1"}, {Destination: "habr", URL: "https://habr.com/a"}}}
	if ArticleLink(a) != "https://habr.com/a" {
		t.Fatal("a site before a network")
	}
	a.Canonical = "https://aenix.io/blog/a"
	if ArticleLink(a) != "https://aenix.io/blog/a" {
		t.Fatal("the canonical address first")
	}
	if ArticleLink(Article{}) != "" {
		t.Fatal("nothing out: no link")
	}
}

func TestAddPosts(t *testing.T) {
	a := article()
	lines, _, err := BuildTask(a, "T1", TaskInput{Kind: TaskVariants, Posts: []string{"Write the X post p1."}})
	if err != nil {
		t.Fatal(err)
	}
	task := Task{ID: "T1", Kind: TaskVariants, Status: TaskQueued, Lines: lines}
	joined, ok := AddPosts(task, []string{"Write the Bluesky post p2.", "Write the Mastodon post p3."})
	if !ok {
		t.Fatal("a queued variants task takes more posts")
	}
	body := strings.Join(joined.Lines, "\n")
	for _, want := range []string{"1. Write the X post p1.", "2. Write the Bluesky post p2.", "3. Write the Mastodon post p3."} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	if !strings.HasSuffix(body, strings.Join(footer("T1"), "\n")) {
		t.Error("the closing line stays last")
	}
	for _, other := range []Task{{ID: "T", Kind: TaskVariants, Status: TaskTaken, Lines: lines}, {ID: "T", Kind: TaskComments, Status: TaskQueued, Lines: lines}} {
		if _, ok := AddPosts(other, []string{"x"}); ok {
			t.Errorf("a %s %s task takes no posts", other.Status, other.Kind)
		}
	}
}
