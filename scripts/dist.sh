#!/usr/bin/env bash
# Gera os pacotes de release em dist/. Usado pelo workflow de release e
# localmente (`make dist`).
#
#   VERSION=0.1.0 scripts/dist.sh frontend          bindings + frontend (uma vez)
#   VERSION=0.1.0 scripts/dist.sh linux             binário, DEB, RPM e AppImage da arquitetura da máquina
#   VERSION=0.1.0 scripts/dist.sh windows amd64     portable .zip (cross-compile, sem CGO)
#   VERSION=0.1.0 scripts/dist.sh darwin            .app universal + DMG (só no macOS)
#   scripts/dist.sh sums                            SHA256SUMS de dist/
#
# Reprodutível: -trimpath, -buildvcs=false, -buildid= e datas de
# SOURCE_DATE_EPOCH (padrão: data do último commit).
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$PWD
DIST=$ROOT/dist
APP=etcd-studio
ID=com.cesarmenegatti.etcdstudio

target=${1:?alvo: frontend | linux | windows <arch> | darwin | sums}
VERSION=${VERSION:-}
VERSION=${VERSION#v}
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || date +%s)}
export TZ=UTC
mkdir -p "$DIST"

need_version() {
	[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || { echo "VERSION inválida: '$VERSION'" >&2; exit 2; }
}

ldflags() { echo "-s -w -buildid= -X main.version=$VERSION $*"; }

gobuild() { # saída, ldflags extras
	go build -tags production -trimpath -buildvcs=false -ldflags "$(ldflags "${@:2}")" -o "$1" .
}

linux_arch() { case $1 in amd64) echo x86_64 ;; arm64) echo aarch64 ;; *) echo "$1" ;; esac; }

case $target in
frontend)
	wails3 generate bindings -clean=true -ts -i
	(cd frontend && npm ci && npm run build)
	;;

linux)
	need_version
	export GOARCH=${GOARCH:-$(go env GOARCH)}
	export CGO_ENABLED=1
	gobuild bin/$APP
	./bin/$APP --version | grep -q "$VERSION"
	# DEB e RPM (nfpm lê VERSION e GOARCH do ambiente)
	for fmt in deb rpm; do
		wails3 tool package -name $APP -format $fmt -config build/linux/nfpm/nfpm.yaml -out "$DIST" >/dev/null
	done
	mv "$DIST/$APP.deb" "$DIST/${APP}_${VERSION}_${GOARCH}.deb"
	mv "$DIST/$APP.rpm" "$DIST/${APP}-${VERSION}-1.$(linux_arch "$GOARCH").rpm"
	# AppImage (baixa o linuxdeploy na primeira vez)
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	cp build/linux/icons/256.png "$work/$ID.png"
	mkdir -p "$work/out"
	wails3 generate appimage -binary bin/$APP -icon "$work/$ID.png" \
		-desktopfile build/linux/$ID.desktop -builddir "$work" -outputdir "$work/out" 2>&1 | tr '\r' '\n' | grep -E 'rror|AppImage created' | tail -3
	mv "$work"/out/*.AppImage "$DIST/${APP}_${VERSION}_linux_$(linux_arch "$GOARCH").AppImage"
	;;

windows)
	need_version
	arch=${2:?arquitetura: amd64 | arm64}
	work=$(mktemp -d)
	trap 'rm -rf "$work" rsrc_windows_*.syso' EXIT
	sed "s/0\.1\.0/$VERSION/g" build/windows/info.json >"$work/info.json"
	wails3 generate syso -arch "$arch" -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest \
		-info "$work/info.json" -out "rsrc_windows_$arch.syso" >/dev/null
	GOOS=windows GOARCH=$arch CGO_ENABLED=0 gobuild "$work/$APP.exe" -H windowsgui
	rm -f rsrc_windows_*.syso
	name=${APP}_${VERSION}_windows_${arch}_portable
	go run ./cmd/mkzip -o "$DIST/$name.zip" -root "$name" -mtime "$SOURCE_DATE_EPOCH" \
		"$work/$APP.exe=$APP.exe" build/windows/portable.txt=portable.txt LICENSE=LICENSE.txt
	;;

darwin)
	need_version
	[[ $(uname) == Darwin ]] || { echo "DMG só no macOS" >&2; exit 2; }
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0
	GOARCH=amd64 CGO_CFLAGS="-arch x86_64" CGO_LDFLAGS="-arch x86_64" gobuild "$work/amd64"
	GOARCH=arm64 CGO_CFLAGS="-arch arm64" CGO_LDFLAGS="-arch arm64" gobuild "$work/arm64"
	app="$work/dmg/ETCD Studio.app"
	mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
	lipo -create -output "$app/Contents/MacOS/$APP" "$work/amd64" "$work/arm64"
	sed "s/__VERSION__/$VERSION/g" build/darwin/Info.plist >"$app/Contents/Info.plist"
	cp build/darwin/icons.icns "$app/Contents/Resources/icons.icns"
	[[ -f build/darwin/Assets.car ]] && cp build/darwin/Assets.car "$app/Contents/Resources/"
	# assinatura ad-hoc: sem ela o binário arm64 não abre (não substitui a da Apple)
	codesign --force --deep --sign - "$app"
	ln -s /Applications "$work/dmg/Applications"
	hdiutil create -volname "ETCD Studio" -srcfolder "$work/dmg" -ov -format UDZO \
		"$DIST/${APP}_${VERSION}_macos_universal.dmg" >/dev/null
	;;

sums)
	(cd "$DIST" && find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\n' | LC_ALL=C sort | xargs sha256sum >SHA256SUMS)
	cat "$DIST/SHA256SUMS"
	;;

*)
	echo "alvo desconhecido: $target" >&2
	exit 2
	;;
esac
