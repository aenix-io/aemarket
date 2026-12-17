package sales

import (
	"sort"
	"testing"
)

func TestFold(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Jülich", "julich"},
		{"Forschungszentrum Jülich", "forschungszentrum julich"},
		{"München", "munchen"},
		{"Württemberg", "wurttemberg"},
		{"Försäkringskassan", "forsakringskassan"},
		{"Yazılı", "yazili"},
		{"İnan", "inan"},
		{"Kranzlmüller", "kranzlmuller"},
		{"Straße", "strasse"},
		{"Søren Ørsted", "soren orsted"},
		{"Łódź", "lodz"},
		{"Đorđe", "dorde"},
		{"Ærø", "aero"},
		{"Œuvre", "oeuvre"},
		{"Þór", "thor"},
		{"François Žižek", "francois zizek"},
		{"ﬁle", "file"},
		{"АльфаБанк", "альфабанк"},
		{"Йошкар-Ола", "йошкар-ола"},
		{"Ёлка", "ёлка"},
		{"ACME 2.0", "acme 2.0"},
	} {
		if got := Fold(c.in); got != c.want {
			t.Errorf("Fold(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if Fold("ё") == Fold("е") || Fold("й") == Fold("и") {
		t.Error("Cyrillic letters keep their identity")
	}
	for _, c := range []struct {
		text, q string
		hit     bool
	}{
		{"Forschungszentrum Jülich", "Julich", true},
		{"TU München", "munchen", true},
		{"İnan Yazılı", "yazili", true},
		{"İnan Yazılı", "Yazılı", true},
		{"Dieter Kranzlmüller", "Kranzlmuller", true},
		{"АльфаБанк", "альфа", true},
		{"Acme", "acne", false},
	} {
		if FoldContains(c.text, c.q) != c.hit {
			t.Errorf("FoldContains(%q, %q) = %v", c.text, c.q, !c.hit)
		}
	}
}

func TestFoldSortsTurkishIWithI(t *testing.T) {
	names := []string{"Jan", "İnan", "Hans", "Igor"}
	sort.SliceStable(names, func(i, j int) bool { return lessName(names[i], names[j]) })
	if names[0] != "Hans" || names[3] != "Jan" {
		t.Fatalf("İ sorts with I: %v", names)
	}
}
