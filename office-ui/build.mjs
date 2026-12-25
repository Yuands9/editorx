import { build } from "esbuild";
import { mkdir, copyFile, readFile, writeFile, cp, readdir } from "node:fs/promises";
import { basename, join, resolve } from "node:path";
const output = resolve(process.argv[2] ?? "../internal/editor/assets/office");
const publicRelease = process.argv.includes("--public-release");
const target = process.argv.find((arg) => arg.startsWith("--target="))?.slice(9) ??
  (process.platform === "darwin" ? "darwin" : "windows");
if (!["darwin", "windows"].includes(target)) throw new Error("Unknown web asset target: " + target);
const webkit = target === "darwin";
const entryPoints = ["src/main.js", "src/xlsx.js", "src/pdf.js"];
async function shareHyphenationPatterns() {
  // Share identical rule strings and keep each language's exceptions in its own module.
  const root = resolve("node_modules/@univerjs/engine-render/lib/es");
  const files = new Map();
  const occurrences = new Map();
  for (const name of (await readdir(root)).filter((name) => name.endsWith(".js"))) {
    const path = join(root, name);
    const source = await readFile(path, "utf8");
    if (!source.startsWith("// src/components/docs/layout/hyphenation/patterns/")) continue;
    const lines = source.split("\n");
    files.set(path, lines);
    for (const line of new Set(lines)) {
      if (line.length < 4096 || !line.startsWith('\t"') || !line.endsWith('",')) continue;
      try {
        if (typeof JSON.parse(line.trim().slice(0, -1)) !== "string") continue;
      } catch {
        continue;
      }
      occurrences.set(line, (occurrences.get(line) ?? 0) + 1);
    }
  }
  const shared = new Map();
  for (const [line, count] of occurrences) {
    if (count > 1) shared.set(line, "pattern" + shared.size);
  }
  return {
    name: "share-hyphenation-patterns",
    setup(builder) {
      builder.onResolve({ filter: /^editorx:hyphenation$/ }, () => ({ path: "patterns", namespace: "editorx-hyphenation" }));
      builder.onLoad({ filter: /.*/, namespace: "editorx-hyphenation" }, () => ({
        contents: Array.from(shared, ([line, key]) => "export const " + key + " = " + line.trim().slice(0, -1) + ";").join("\n"),
      }));
      builder.onLoad({ filter: /[\\/]engine-render[\\/]lib[\\/]es[\\/][^\\/]+\.js$/ }, ({ path }) => {
        const lines = files.get(path);
        if (!lines) return;
        const imports = new Set(lines.map((line) => shared.get(line)).filter(Boolean));
        if (!imports.size) return;
        const source = lines.map((line) => shared.has(line) ? "\t" + shared.get(line) + "," : line).join("\n");
        return { contents: 'import { ' + Array.from(imports).join(", ") + ' } from "editorx:hyphenation";\n' + source };
      });
    },
  };
}

