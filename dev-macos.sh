#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
root=$PWD
mkdir -p .dev dist
if [[ -x .dev/go/bin/go ]]; then export PATH="$root/.dev/go/bin:$PATH"; fi
export GOCACHE="${GOCACHE:-$root/.dev/gocache}" GOTOOLCHAIN=local GOTELEMETRY=off
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0
export npm_config_cache="${npm_config_cache:-$root/.dev/npm-cache}"
action=${1:-build}
case "$action" in
  build|release|test|assets) ;;
  *) echo 'Usage: ./dev-macos.sh [build|release [amd64|arm64]|test|assets]' >&2; exit 2 ;;
esac
requested_arch=${2:-}
if [[ $# -gt 2 || ( $# -gt 1 && "$action" != release ) ]]; then
    echo 'Only release accepts an architecture' >&2
    exit 2
fi
case "$requested_arch" in
    ''|amd64|arm64) ;;
    *) echo 'Choose macOS amd64 or arm64.' >&2; exit 2 ;;
esac
python3 tools/macos-assets.py --public-release
case "$action" in
  assets) exit ;;
  test) exec go test -mod=vendor -tags editorx_public ./... ;;
esac
work=$(mktemp -d "$root/dist/.build-XXXXXXXX")
trap 'rm -rf "$work"' EXIT
app="$work/EditorX.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources"
build_flags=(-mod=vendor -tags editorx_public -trimpath)
linker="-s -w -X github.com/Yuands9/editorx/internal/version.BuildDate=$(date -u +%F)"
version=$(sed -n 's/^const Number = "\(.*\)"/\1/p' internal/version/version.go)
python3 - "$app" "$version" <<'PY'
import plistlib, sys
from pathlib import Path
app = Path(sys.argv[1])
types = "txt log md markdown json jsonl ndjson xml xhtml html htm yaml yml properties ini toml env cfg conf csv tsv go js ts jsx tsx vue css scss less svg java py sql ps1 c cpp h hpp cs rs sh bat cmd xlsx pdf xmind drawio dio png jpg jpeg gif bmp webp tif tiff avif".split()
plist = dict(CFBundleName="EditorX", CFBundleDisplayName="EditorX", CFBundleIdentifier="com.github.yuands9.editorx",
             CFBundleExecutable="EditorX", CFBundlePackageType="APPL", CFBundleIconFile="EditorX.icns",
             CFBundleShortVersionString=sys.argv[2], CFBundleVersion=sys.argv[2], LSMinimumSystemVersion="13.0",
             NSHighResolutionCapable=True, CFBundleDevelopmentRegion="zh_CN",
             CFBundleDocumentTypes=[dict(CFBundleTypeName="EditorX Document", CFBundleTypeRole="Editor",
                                         LSHandlerRank="Alternate", CFBundleTypeExtensions=types)])
(app / "Info.plist").write_bytes(plistlib.dumps(plist))
PY
# AppKit accepts PNG-backed ICNS elements directly, including Retina sizes.
python3 - "$app/Resources/EditorX.icns" <<'PYICON'
import struct, sys, subprocess, tempfile
from pathlib import Path
with tempfile.TemporaryDirectory() as tmp:
    elements = []
    for size, kind in [(128,b"ic07"),(256,b"ic08"),(512,b"ic09")]:
        source = Path("internal/editor/assets/icon.png")
        if size < 512:
            target = Path(tmp) / f"{size}.png"
            subprocess.run(["sips","-z",str(size),str(size),str(source),"--out",str(target)],check=True,stdout=subprocess.DEVNULL)
            source = target
        data = source.read_bytes()
        elements.append(struct.pack(">4sI",kind,len(data)+8)+data)
    data = b"".join(elements)
    Path(sys.argv[1]).write_bytes(struct.pack(">4sI",b"icns",len(data)+8)+data)
