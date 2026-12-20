#!/usr/bin/env bash
# Original Estação mark: the four audio-level bars from the native header.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p assets
magick -size 1024x1024 xc:none \
  -fill '#176657' -draw 'roundrectangle 24,24 999,999 236,236' \
  -fill '#FFFFFF' \
  -draw 'roundrectangle 240,352 329,671 44,44' \
  -draw 'roundrectangle 392,213 481,810 44,44' \
  -draw 'roundrectangle 544,288 633,735 44,44' \
  -draw 'roundrectangle 696,389 785,634 44,44' \
  -filter Lanczos -resize 256x256 PNG32:assets/estacao-icon.png
magick assets/estacao-icon.png -define icon:auto-resize=256,128,64,48,32,24,16 assets/estacao.ico
# Resource 101 is used by the native windows and Explorer.
llvm-windres -I assets -i assets/estacao.rc -o estacao_windows_amd64.syso -O coff --target=pe-x86-64
