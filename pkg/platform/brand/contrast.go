package brand

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The surfaces the accent is checked against. An application may put
// accent-coloured text on a background no darker than SurfaceLight in the
// light theme and no lighter than SurfaceDark in the dark one.
const (
	SurfaceLight = "#f4f5f7"
	SurfaceDark  = "#22262c"
)

// MinContrast is the least contrast of text with its background (WCAG 2.2,
// level AA).
const MinContrast = 4.5

type rgb [3]float64

var (
	white = rgb{255, 255, 255}
	black = rgb{0, 0, 0}
)

func parseHex(s string) (rgb, error) {
	h, ok := strings.CutPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if !ok || err != nil || len(h) != 6 {
		return rgb{}, fmt.Errorf("%q is not a colour like #0b6e4f", s)
	}
	return rgb{float64(n >> 16), float64(n >> 8 & 0xff), float64(n & 0xff)}, nil
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2])))
}

// luminance is the relative luminance WCAG defines.
func (c rgb) luminance() float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func contrast(a, b rgb) float64 {
	x, y := a.luminance(), b.luminance()
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// Contrast is the WCAG contrast ratio of two colours, from 1 to 21.
func Contrast(a, b string) (float64, error) {
	x, err := parseHex(a)
	if err != nil {
		return 0, err
	}
	y, err := parseHex(b)
	if err != nil {
		return 0, err
	}
	return contrast(x, y), nil
}

// OnAccent is the colour of the text on a button of the accent colour:
// white or black, whichever is easier to read. One of the two always has a
// contrast above MinContrast.
func OnAccent(accent string) string {
	c, err := parseHex(accent)
	if err != nil || contrast(c, white) >= contrast(c, black) {
		return white.hex()
	}
	return black.hex()
}

// checkAccent is the colour as #rrggbb when accent-coloured text can be
// read on the surface; the refusal names the nearest shade that can.
func checkAccent(key, s, surface string) (string, error) {
	c, err := parseHex(s)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	bg, err := parseHex(surface)
	if err != nil {
		return "", err
	}
	got := contrast(c, bg)
	if got >= MinContrast {
		return c.hex(), nil
	}
	return "", fmt.Errorf("%s: %s has a contrast of %.2f with the background %s, text needs %.1f; the nearest shade that passes is %s",
		key, c.hex(), got, surface, MinContrast, nearest(c, bg).hex())
}

// nearest moves a colour towards black on a light surface and towards
// white on a dark one until it can be read.
func nearest(c, bg rgb) rgb {
	target := black
	if contrast(bg, white) > contrast(bg, black) {
		target = white
	}
	for i := 1; i < 100; i++ {
		k := float64(i) / 100
		x := rgb{}
		for j := range x {
			x[j] = math.Round(c[j] + (target[j]-c[j])*k)
		}
		if contrast(x, bg) >= MinContrast {
			return x
		}
	}
	return target
}