PYICON
cp LICENSE "$app/Resources/"
mkdir -p "$app/Resources/Licenses"
cp internal/todox/todo/pinyin-LICENSE.txt "$app/Resources/Licenses/TodoX-pinyin.txt"
cp vendor/github.com/mattn/go-sqlite3/LICENSE "$app/Resources/Licenses/go-sqlite3.txt"
cp internal/editor/assets/ai-providers/LICENSE.txt "$app/Resources/Licenses/AI-PROVIDERS.txt"
cp internal/editor/assets/ai-providers/DBX-LICENSE.txt "$app/Resources/Licenses/"
cp internal/editor/assets/terminal/*LICENSE.txt "$app/Resources/Licenses/"
cp vendor/github.com/vivaui/viva/{LICENSE,NOTICE,THIRD_PARTY_NOTICES.md} "$app/Resources/Licenses/"
for file in internal/markdownoutput/{NOTICE,LICENSE} internal/markdownoutput/exportpdf/font/OFL.txt \
    vendor/github.com/go-pdf/fpdf/LICENSE vendor/github.com/yuin/goldmark/LICENSE \
    vendor/github.com/klauspost/compress/LICENSE; do
    printf '\n%s\n\n' "$file"
    cat "$file"
done > "$app/Resources/MARKDOWN-THIRD-PARTY-NOTICES.txt"
notice="internal/editor/assets/office-public/packed/THIRD-PARTY-NOTICES.txt"
if [[ -e "$notice.gz" ]]; then gzip -dc "$notice.gz" > "$app/Resources/THIRD-PARTY-NOTICES.txt"; else cp "$notice" "$app/Resources/"; fi
for module in github.com/dlclark/regexp2/v2 github.com/dop251/goja github.com/go-sourcemap/sourcemap github.com/google/pprof; do
    printf '\n%s/LICENSE\n\n' "$module"
    cat "vendor/$module/LICENSE"
done >> "$app/Resources/THIRD-PARTY-NOTICES.txt"
build_arch=$(go env GOARCH)
architectures=("$build_arch")
if [[ -n "$requested_arch" ]]; then
    architectures=("$requested_arch")
elif [[ "$action" == release ]]; then
    # Keep the native application in dist when building both ZIPs.
    if [[ "$build_arch" == amd64 ]]; then architectures=(arm64 amd64); else architectures=(amd64 arm64); fi
fi
runtime_out="$work"
if [[ "$action" == build ]]; then runtime_out="$app/Resources/document-components"; fi
mkdir -p "$runtime_out"
ctool_assets=$(node tools/ctool-assets.mjs)
ctool_manifest=$(go run -mod=vendor ./tools/document-components --ctool "$ctool_assets" "$runtime_out")
drawio_assets=$(node tools/drawio-assets.mjs)
drawio_manifest=$(go run -mod=vendor ./tools/document-components --drawio "$drawio_assets" "$runtime_out")
for arch in "${architectures[@]}"; do
    GOARCH=$arch CGO_ENABLED=0 go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w' -o "$work/extension-host" ./cmd/editorx-extension-host
    codesign --force --sign - "$work/extension-host"
    runtime_manifest=$(go run -mod=vendor ./tools/document-components --runtime "$work/extension-host" "$runtime_out" "darwin-$arch")
    GOARCH=$arch go build "${build_flags[@]}" -ldflags "$linker -X github.com/Yuands9/editorx/internal/editor.extensionHostManifest=$runtime_manifest -X github.com/Yuands9/editorx/internal/editor.ctoolComponentManifest=$ctool_manifest -X github.com/Yuands9/editorx/internal/editor.drawioComponentManifest=$drawio_manifest" -o "$app/MacOS/EditorX" ./cmd/editorx
    codesign --force --sign - "$work/EditorX.app"
    codesign --verify --strict "$work/EditorX.app"
    if [[ "$action" == release ]]; then
        mach_arch=$arch
        if [[ "$arch" == amd64 ]]; then mach_arch=x86_64; fi
        if [[ "$(lipo -archs "$app/MacOS/EditorX")" != "$mach_arch" ]]; then
            echo "Unexpected architecture for EditorX-macos-$arch.zip" >&2
            exit 1
        fi
        ditto --norsrc --noextattr -c -k --keepParent "$work/EditorX.app" "$work/EditorX-macos-$arch.zip"
    fi
done
# Publish the complete signed bundle in one rename. With an existing bundle
# the old version moves into the staging directory for the EXIT trap.
python3 - "$work/EditorX.app" dist/EditorX.app <<'PUBLISH'
import ctypes
import errno
import os
import sys

source, destination = map(os.fsencode, sys.argv[1:])
try:
    os.rename(source, destination)
except OSError as error:
    if error.errno not in (errno.ENOTEMPTY, errno.EEXIST):
        raise
    rename = ctypes.CDLL(None, use_errno=True).renamex_np
    rename.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint]
    if rename(source, destination, 0x2):  # RENAME_SWAP in sys/stdio.h
        code = ctypes.get_errno()
        raise OSError(code, os.strerror(code), os.fsdecode(destination))
PUBLISH
if [[ "$action" == release ]]; then
    mv -f "$work"/EditorX-component-ctool-*.zip dist/
    mv -f "$work"/EditorX-component-drawio-*.zip dist/
    for arch in "${architectures[@]}"; do
        mv -f "$work/EditorX-macos-$arch.zip" "dist/EditorX-macos-$arch.zip"
        mv -f "$work"/EditorX-component-extension-host-darwin-"$arch"-*.zip dist/
    done
fi
echo "$root/dist/EditorX.app"
