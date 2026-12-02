#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
root=$PWD
mkdir -p .dev dist
if [[ -x .dev/go/bin/go ]]; then export PATH="$root/.dev/go/bin:$PATH"; fi
export GOCACHE="${GOCACHE:-$root/.dev/gocache}" GOTOOLCHAIN=local GOTELEMETRY=off
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0
export npm_config_cache="${npm_config_cache:-$root/.dev/npm-cache}"
case "${1:-build}" in
  build|test|assets) ;;
  *) echo 'Usage: ./dev-macos.sh [build|test|assets] [--with-word]' >&2; exit 2 ;;
esac
assets=(--public-release)
tag=editorx_public
case "${2:-}" in
  --with-word) assets=(); tag='' ;;
  '') ;;
  *) echo 'Unknown option' >&2; exit 2 ;;
esac
python3 tools/macos-assets.py ${assets[@]+"${assets[@]}"}
case "${1:-build}" in
  assets) exit ;;
  test) exec go test -mod=vendor -tags "$tag" ./... ;;
esac
work=$(mktemp -d "$root/dist/.build-XXXXXXXX")
trap 'rm -rf "$work"' EXIT
app="$work/EditorX.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources"
go build -mod=vendor -tags "$tag" -trimpath -ldflags '-s -w' -o "$app/MacOS/EditorX" ./cmd/editorx
version=$(sed -n 's/^const Number = "\(.*\)"/\1/p' internal/version/version.go)
python3 - "$app" "$version" <<'PY'
import plistlib, sys
from pathlib import Path
app = Path(sys.argv[1])
types = "txt log md markdown json jsonl ndjson xml xhtml html htm yaml yml properties ini toml env cfg conf csv tsv go js ts jsx tsx vue css scss less svg java py sql ps1 c cpp h hpp cs rs sh bat cmd docx xlsx pdf xmind png jpg jpeg gif bmp webp tif tiff".split()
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
cp vendor/github.com/mattn/go-sqlite3/LICENSE "$app/Resources/Licenses/go-sqlite3.txt"
cp internal/editor/assets/ai-providers/LICENSE.txt "$app/Resources/Licenses/AI-PROVIDERS.txt"
cp internal/editor/assets/ai-providers/DBX-LICENSE.txt "$app/Resources/Licenses/"
cp internal/editor/assets/terminal/*LICENSE.txt "$app/Resources/Licenses/"
cp vendor/github.com/vivaui/viva/{LICENSE,NOTICE,THIRD_PARTY_NOTICES.md} "$app/Resources/Licenses/"
folder=office-public
if [[ -z "$tag" ]]; then folder=office; fi
notice="internal/editor/assets/$folder/packed/THIRD-PARTY-NOTICES.txt"
if [[ -e "$notice.gz" ]]; then gzip -dc "$notice.gz" > "$app/Resources/THIRD-PARTY-NOTICES.txt"; else cp "$notice" "$app/Resources/"; fi
codesign --force --sign - "$work/EditorX.app"
codesign --verify --strict "$work/EditorX.app"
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
echo "$root/dist/EditorX.app"
