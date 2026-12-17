#!/bin/sh
# Cuts the whole Lato files in public/fonts into the Latin, Latin Extended and
# Cyrillic subsets that tokens.css serves by unicode-range: a page in
# English downloads about 30 KB per style instead of 210 KB. The whole
# files stay: they are the source, and the public forms load them
# (internal/forms/render.go). Needs fontTools
# (pip install fonttools brotli). Run from web/.
set -eu
LATIN="U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+2074,U+20AC,U+2122,U+2190-2193,U+2212,U+2215,U+FEFF,U+FFFD"
EXT="U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0300-036F,U+1D00-1DBF,U+1E00-1EFF,U+2020,U+20A0-20AB,U+20AD-20C0,U+2113,U+2C60-2C7F,U+A720-A7FF"
CYRILLIC="U+0301,U+0400-045F,U+0460-052F,U+0490-0491,U+04B0-04B1,U+1C80-1C88,U+2116,U+2DE0-2DFF,U+A640-A69F,U+FE2E-FE2F"
for style in Regular Italic Semibold Bold; do
  for part in latin:$LATIN ext:$EXT cyrillic:$CYRILLIC; do
    name=${part%%:*}
    range=${part#*:}
    python3 -m fontTools.subset "public/fonts/Lato-$style.woff2" --unicodes="$range" --layout-features='*' \
      --no-hinting --flavor=woff2 --output-file="public/fonts/Lato-$style-$name.woff2"
  done
done
