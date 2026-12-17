package pdimport

import (
	"strings"
	"testing"
)

func TestHTMLToMarkdown(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "  just text ", "just text"},
		{"paragraphs", "<p>One</p><p>Two</p>", "One\n\nTwo"},
		{"divs and br", "<div>Line one<br>line two</div><div><br></div><div>Next</div>", "Line one\nline two\n\nNext"},
		{"double br is a paragraph", "a<br><br>b", "a\n\nb"},
		{"bold and italics", "<b>Bold</b> and <strong>strong</strong>, <i>it</i> <em>em</em>", "**Bold** and **strong**, _it_ _em_"},
		{"spaces inside emphasis move out", "say <b> loud </b>now", "say **loud** now"},
		{"empty emphasis vanishes", "x<b><br></b>y", "x\ny"},
		{"link", `see <a href="https://a.io/x">the page</a>.`, "see [the page](https://a.io/x)."},
		{"bare link", `<a href="https://a.io"></a>`, "<https://a.io>"},
		{"script link dropped", `<a href="javascript:alert(1)">click</a>`, "click"},
		{"link after paragraph", `<p>a</p><a href="https://b.io">b</a>`, "a\n\n[b](https://b.io)"},
		{"unordered list", "<p>Items:</p><ul><li>one</li><li>two</li></ul><p>after</p>", "Items:\n\n- one\n- two\n\nafter"},
		{"ordered nested", "<ol><li>a<ul><li>x</li></ul></li><li>b</li></ol>", "1. a\n  - x\n2. b"},
		{"headings", "<h1>Title</h1><h3>Sub</h3>text", "# Title\n\n### Sub\n\ntext"},
		{"strip the rest", `<span style="x">kept</span><table><tr><td>cell</td></tr></table>`, "kept\n\ncell"},
		{"script and style dropped", "<style>p{}</style><script>alert(1)</script>ok", "ok"},
		{"entities", "Tom &amp; Jerry &lt;3 &quot;q&quot; &nbsp;x &#1055;", "Tom & Jerry <3 \"q\" x П"},
		{"unclosed link keeps text", `<a href="https://a.io">open`, "[open](https://a.io)"},
	}
	for _, c := range cases {
		if got := HTMLToMarkdown(c.in); got != c.want {
			t.Errorf("%s: HTMLToMarkdown(%q)\n got %q\nwant %q", c.name, c.in, got, c.want)
		}
	}
}

func TestSanitizeMail(t *testing.T) {
	in := `<!DOCTYPE html><html><head><title>t</title><style>.x{}</style><meta charset="utf-8"></head>` +
		`<body onload="x()"><p onclick="evil()" style="color:red">Hi <b>there</b></p>` +
		`<script>alert(1)</script><!-- note --><a href="javascript:alert(1)">bad</a>` +
		`<a href="https://ok.io" target="_blank">good</a><img src="cid:img1" alt="logo">` +
		`<img src="data:image/png;base64,AAA"><a href="data:text/html,x">d</a>` +
		`<iframe src="https://x.io">in frame</iframe><form action="/x"><input name="q"></form>` +
		`<div style="width: expression(alert(1))">e</div>1 &lt; 2</body></html>`
	got := SanitizeMail(in, func(src string) string {
		if src == "cid:img1" {
			return "/api/files/F1"
		}
		return src
	})
	for _, bad := range []string{"<script", "alert", "onload", "onclick", "<style", "<title", "<iframe", "in frame", "<form", "<input", "<!--", "<html", "<body", "<meta", "javascript", "data:text", "expression"} {
		if strings.Contains(got, bad) {
			t.Errorf("sanitized body still has %q: %s", bad, got)
		}
	}
	for _, good := range []string{`<p style="color:red">Hi <b>there</b></p>`, `<a href="https://ok.io" target="_blank">good</a>`,
		`<img src="/api/files/F1" alt="logo">`, `<img src="data:image/png;base64,AAA">`, "<a>bad</a>", "1 &lt; 2"} {
		if !strings.Contains(got, good) {
			t.Errorf("sanitized body lost %q: %s", good, got)
		}
	}
}

func TestHTMLToText(t *testing.T) {
	in := `<html><head><style>p{}</style></head><body><p>Hello&nbsp;Anna,</p>
	<p>see <a href="https://a.io/x">the deck</a> and <a href="https://b.io">https://b.io</a>.<br>Thanks</p>
	<ul><li>one</li><li>two</li></ul><table><tr><td>a</td><td>b</td></tr></table><script>x</script></body></html>`
	want := "Hello Anna,\n\nsee the deck (https://a.io/x) and https://b.io.\nThanks\n\n- one\n- two\n\na b"
	if got := HTMLToText(in); got != want {
		t.Errorf("HTMLToText\n got %q\nwant %q", got, want)
	}
}
