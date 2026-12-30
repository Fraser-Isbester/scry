#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright Authors of K9s
#
# Draws the icon and splash images: the rings of the scry favicon, as a target
# on the terminal's charcoal. Needs ImageMagick. The PNGs are committed, so
# this only has to run when the drawing changes.
set -euo pipefail
cd "$(dirname "$0")/../assets"

# rings <file> <size> <scale percent> <background> <ring> <dot>
rings() {
  local file=$1 size=$2 scale=$3 bg=$4 ring=$5 dot=$6
  local c=$((size / 2))
  local u=$((size * scale / 100))
  local r1=$((u * 40 / 100)) r2=$((u * 25 / 100)) r3=$((u * 10 / 100))
  local w=$((u * 6 / 100))
  convert -size "${size}x${size}" "xc:${bg}" \
    -fill none -strokewidth "$w" \
    -stroke "$ring" -draw "stroke-opacity 0.45 circle $c,$c $((c + r1)),$c" \
    -stroke "$ring" -draw "circle $c,$c $((c + r2)),$c" \
    -stroke none -fill "$dot" -draw "circle $c,$c $((c + r3)),$c" \
    -strip -depth 8 "$file"
}

# iOS rejects an icon with an alpha channel.
rings icon.png 1024 86 '#141414' '#ffc21a' '#ffffff'
convert icon.png -alpha off -depth 8 icon.png
# Android masks the outer third of the foreground away.
rings adaptive-foreground.png 1024 58 none '#ffc21a' '#ffffff'
rings adaptive-monochrome.png 1024 58 none '#ffffff' '#ffffff'
rings splash.png 512 96 none '#ffc21a' '#ffffff'
convert icon.png -resize 48x48 -depth 8 favicon.png