await mkdir(output, { recursive: true });
const pdfCompatibility = webkit ? { "pdfjs-dist": "pdfjs-dist/legacy" } : {};
const bundle = { metafile: true, bundle: true, format: "esm", splitting: true, minify: true, target: webkit ? "safari16.6" : "chrome120", loader: { ".woff2": "file", ".woff": "file", ".ttf": "file", ".png": "file", ".gif": "file", ".svg": "file" }, assetNames: "assets/[name]-[hash]", legalComments: "external", logLevel: "info" };
const { metafile } = await build({ ...bundle, entryPoints, outdir: output, alias: pdfCompatibility, plugins: [await shareHyphenationPatterns()] });
function preloadViewerChunk(entry, chunk) {
  const output = Object.values(metafile.outputs).find((file) => file.entryPoint === "src/" + entry + ".js");
  const module = output?.imports.find((item) => item.kind === "dynamic-import" && basename(item.path).startsWith(chunk));
  return module ? '<link rel="modulepreload" href="' + basename(module.path) + '">' : "";
}
const template = await readFile("src/index.html", "utf8");
const xlsxPage = template.replaceAll("Ctrl+S", webkit ? "⌘S" : "Ctrl+S").replace("</head>", '<link rel="modulepreload" href="xlsx.js"><link rel="stylesheet" href="xlsx.css"></head>');
await writeFile(join(output, "xlsx.html"), xlsxPage);
const pdfPage = await readFile("src/pdf.html", "utf8");
await writeFile(join(output, "pdf.html"), pdfPage.replace("</head>", preloadViewerChunk("pdf", "pdf_viewer-") + "</head>"));
const excalidrawPackage = "node_modules/@excalidraw/excalidraw";
const drawingOutput = join(output, "excalidraw");
const drawing = await build({ ...bundle, conditions: ["production"], entryPoints: ["src/excalidraw.js"], outdir: drawingOutput });
await copyFile("src/excalidraw.html", join(drawingOutput, "index.html"));
await copyFile("src/excalidraw-bootstrap.js", join(drawingOutput, "bootstrap.js"));
await cp(join(excalidrawPackage, "dist/prod/fonts"), join(drawingOutput, "fonts"), { recursive: true });
const pdfPackage = "node_modules/pdfjs-dist";
const pdfResources = join(output, "pdf-resources");
await mkdir(pdfResources, { recursive: true });
await copyFile(join(pdfPackage, webkit ? "legacy/build/pdf.worker.min.mjs" : "build/pdf.worker.min.mjs"), join(pdfResources, "pdf.worker.min.mjs"));
for (const directory of ["cmaps", "iccs", "standard_fonts", "wasm"]) {
  await cp(join(pdfPackage, directory), join(pdfResources, directory), { recursive: true });
}
await cp(join(pdfPackage, "web/images"), join(pdfResources, "images"), { recursive: true });
const notices = ["Bundled document viewing and editing components. Full component notices are retained below.\n"];
const officeLicenses = [["Univer", "@univerjs/core/LICENSE"], ["PDF.js", "pdfjs-dist/LICENSE"], ["Excalidraw", "src/excalidraw-LICENSE.txt"]];
for (const [name, file] of officeLicenses) {
  notices.push(`
## ${name}
` + await readFile(file.startsWith("src/") ? file : `node_modules/${file}`, "utf8"));
}
if (publicRelease) {
  notices.unshift("EditorX uses a modified copy of Viva. Source and patches: https://github.com/Yuands9/editorx\n");
  const files = new Set(["../LICENSE", "../internal/todox/todo/pinyin-LICENSE.txt"]);
  const licenseName = /^(?:licen[cs]e|copying|notice|third[-_ ]party[-_ ](?:notices|licenses))(?:[._-].*)?$/i;
  const directories = new Set([pdfPackage, join(pdfPackage, "cmaps"), join(pdfPackage, "iccs"),
    join(pdfPackage, "standard_fonts"), join(pdfPackage, "wasm")]);
  for (const input of [...Object.keys(metafile.inputs), ...Object.keys(drawing.metafile.inputs)]) {
    const packagePath = input.match(/^.*node_modules\/(?:@[^/]+\/)?[^/]+(?=\/)/)?.[0];
    if (packagePath) {
      directories.add(packagePath);
    }
  }
  for (const directory of directories) {
    for (const item of await readdir(directory, { withFileTypes: true })) {
      if (item.isFile() && licenseName.test(item.name)) {
        files.add(join(directory, item.name));
      }
    }
  }
  for (const directory of ["../vendor", "../internal/editor/assets/terminal", "../internal/editor/assets/ai-providers", output]) {
    for (const item of await readdir(directory, { withFileTypes: true, recursive: true })) {
      if (item.isFile() && (licenseName.test(item.name) || /(?:[-.]LICENSE|\.LEGAL)\.txt$/i.test(item.name))) {
        files.add(join(item.parentPath, item.name));
      }
    }
  }
  for (const file of Array.from(files).sort()) {
    const noticePath = (file.startsWith(output) ? basename(file) : file).replaceAll("\\", "/");
    const text = await readFile(file, "utf8");
    // A Windows checkout can contain CRLF in repository notices. Keep the component digest stable.
    notices.push("\n## " + noticePath + "\n" + (noticePath.startsWith("../") ? text.replaceAll("\r\n", "\n") : text));
  }
}
await writeFile(join(output, "THIRD-PARTY-NOTICES.txt"), notices.join("\n"));
const outputs = new Map(Object.entries(metafile.outputs).map(([name, info]) => [resolve(name), info]));
function viewerFiles(entries, page) {
  const included = new Set([page, "THIRD-PARTY-NOTICES.txt"]);
  function visit(name) {
    const relative = name.slice(output.length + 1).replaceAll("\\", "/");
    if (included.has(relative)) return;
    const info = outputs.get(name);
    if (!info) throw new Error("Missing viewer build output: " + name);
    included.add(relative);
    if (info.cssBundle) visit(resolve(info.cssBundle));
    for (const imported of info.imports) {
      if (!imported.external) visit(resolve(imported.path));
    }
  }
  for (const [name, info] of outputs) {
    if (entries.includes(info.entryPoint)) visit(name);
  }
  return [...included].sort();
}
const excelFiles = viewerFiles(["src/main.js", "src/xlsx.js"], "xlsx.html");
const pdfFiles = viewerFiles(["src/pdf.js"], "pdf.html");
for (const entry of await readdir(pdfResources, { withFileTypes: true, recursive: true })) {
  if (entry.isFile()) {
    pdfFiles.push(join(entry.parentPath, entry.name).slice(output.length + 1).replaceAll("\\", "/"));
  }
}
await writeFile(join(output, ".document-components.json"), JSON.stringify({excel: excelFiles, pdf: pdfFiles.sort()}));
await writeFile(join(output, ".web-target"), target);
