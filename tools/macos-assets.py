"""Prepare the same embedded Office and shared assets used by the Windows build."""
import argparse
import gzip
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1]
assets = root / "internal/editor/assets"
frontend = root / "office-ui"
parser = argparse.ArgumentParser()
parser.add_argument("--public-release", action="store_true")
parser.add_argument("--target", choices=["darwin", "windows"], default="darwin")
options = parser.parse_args()
public = options.public_release
office = assets / ("office-public" if public else "office")
compressed = assets / "compressed"
compressed.mkdir(exist_ok=True)
for name in ("terminal/xterm.js", "terminal/xterm.css", "terminal/terminal.js", "terminal/addon-fit.js",
             "locales/en.json", "xmind-preview.html"):
    source = assets / name
    target = compressed / (source.name + ".gz")
    if not target.exists() or source.stat().st_mtime_ns > target.stat().st_mtime_ns:
        target.write_bytes(gzip.compress(source.read_bytes(), compresslevel=9, mtime=0))

digest = hashlib.sha256(options.target.encode())
for source in sorted([*frontend.joinpath("src").rglob("*"), frontend / "build.mjs",
                       frontend / "package.json", frontend / "package-lock.json", Path(__file__),
                       root / "internal/todox/todo/pinyin-LICENSE.txt"]):
    if source.is_file():
        digest.update(source.read_bytes())
stamp = office / ".build-hash"
if stamp.exists() and stamp.read_text() == digest.hexdigest() and (office / "packed/pdf.html").exists():
    raise SystemExit(0)

lock_hash = hashlib.sha256((frontend / "package-lock.json").read_bytes()).hexdigest()
installed = frontend / "node_modules/.editorx-package-lock"
if not installed.exists() or installed.read_text() != lock_hash or not (frontend / "node_modules/esbuild/package.json").exists():
    npm = shutil.which("npm")
    args = [npm] if npm else ["node", str(root / ".dev/npm/bin/npm-cli.js")]
    subprocess.run([*args, "ci", "--prefer-offline", "--no-audit", "--no-fund"], cwd=frontend, check=True)
    installed.write_text(lock_hash)
office.mkdir(exist_ok=True)
with tempfile.TemporaryDirectory(dir=office) as staging:
    raw = Path(staging) / "web"
    packed = Path(staging) / "packed"
    subprocess.run(["node", "build.mjs", str(raw), "--target=" + options.target, *(["--public-release"] if public else [])],
                   cwd=frontend, check=True)
    for source in raw.rglob("*"):
        relative = source.relative_to(raw)
        if not source.is_file() or any(part.startswith((".", "_")) for part in relative.parts):
            continue
        target = packed / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        if source.suffix != ".html" and source.stat().st_size >= 1024:
            compressed_data = gzip.compress(source.read_bytes(), compresslevel=9, mtime=0)
            if len(compressed_data) < source.stat().st_size:
                target.with_name(target.name + ".gz").write_bytes(compressed_data)
                continue
        shutil.copyfile(source, target)
    if (office / "packed").exists():
        os.rename(office / "packed", Path(staging) / "previous")
    try:
        os.rename(packed, office / "packed")
    except OSError:
        if (Path(staging) / "previous").exists():
            os.rename(Path(staging) / "previous", office / "packed")
        raise
    stamp.write_text(digest.hexdigest())
