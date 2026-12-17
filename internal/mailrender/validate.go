package mailrender

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// voidElements have no closing tag.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// forbiddenElements never belong in an email.
var forbiddenElements = map[string]bool{
	"script": true, "iframe": true, "object": true, "embed": true, "form": true, "input": true,
	"button": true, "frame": true, "frameset": true, "applet": true, "base": true, "link": true,
}

// Validate checks rendered HTML outside conditional comments: no scripts,
// frames, forms or event handlers, no javascript: URLs, every image with
// a non-empty alt text, and every element closed in the order it was
// opened.
func Validate(doc string) error {
	z := html.NewTokenizer(strings.NewReader(doc))
	var stack []string
	var problems []string
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if err := z.Err(); !errors.Is(err, io.EOF) {
				return err
			}
			if len(stack) > 0 {
				problems = append(problems, fmt.Sprintf("unclosed <%s>", strings.Join(stack, "> <")))
			}
			if len(problems) > 0 {
				return errors.New(strings.Join(problems, "; "))
			}
			return nil
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			name := tok.Data
			if forbiddenElements[name] {
				problems = append(problems, fmt.Sprintf("<%s> is not allowed", name))
			}
			alt, hasAlt := "", false
			for _, a := range tok.Attr {
				k := strings.ToLower(a.Key)
				if strings.HasPrefix(k, "on") {
					problems = append(problems, fmt.Sprintf("<%s %s> is an event handler", name, k))
				}
				if (k == "href" || k == "src") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
					problems = append(problems, fmt.Sprintf("<%s %s> is a javascript: URL", name, k))
				}
				if k == "alt" {
					alt, hasAlt = a.Val, true
				}
			}
			if name == "img" && (!hasAlt || strings.TrimSpace(alt) == "") {
				problems = append(problems, "an <img> has no alt text")
			}
			if tt == html.StartTagToken && !voidElements[name] {
				stack = append(stack, name)
			}
		case html.EndTagToken:
			name := z.Token().Data
			if voidElements[name] {
				continue
			}
			if len(stack) == 0 || stack[len(stack)-1] != name {
				open := "nothing"
				if len(stack) > 0 {
					open = "<" + stack[len(stack)-1] + ">"
				}
				problems = append(problems, fmt.Sprintf("</%s> closes %s", name, open))
				return errors.New(strings.Join(problems, "; "))
			}
			stack = stack[:len(stack)-1]
		}
	}
}
