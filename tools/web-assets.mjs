// Prepare embedded assets on Windows or macOS using the locked office-ui dependencies.
import { copyFile, lstat, mkdir, mkdtemp, readdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { basename, dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const project = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const frontend = join(project, "office-ui");
const assets = join(project, "internal/editor/assets");
const dev = join(project, ".dev");
const args = process.argv.slice(2);
if (args.some((arg) => !["--public-release", "--target=darwin", "--target=windows"].includes(arg))) {
  throw new Error("Usage: node tools/web-assets.mjs [--public-release] [--target=darwin|--target=windows]");
}
const publicRelease = args.includes("--public-release");
const destination = join(assets, publicRelease ? "office-public" : "office");
await mkdir(dev, { recursive: true });
const stage = await mkdtemp(join(dev, "office-web-stage-"));
const backup = stage + "-previous";
let previous = false;

async function removeStage(path) {
  if (dirname(resolve(path)) !== dev || (await lstat(path)).isSymbolicLink()) {
    throw new Error("Unexpected web asset staging directory: " + path);
  }
  await rm(path, { recursive: true });
}

try {
  const build = spawnSync(process.execPath, ["build.mjs", stage, ...args], {
    cwd: frontend,
    stdio: "inherit",
  });
  if (build.error) throw build.error;
  if (build.status !== 0) throw new Error("Web asset build failed. Run npm --prefix office-ui ci first.");
  for (const name of ["main.js", "xlsx.html", "pdf.html", "excalidraw/index.html", "pdf-resources/pdf.worker.min.mjs", "THIRD-PARTY-NOTICES.txt"]) {
    if (!(await lstat(join(stage, name))).isFile()) throw new Error("Missing web asset: " + name);
  }

  const packed = join(stage, "packed");
  const entries = await readdir(stage, { recursive: true, withFileTypes: true });
  await mkdir(packed);
  for (const entry of entries) {
    if (!entry.isFile()) continue;
    const source = join(entry.parentPath, entry.name);
    const name = relative(stage, source);
    if (name.split(/[\\/]/).some((part) => /^[._]/.test(part))) continue;
    const target = join(packed, name);
    await mkdir(dirname(target), { recursive: true });
    const bytes = await readFile(source);
    if (bytes.length >= 1024 && !name.endsWith(".html")) {
      const compressed = gzipSync(bytes, { level: 9 });
      if (compressed.length < bytes.length) {
        await writeFile(target + ".gz", compressed);
        continue;
      }
    }
    await copyFile(source, target);
  }

  const shared = join(assets, "compressed");
  await mkdir(shared, { recursive: true });
  for (const name of ["terminal/xterm.js", "terminal/xterm.css", "terminal/terminal.js", "terminal/addon-fit.js", "locales/en.json", "xmind-preview.html"]) {
    const compressed = gzipSync(await readFile(join(assets, name)), { level: 9 });
    const temporary = join(stage, basename(name) + ".gz");
    await writeFile(temporary, compressed);
    await rename(temporary, join(shared, basename(temporary)));
  }
  const existing = await lstat(destination).catch((error) => {
    if (error.code !== "ENOENT") throw error;
    return null;
  });
  if (existing) {
    if (!existing.isDirectory() || existing.isSymbolicLink()) throw new Error("Unexpected installed web asset directory.");
    await rename(destination, backup);
    previous = true;
  }
  try {
    await rename(stage, destination);
  } catch (error) {
    if (previous) await rename(backup, destination);
    previous = false;
    throw error;
  }
} catch (error) {
  await removeStage(stage).catch((cleanup) => {
    if (cleanup.code !== "ENOENT") console.error(cleanup.message);
  });
  throw error;
}
if (previous) await removeStage(backup);
console.log("Prepared " + relative(project, destination) + " and shared embedded assets.");
