package brand

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const svg = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1v1z"/></svg>`

// write makes an installation's directory and returns the brand file.
func write(t *testing.T, yaml string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "brand.yaml")
	for name, s := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var neutral = Text{"en": "Client portal", "ru": "Портал клиента"}

func TestLoad(t *testing.T) {
	b, err := Load(write(t, `
company: " Northwind "
names:
  client-portal: {en: Northwind for clients, ru: Northwind для клиентов}
  partner-portal: {en: Northwind for partners}
logo: {light: logo.svg, dark: dark.png}
icon: logo.svg
accent: {light: "#0B6E4F", dark: "#5fd"}
mail: {sender_name: Northwind team}
`, map[string]string{"logo.svg": svg, "dark.png": "\x89PNG\r\n\x1a\nrest"}))
	if err != nil {
		t.Fatal(err)
	}
	if b.Company != "Northwind" || b.Accent != (Accent{Light: "#0b6e4f", Dark: "#55ffdd"}) {
		t.Fatalf("brand %+v", b)
	}
	for _, c := range []struct{ app, lang, want string }{
		{"client-portal", "ru", "Northwind для клиентов"},
		{"client-portal", "de", "Northwind for clients"},
		{"partner-portal", "ru", "Northwind for partners"},
		{"crm", "ru", "Портал клиента"},
		{"crm", "de", "Client portal"},
	} {
		if got := b.Name(c.app, c.lang, neutral); got != c.want {
			t.Errorf("Name(%s, %s) = %q, want %q", c.app, c.lang, got, c.want)
		}
	}
	if b.LogoLight.Type != "image/svg+xml" || b.LogoDark.Type != "image/png" || string(b.Icon.Data) != svg {
		t.Fatalf("pictures %+v %+v", b.LogoLight, b.LogoDark)
	}
	if b.Logo(false) != b.LogoLight || b.Logo(true) != b.LogoDark {
		t.Fatal("a logo of the wrong theme")
	}
	if got := b.MailSender("Portal"); got != "Northwind team" {
		t.Fatalf("sender %q", got)
	}
}

func TestDefaults(t *testing.T) {
	for name, load := range map[string]func() (*Brand, error){
		"no file":    func() (*Brand, error) { return Load("") },
		"empty file": func() (*Brand, error) { return Load(write(t, "", nil)) },
	} {
		t.Run(name, func(t *testing.T) {
			b, err := load()
			if err != nil {
				t.Fatal(err)
			}
			if b.Name("client-portal", "ru", neutral) != "Портал клиента" || b.MailSender("Portal") != "Portal" {
				t.Fatal("the names are not the neutral ones")
			}
			if b.Logo(false) != nil || b.Logo(true) != nil || b.Icon != nil {
				t.Fatal("a picture nobody set")
			}
			if _, err := checkAccent("light", b.Accent.Light, SurfaceLight); err != nil {
				t.Error(err)
			}
			if _, err := checkAccent("dark", b.Accent.Dark, SurfaceDark); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestOneLogoServesBothThemes(t *testing.T) {
	b, err := Load(write(t, "company: Northwind\nlogo: {dark: l.svg}", map[string]string{"l.svg": svg}))
	if err != nil {
		t.Fatal(err)
	}
	if b.Logo(false) == nil || b.Logo(false) != b.Logo(true) {
		t.Fatal("the only logo is not shown on both themes")
	}
	if b.MailSender("Portal") != "Northwind" {
		t.Fatal("mail does not come from the company")
	}
}

func TestRefusals(t *testing.T) {
	files := map[string]string{"page.html": "<html><script>1</script></html>", "broken.svg": "<svg><g></svg>", "big.svg": svg + strings.Repeat(" ", maxImage)}
	for _, c := range []struct{ name, yaml, want string }{
		{"unknown key", "acent: {light: '#000'}", "acent"},
		{"not a colour", "accent: {light: green}", "not a colour"},
		{"a header break in the sender", `mail: {sender_name: "A\r\nBcc: x@example.com"}`, "control character"},
		{"a direction override", `company: "A\u202Eb"`, "control character"},
		{"a long name", "company: " + strings.Repeat("я", 61), "longer than 60"},
		{"a page as a logo", "logo: {light: page.html}", "neither an SVG nor a PNG"},
		{"a broken picture", "icon: broken.svg", "neither an SVG nor a PNG"},
		{"a large picture", "icon: big.svg", "larger than 512 KiB"},
		{"a missing picture", "icon: none.svg", "none.svg"},
		{"a picture outside the directory", "icon: ../../etc/passwd", "escapes"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(write(t, c.yaml, files))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
	if _, err := Load(filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Fatal("a missing file gave the defaults")
	}
}

// TestKubernetesMount: a ConfigMap mount reaches its files through links
// inside the directory.
func TestKubernetesMount(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(filepath.Join(dir, "..2026"), 0o750))
	must(os.WriteFile(filepath.Join(dir, "..2026", "brand.yaml"), []byte("icon: i.svg"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "..2026", "i.svg"), []byte(svg), 0o600))
	must(os.Symlink("..2026", filepath.Join(dir, "..data")))
	must(os.Symlink("..data/brand.yaml", filepath.Join(dir, "brand.yaml")))
	must(os.Symlink("..data/i.svg", filepath.Join(dir, "i.svg")))
	b, err := Load(filepath.Join(dir, "brand.yaml"))
	must(err)
	if b.Icon == nil {
		t.Fatal("no icon")
	}
}

func TestContrast(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want float64
	}{{"#000", "#fff", 21}, {"#fff", "#ffffff", 1}, {"#777777", "#ffffff", 4.48}} {
		got, err := Contrast(c.a, c.b)
		if err != nil || got < c.want-0.01 || got > c.want+0.01 {
			t.Errorf("Contrast(%s, %s) = %.3f, %v, want %.2f", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := Contrast("red", "#fff"); err == nil {
		t.Error("a colour's name passed")
	}
}

// TestAccentSuggestion: a refused accent comes with a shade that passes.
func TestAccentSuggestion(t *testing.T) {
	for _, c := range []struct{ accent, surface string }{{"#ffd400", SurfaceLight}, {"#1a1a80", SurfaceDark}, {"#ffffff", SurfaceLight}, {"#000", SurfaceDark}} {
		_, err := checkAccent("accent", c.accent, c.surface)
		if err == nil {
			t.Fatalf("%s passed on %s", c.accent, c.surface)
		}
		s := err.Error()
		if _, err := checkAccent("accent", s[strings.LastIndex(s, "#"):], c.surface); err != nil {
			t.Errorf("the suggestion does not pass: %v", err)
		}
	}
}

// TestOnAccent: whatever the accent, the text on it can be read.
func TestOnAccent(t *testing.T) {
	for r := 0; r < 256; r += 15 {
		for g := 0; g < 256; g += 15 {
			for b := 0; b < 256; b += 15 {
				c := rgb{float64(r), float64(g), float64(b)}.hex()
				if got, err := Contrast(c, OnAccent(c)); err != nil || got < MinContrast {
					t.Fatalf("%s with %s: %.2f %v", c, OnAccent(c), got, err)
				}
			}
		}
	}
}
