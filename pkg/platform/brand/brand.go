// Package brand is the look and the names an installation gives its
// applications: a YAML file with pictures beside it, read once at the
// start. An installation without the file gets neutral defaults, so no
// product or company name has to stand in an application's code.
//
//	company: Northwind
//	names:
//	  client-portal: {en: Northwind for clients, ru: Northwind для клиентов}
//	logo: {light: logo.svg, dark: logo-dark.svg}
//	icon: icon.svg
//	accent: {light: "#0b6e4f", dark: "#4fd1a5"}
//	mail: {sender_name: Northwind}
//
// Every key is optional; an unknown one is an error, so a typo does not
// pass unnoticed. Pictures are named relative to the file and cannot lie
// outside its directory.
package brand

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// The limits of the file.
const (
	maxFile  = 64 << 10
	maxImage = 512 << 10
	maxName  = 60
)

// Default accent colours; both pass the contrast check.
const (
	DefaultAccentLight = "#2f5d8c"
	DefaultAccentDark  = "#8ab8e6"
)

// Text is a name by language code ("en", "ru").
type Text map[string]string

// In is the text in a language, else in English, else in the first
// language it has, by code; "" when it is empty.
func (t Text) In(lang string) string {
	if s := t[lang]; s != "" {
		return s
	}
	if s := t["en"]; s != "" {
		return s
	}
	first := ""
	for k := range t {
		if t[k] != "" && (first == "" || k < first) {
			first = k
		}
	}
	return t[first]
}

// Image is a picture of the brand.
type Image struct {
	// Type is its media type: image/svg+xml or image/png.
	Type string
	Data []byte
}

// Accent is the accent colour for each theme, as #rrggbb.
type Accent struct {
	Light, Dark string
}

// Brand is what an installation's file says, with the defaults filled in.
type Brand struct {
	// Company is the installation's company; empty when it is not set.
	Company string
	// Accent is the colour of buttons and links.
	Accent Accent
	// LogoLight and LogoDark are the logo for the light and the dark
	// theme, Icon the browser's icon; nil without one.
	LogoLight, LogoDark, Icon *Image

	names  map[string]Text
	sender string
}

// Default is the neutral brand of an installation without a file.
func Default() *Brand {
	return &Brand{Accent: Accent{Light: DefaultAccentLight, Dark: DefaultAccentDark}}
}

// Name is the application's name in a language: the installation's name for
// app, or the application's own neutral one.
func (b *Brand) Name(app, lang string, neutral Text) string {
	if s := b.names[app].In(lang); s != "" {
		return s
	}
	return neutral.In(lang)
}

// MailSender is the name mail comes from: the file's, else the company,
// else the application's own neutral one.
func (b *Brand) MailSender(neutral string) string {
	for _, s := range []string{b.sender, b.Company} {
		if s != "" {
			return s
		}
	}
	return neutral
}

// Logo is the logo for a theme; a brand with one logo shows it on both.
func (b *Brand) Logo(dark bool) *Image {
	first, second := b.LogoLight, b.LogoDark
	if dark {
		first, second = second, first
	}
	if first != nil {
		return first
	}
	return second
}

type byTheme struct {
	Light string `yaml:"light"`
	Dark  string `yaml:"dark"`
}

type file struct {
	Company string          `yaml:"company"`
	Names   map[string]Text `yaml:"names"`
	Logo    byTheme         `yaml:"logo"`
	Icon    string          `yaml:"icon"`
	Accent  byTheme         `yaml:"accent"`
	Mail    struct {
		SenderName string `yaml:"sender_name"`
	} `yaml:"mail"`
}

// Load reads the installation's file. An empty path is an installation
// without one and gives the defaults; a path that cannot be read is an
// error, since falling back would show guests the wrong brand.
func Load(path string) (*Brand, error) {
	if path == "" {
		return Default(), nil
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("brand: %w", err)
	}
	defer func() { _ = root.Close() }()
	raw, err := read(root, filepath.Base(path), maxFile)
	if err != nil {
		return nil, fmt.Errorf("brand: %w", err)
	}
	b, err := parse(raw, func(name string) ([]byte, error) { return read(root, name, maxImage) })
	if err != nil {
		return nil, fmt.Errorf("brand: %s: %w", path, err)
	}
	return b, nil
}

func read(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s is larger than %d KiB", name, limit>>10)
	}
	return raw, nil
}

func parse(raw []byte, open func(name string) ([]byte, error)) (*Brand, error) {
	var in file
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	b := Default()
	if err := b.setNames(in); err != nil {
		return nil, err
	}
	for _, x := range []struct {
		key, in, surface string
		out              *string
	}{
		{"accent.light", in.Accent.Light, SurfaceLight, &b.Accent.Light},
		{"accent.dark", in.Accent.Dark, SurfaceDark, &b.Accent.Dark},
	} {
		if x.in == "" {
			continue
		}
		c, err := checkAccent(x.key, x.in, x.surface)
		if err != nil {
			return nil, err
		}
		*x.out = c
	}
	for _, x := range []struct {
		key, name string
		out       **Image
	}{
		{"logo.light", in.Logo.Light, &b.LogoLight},
		{"logo.dark", in.Logo.Dark, &b.LogoDark},
		{"icon", in.Icon, &b.Icon},
	} {
		if x.name == "" {
			continue
		}
		data, err := open(x.name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", x.key, err)
		}
		if *x.out, err = image(data); err != nil {
			return nil, fmt.Errorf("%s: %s %w", x.key, x.name, err)
		}
	}
	return b, nil
}

func (b *Brand) setNames(in file) error {
	var err error
	if b.Company, err = cleanName("company", in.Company); err != nil {
		return err
	}
	if b.sender, err = cleanName("mail.sender_name", in.Mail.SenderName); err != nil {
		return err
	}
	b.names = map[string]Text{}
	for app, t := range in.Names {
		b.names[app] = Text{}
		for lang, s := range t {
			if b.names[app][lang], err = cleanName("names."+app+"."+lang, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// cleanName trims a name and refuses what cannot stand in a page title or
// a mail header: control characters (a line break would start another
// header) and direction overrides.
func cleanName(key, s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.C, r) || r == '\u2028' || r == '\u2029' }):
		return "", fmt.Errorf("%s has a control character", key)
	case utf8.RuneCountInString(s) > maxName:
		return "", fmt.Errorf("%s is longer than %d characters", key, maxName)
	}
	return s, nil
}

// image tells an SVG or a PNG by its content. A page shows either one with
// <img>, where a script in an SVG does not run; the application must serve
// it with a policy that stops the script when the picture is opened alone.
func image(data []byte) (*Image, error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return &Image{Type: "image/png", Data: data}, nil
	}
	if isSVG(data) {
		return &Image{Type: "image/svg+xml", Data: data}, nil
	}
	return nil, errors.New("is neither an SVG nor a PNG picture")
}
