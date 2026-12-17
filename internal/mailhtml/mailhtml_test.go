package mailhtml

import (
	"strings"
	"testing"
)

func TestSanitize(t *testing.T) {
	cid := func(id string) string {
		if id == "logo1" {
			return "/api/files/f1"
		}
		return ""
	}
	cases := []struct{ in, want string }{
		{`<p onclick="x()">Hi <b>Anna</b></p>`, `<p>Hi <b>Anna</b></p>`},
		{`<script>alert(1)</script><p>ok</p>`, `<p>ok</p>`},
		{`<style>p{}</style>text`, `text`},
		{`<a href="javascript:alert(1)">x</a>`, `<a target="_blank" rel="noopener noreferrer nofollow">x</a>`},
		{`<a href="https://acme.com/?a=1&b=2">x</a>`, `<a href="https://acme.com/?a=1&amp;b=2" target="_blank" rel="noopener noreferrer nofollow">x</a>`},
		{`<img src="cid:logo1" alt="Logo">`, `<img src="/api/files/f1" alt="Logo">`},
		{`<img src="cid:unknown">`, ``},
		{`<img src="http://tracker/pixel.gif">`, ``},
		{`<img src="https://acme.com/a.png" style="x" width="10">`, `<img src="https://acme.com/a.png" width="10">`},
		{`<iframe src="https://x"><p>in</p></iframe>after`, `after`},
		{`<div><p>unclosed`, `<div><p>unclosed</p></div>`},
		{`<form><input name=x></form><table><tr><td colspan="2">c</td></tr></table>`, `<table><tr><td colspan="2">c</td></tr></table>`},
		{`<custom>kept text</custom> &lt;b&gt;`, `kept text &lt;b&gt;`},
		{`<p>a</div>b</p>`, `<p>ab</p>`},
	}
	for _, c := range cases {
		if got := Sanitize(c.in, cid); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

func TestTextAndFromText(t *testing.T) {
	got := Text(`<html><head><title>T</title><style>x</style></head><body><p>Hello <b>Anna</b>,</p><ul><li>one</li><li>two</li></ul><p>See <a href="https://acme.com">the site</a>.</p></body></html>`)
	want := "Hello Anna,\n\n- one\n- two\n\nSee the site (https://acme.com)."
	if got != want {
		t.Fatalf("text:\n%q\nwant\n%q", got, want)
	}
	if h := FromText("Hi <Anna>,\nline two\n\nBye"); h != "<p>Hi &lt;Anna&gt;,<br>line two</p>\n<p>Bye</p>" {
		t.Fatalf("html: %q", h)
	}
	if FromText("  ") != "" || !strings.Contains(Sanitize(FromText("a & b"), nil), "a &amp; b") {
		t.Fatal("empty and escaping")
	}
}
