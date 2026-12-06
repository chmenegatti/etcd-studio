#!/usr/bin/env bash
# Gera todos os ícones do app a partir de build/appicon.svg (a marca do app).
# Precisa de Google Chrome (renderiza o SVG), ImageMagick e wails3.
#   build/appicon.png            1024 px (bandeja, base dos demais)
#   build/linux/icons/*.png      128, 256 e 512 (DEB, RPM, AppImage, Flatpak)
#   build/windows/icon.ico       16 a 256
#   build/darwin/icons.icns      grade da Apple (quadrado de 824 px em 1024, com sombra)
#   build/darwin/dmg-file-icon.* o mesmo, para o arquivo .dmg
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
chrome=${CHROME:-google-chrome}

render() { # svg png
	"$chrome" --headless --disable-gpu --no-sandbox --hide-scrollbars --default-background-color=00000000 \
		--window-size=1024,1024 --screenshot="$2" "file://$PWD/$1" >/dev/null 2>&1
}

render build/appicon.svg build/appicon.png
for s in 128 256 512; do
	magick build/appicon.png -filter Lanczos -resize ${s}x$s -strip build/linux/icons/$s.png
done

# macOS: conteúdo em 824/1024 com sombra suave, como os ícones do sistema
magick build/appicon.png -resize 896x896 \
	\( +clone -background black -shadow 40x18+0+14 \) +swap -background none -layers merge +repage \
	-gravity center -extent 1024x1024 -strip "$tmp/mac.png"

wails3 generate icons -input build/appicon.png -windowsfilename build/windows/icon.ico \
	-macfilename "$tmp/unused.icns" >/dev/null
wails3 generate icons -input "$tmp/mac.png" -macfilename build/darwin/icons.icns \
	-windowsfilename "$tmp/unused.ico" >/dev/null
cp build/darwin/icons.icns build/darwin/dmg-file-icon.icns
cp "$tmp/mac.png" build/darwin/dmg-file-icon.png
echo "ícones gerados a partir de build/appicon.svg"
