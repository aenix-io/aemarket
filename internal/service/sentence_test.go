package service_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/service"
)

func TestSentence(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a deal needs a title", "A deal needs a title."},
		{"A deal needs a title.", "A deal needs a title."},
		{"  the file is empty  ", "The file is empty."},
		{"Save anyway?", "Save anyway?"},
		{"fix this first:", "Fix this first."},
		{"ann@example.com is already on the suppression list", "ann@example.com is already on the suppression list."},
		{"dream100 is a category", "dream100 is a category."},
		{"ёлка stands", "Ёлка stands."},
		{"", ""},
	} {
		if got := service.Sentence(c.in); got != c.want {
			t.Errorf("Sentence(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNotFoundKeepsTheIDForAdministrators(t *testing.T) {
	e, ok := service.AsError(service.NotFound("deal", "01ABC"))
	if !ok || e.Code != "dealNotFound" || e.Detail != "This deal is not on record; it may have been deleted. Reload the page and try again." || e.Debug != `no deal "01ABC"` {
		t.Fatalf("got %+v", e)
	}
}
