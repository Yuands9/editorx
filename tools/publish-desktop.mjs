import { execFile, execFileSync } from "node:child_process";
import { promisify } from "node:util";
import { createHash } from "node:crypto";
import { createReadStream } from "node:fs";
import { readdir, readFile } from "node:fs/promises";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const githubRepo = "Yuands9/editorx";
const githubAPI = `repos/${githubRepo}/releases`;
const githubWeb = `https://github.com/${githubRepo}`;
const cnbWeb = "https://cnb.cool/yuands9/editorx";
const cnbAPI = "https://api.cnb.cool/yuands9/editorx/-/releases";
const platforms = {
  "windows-amd64": ["EditorX.exe", "EditorX-Setup-x64.exe"],
  "windows-arm64": ["EditorX-arm64.exe", "EditorX-Setup-arm64.exe"],
  "macos-amd64": ["EditorX-macos-amd64.zip"],
  "macos-arm64": ["EditorX-macos-arm64.zip"],
};

export async function stageAssets(directory, selected) {
  const application = new Map();
  const components = new Map();
  for (const platform of selected) {
    if (!Object.hasOwn(platforms, platform)) throw new Error("Unknown release platform");
    const packages = platforms[platform];
    const windows = platform.startsWith("windows-");
    const folder = join(directory, "editorx-" + platform);
    const entries = await readdir(folder, { withFileTypes: true });
    if (entries.some(entry => !entry.isFile())) throw new Error(`Unexpected directory or link in ${platform}`);
    const names = entries.map(entry => entry.name).sort();
    const runtime = "extension-host-" + platform.replace(/^macos-/, "darwin-");
    const kinds = ["ctool", "drawio", runtime];
    if (windows) kinds.push("excalidraw", "excel", "pdf-font", "pdf-preview");
    if (platform === "windows-amd64") kinds.push("theia-windows-amd64");
    for (const kind of kinds) {
      if (names.filter(name => name.startsWith(`EditorX-component-${kind}-`)).length !== 1) {
        throw new Error(`${platform} must contain one ${kind} component`);
      }
    }
    for (const name of packages) {
      if (!names.includes(name)) throw new Error(`${platform} is missing ${name}`);
    }
    const delta = new RegExp(`^${packages[0].replace(/\.exe$/, "")}-update-[0-9a-f]{64}\\.delta$`);
    if (windows && names.filter(name => delta.test(name)).length !== 2) {
      throw new Error(`${platform} must contain two incremental updates`);
    }
    for (const name of names) {
      const component = /^EditorX-component-([a-z0-9-]+)-([0-9a-f]{16})\.zip$/.exec(name);
      const incremental = windows && delta.test(name);
      if ((!component || !kinds.includes(component[1])) && !incremental && !packages.includes(name)) {
        throw new Error(`Unexpected artifact ${platform}/${name}`);
      }
      const file = join(folder, name);
      const digests = Object.fromEntries(["sha256", "sha1", "md5"].map(algorithm => [algorithm, createHash(algorithm)]));
      let size = 0;
      for await (const chunk of createReadStream(file)) {
        size += chunk.length;
        for (const digest of Object.values(digests)) digest.update(chunk);
      }
      const hashes = Object.fromEntries(Object.entries(digests).map(([algorithm, digest]) => [algorithm, digest.digest("hex")]));
      if (!size || (component && !hashes.sha256.startsWith(component[2]))) {
        throw new Error(`Invalid artifact ${platform}/${name}`);
      }
      const group = component ? components : application;
      const existing = group.get(name);
      if (existing && (existing.size !== size || existing.hashes.sha256 !== hashes.sha256)) {
        throw new Error(`Conflicting copies of ${name}`);
      }
      group.set(name, { name, file, size, hashes });
    }
    for (const asset of application.values()) {
      if (windows && delta.test(asset.name) && asset.size >= application.get(packages[0]).size) {
        throw new Error(`Incremental package is larger than its EXE: ${asset.name}`);
      }
    }
  }
  return { application, components };
}

function gh(endpoint, method = "GET", body) {
  const args = ["api", "--method", method, endpoint];
  if (body !== undefined) args.push("--input", "-");
  return JSON.parse(execFileSync("gh", args, {
    input: body === undefined ? undefined : JSON.stringify(body), encoding: "utf8", timeout: 180_000, maxBuffer: 16 << 20,
  }));
}

async function cnb(endpoint, method = "GET", body) {
  const url = new URL(endpoint, cnbAPI + "/");
  if (url.href !== cnbAPI && !url.href.startsWith(cnbAPI + "/")) throw new Error("Unexpected CNB API URL");
  const headers = {
    Accept: "application/vnd.cnb.api+json",
    "User-Agent": "EditorX-Release",
    Authorization: "Bearer " + process.env.CNB_RELEASE_TOKEN,
  };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const response = await fetch(url, {
    method, redirect: "error", signal: AbortSignal.timeout(45_000),
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    const detail = Number.isInteger(error?.errcode) ? ` (CNB error ${error.errcode})` : "";
    throw new Error(`CNB ${method} returned HTTP ${response.status}${detail}`);
  }
  const data = await response.text();
  return data ? JSON.parse(data) : null;
}

export function verifyAssets(release, expected, complete) {
  const seen = new Set();
  const present = new Set();
  for (const asset of release.assets ?? []) {
    if (seen.has(asset.name) || !knownAsset(asset.name, release.tag_name.startsWith("components-"))) {
      throw new Error(`Unexpected or duplicate attachment ${asset.name}`);
    }
    seen.add(asset.name);
    const file = expected.get(asset.name);
    if (!file) continue;
    const digest = String(asset.digest || asset.hash_value || "").toLowerCase();
    const [algorithm, hash] = digest.includes(":") ? digest.split(":") : [asset.hash_algo || "sha256", digest];
    if (asset.size !== file.size || asset.expired_at ||
        (asset.state && asset.state !== "uploaded") || file.hashes[algorithm.toLowerCase().replaceAll("-", "")] !== hash) {
      throw new Error(`Unexpected attachment ${asset.name} in ${release.tag_name}`);
    }
    present.add(asset.name);
  }
  if (complete && present.size !== expected.size) throw new Error(`Incomplete attachments for ${release.tag_name}`);
  return present;
}

async function uploadCNB(endpoint, asset) {
  const transfer = await cnb(endpoint + "/asset-upload-url", "POST", {
    asset_name: asset.name, size: asset.size, overwrite: false, ttl: 0,
  });
  const upload = new URL(transfer.upload_url);
  if (upload.protocol !== "https:" || upload.username || upload.password ||
      !/(^|\.)(cnb\.cool|myqcloud\.com|tencentcos\.cn)$/.test(upload.hostname)) {
    throw new Error("Unexpected CNB storage destination");
  }
  const confirmation = new URL(transfer.verify_url, cnbAPI);
  if (!confirmation.href.startsWith(endpoint + "/asset-upload-confirmation/")) {
    throw new Error("Unexpected CNB upload confirmation URL");
  }
  const sent = await fetch(upload, {
    method: "PUT", body: createReadStream(asset.file), duplex: "half",
    headers: { "Content-Length": String(asset.size) }, redirect: "error",
    signal: AbortSignal.timeout(transferTimeout(asset, 125_000)),
  });
  await sent.body?.cancel();
  if (!sent.ok) throw new Error(`CNB storage returned HTTP ${sent.status}`);
  await cnb(confirmation.href, "POST");
}

function transferTimeout(asset, timeout) {
  return asset.size >= 128 * 1024 * 1024 ? 480_000 : timeout;
}

const checksumHeader = "\n\n### SHA-256\n\n| 文件 | SHA-256 |\n| --- | --- |\n";
const platformNames = {
  "windows-amd64": "Windows x64", "windows-arm64": "Windows ARM64",
  "macos-amd64": "Intel Mac", "macos-arm64": "Apple 芯片 Mac",
};

function knownAsset(name, component) {
  if (component) return /^EditorX-component-[a-z0-9-]+-[a-f0-9]{16}\.zip$/.test(name);
  return Object.values(platforms).some(files => files.includes(name)) ||
    /^EditorX(?:-arm64)?-update-[a-f0-9]{64}\.delta$/.test(name);
}

function releaseBody(notes, checksums, component) {
  const rows = [...checksums].sort(([a], [b]) => a.localeCompare(b))
    .map(([name, hash]) => `| ${name} | ${hash} |`).join("\n");
  if (component) return notes + checksumHeader + rows;
  const available = Object.keys(platforms).filter(id => platforms[id].every(name => checksums.has(name)));
  return notes + "\n\n当前可下载平台：" + available.map(id => platformNames[id]).join("、") +
    checksumHeader + rows + "\n\n<!-- editorx-platforms:" + available.join(",") + " -->";
}

// Only rows committed after a complete upload are advertised. A failed job may
// leave extra attachments, which its next attempt can verify and reuse.
const verificationFooter = /\n\n<!-- editorx-verified:([a-f0-9]{64}(?:,[a-f0-9]{64})*) -->$/;

export function mergeReleaseBody(release, notes, assets, component) {
  const original = release.body.trim().replaceAll("\r\n", "\n");
  const footer = component ? original.match(verificationFooter)?.[0] ?? "" : "";
  const body = original.slice(0, original.length - footer.length);
  const checksums = new Map();
  if (!release.draft || body !== notes) {
    const split = body.lastIndexOf(checksumHeader);
    if (split < 0) throw new Error("Missing prior release checksums");
    const rows = body.slice(split + checksumHeader.length).split("\n\n")[0];
    for (const row of rows.split("\n")) {
      const match = /^\| (\S+) \| ([a-f0-9]{64}) \|$/.exec(row);
      if (!match || !knownAsset(match[1], component) || checksums.has(match[1])) throw new Error("Invalid release checksum row");
      const [, name, digest] = match;
      const existing = release.assets.find(asset => asset.name === name);
      if (!existing || existing.digest && existing.digest !== "sha256:" + digest ||
          existing.hash_algo?.toLowerCase().replace("-", "") === "sha256" && existing.hash_value.toLowerCase() !== digest) {
        throw new Error(`Previously published file differs: ${name}`);
      }
      checksums.set(name, digest);
    }
    if (releaseBody(notes, checksums, component) !== body && notes + checksumHeader + rows !== body) {
      throw new Error("Original release notes or platform list differ");
    }
  }
  for (const { name, hashes } of assets.values()) {
    if (checksums.has(name) && checksums.get(name) !== hashes.sha256) throw new Error(`Conflicting checksum: ${name}`);
    checksums.set(name, hashes.sha256);
  }
  return releaseBody(notes, checksums, component) + footer;
}

async function prepareRelease(platform, tag, title, notes, assets, commit, prerelease) {
  const github = platform === "GitHub";
  const api = github ? githubAPI : cnbAPI;
  const request = github ? gh : cnb;
  const releases = await request(api + (github ? "?per_page=100" : ""));
  const existing = (Array.isArray(releases) ? releases : releases.releases).find(release => release.tag_name === tag);
  const record = existing ?? await request(api, "POST", {
    tag_name: tag, target_commitish: commit, name: title, body: notes, draft: true, prerelease, make_latest: "false",
  });
  if (!record?.id) throw new Error(`${platform} did not return a release ID for ${tag}`);
  const endpoint = `${api}/${encodeURIComponent(record.id)}`;
  const release = await request(endpoint);
  if (release.tag_name !== tag || release.name !== title || Boolean(release.prerelease) !== prerelease) {
    throw new Error(`${platform} release ${tag} differs from the requested release`);
  }
  const present = verifyAssets(release, assets, false);
  const body = mergeReleaseBody(release, notes, assets, prerelease);
  return { platform, request, api, endpoint, release, body, present };
}

const runGH = promisify(execFile);
async function uploadAssets(target, assets) {
  const { platform, request, endpoint, present } = target;
  for (const asset of assets.values()) {
    if (present.has(asset.name)) continue;
    for (let attempt = 1; ; attempt++) {
      if (attempt > 1 && verifyAssets(await request(endpoint), assets, false).has(asset.name)) break;
      try {
        if (platform === "GitHub") {
          await runGH("gh", ["api", "--method", "POST",
            `https://uploads.github.com/${endpoint}/assets?name=${encodeURIComponent(asset.name)}`,
            "-H", "Content-Type: application/octet-stream", "--input", asset.file, "--silent"], { timeout: transferTimeout(asset, 180_000) });
        } else {
          await uploadCNB(endpoint, asset);
        }
        break;
      } catch (error) {
        if (attempt === 3) throw new Error(`${platform} failed to upload ${asset.name}: ${error.name}`);
        await delay(2000 * attempt);
      }
    }
    console.log(`${platform} uploaded ${asset.name}`);
  }
  verifyAssets(await request(endpoint), assets, true);
}

async function verifyPublicDownloads(target, tag, assets) {
  const root = target.platform === "GitHub" ? `${githubWeb}/releases/download` : `${cnbWeb}/-/releases/download`;
  const files = [...assets.values()];
  // Check public bytes as well as platform metadata. CNB may report SHA-1 or MD5.
  await Promise.all(Array.from({ length: 4 }, async () => {
    for (let asset; (asset = files.shift()); ) {
      for (let attempt = 1; ; attempt++) {
        try {
          const response = await fetch(`${root}/${tag}/${encodeURIComponent(asset.name)}`, { signal: AbortSignal.timeout(transferTimeout(asset, 120_000)) });
          if (!response.ok) {
            await response.body?.cancel();
            throw new Error(`HTTP ${response.status}`);
          }
          let bytes = 0;
          const hash = createHash("sha256");
          for await (const chunk of response.body) {
            bytes += chunk.length;
            if (bytes > asset.size) throw new Error("size mismatch");
            hash.update(chunk);
          }
          if (bytes !== asset.size || hash.digest("hex") !== asset.hashes.sha256) throw new Error("checksum mismatch");
          break;
        } catch (error) {
          if (attempt === 3) throw new Error(`${target.platform} could not verify ${asset.name}: ${error.name}`);
          await delay(2000 * attempt);
        }
      }
    }
  }));
}

// Record a successful public download only on the corresponding component
// release. Missing IDs, replacements and a different mirror always need a GET.
export function componentDownloads(platform, release, assets) {
  verifyAssets(release, assets, true);
  const body = release.body.trim().replaceAll("\r\n", "\n");
  const verified = new Set(body.match(verificationFooter)?.[1].split(","));
  const pending = new Map(assets);
  for (const asset of release.assets) {
    const file = assets.get(asset.name);
    if (!file || !asset.id || !release.id) continue;
    const identity = [platform, release.tag_name, release.id, asset.id, asset.name,
      asset.updated_at || asset.created_at, asset.size, file.hashes.sha256];
    const key = createHash("sha256").update(JSON.stringify(identity)).digest("hex");
    if (verified.has(key)) pending.delete(asset.name);
    verified.add(key);
  }
  const footer = verified.size ? "\n\n<!-- editorx-verified:" + [...verified].sort().join(",") + " -->" : "";
  return { pending, verifiedBody: body.replace(verificationFooter, "") + footer };
}

async function publishGroup(tag, title, notes, assets, commit, prerelease) {
  const targets = await Promise.all(["GitHub", "CNB"].map(platform =>
    prepareRelease(platform, tag, title, notes, assets, commit, prerelease)));
  await Promise.all(targets.map(target => uploadAssets(target, assets)));
  for (const target of targets) {
    if (target.release.draft || target.release.body.trim() !== target.body) {
      await target.request(target.endpoint, "PATCH", {
        body: target.body, draft: false, prerelease, make_latest: prerelease ? "false" : "true",
      });
    }
    const published = await target.request(target.endpoint);
    if (published.draft || Boolean(published.prerelease) !== prerelease ||
        published.body.trim().replaceAll("\r\n", "\n") !== target.body) {
      throw new Error(`${target.platform} could not publish the complete manifest for ${tag}`);
    }
    verifyAssets(published, assets, true);
    target.published = published;
    if (!prerelease) {
      for (let attempt = 1; (await target.request(target.api + "/latest")).tag_name !== tag; attempt++) {
        if (attempt === 3) throw new Error(`${target.platform} did not mark ${tag} as the latest app release`);
        await delay(2000 * attempt);
      }
    }
  }
  await Promise.all(targets.map(async target => {
    if (!prerelease) return verifyPublicDownloads(target, tag, assets);
    const { pending, verifiedBody } = componentDownloads(target.platform, target.published, assets);
    await verifyPublicDownloads(target, tag, pending);
    if (verifiedBody === target.body) return;
    await target.request(target.endpoint, "PATCH", { body: verifiedBody, prerelease: true, draft: false, make_latest: "false" });
    const saved = await target.request(target.endpoint);
    if (saved.draft || !saved.prerelease || saved.body.trim().replaceAll("\r\n", "\n") !== verifiedBody) {
      throw new Error(target.platform + " failed to record verified components");
    }
    verifyAssets(saved, assets, true);
  }));
  console.log(`${tag}: ${assets.size} public attachments verified on both mirrors`);
}

function isOlder(left, right) {
  const leftParts = left.slice(1).split(".").map(Number);
  const rightParts = right.slice(1).split(".").map(Number);
  const difference = leftParts.findIndex((part, index) => part !== rightParts[index]);
  return difference !== -1 && leftParts[difference] < rightParts[difference];
}

if (import.meta.main) {
  const args = process.argv.slice(2);
  let selected = Object.keys(platforms);
  if (args.at(-1)?.startsWith("--platform=")) {
    selected = [args.pop().slice("--platform=".length)];
  } else if (args.at(-1) === "--windows-only") {
    args.pop();
    selected = selected.filter(platform => platform.startsWith("windows-"));
  }
  const [directory, tag, commit, notesFile] = args;
  const stableTag = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;
  if (!directory || !stableTag.test(tag) || !isOlder("v0.56.9", tag)) throw new Error("Expected a release tag newer than v0.56.9");
  const { application, components } = await stageAssets(directory, selected);
  if (commit === "--check") {
    for (const [label, assets] of [[tag, application], ["components-" + tag, components]]) {
      console.log(`${label} (${assets.size})\n${[...assets.keys()].sort().join("\n")}`);
    }
  } else {
    if (!/^[a-f0-9]{40}$/.test(commit) || !notesFile || !process.env.CNB_RELEASE_TOKEN) {
      throw new Error("A verified commit, release notes, and CNB_RELEASE_TOKEN are required");
    }
    const notes = (await readFile(notesFile, "utf8")).replaceAll("\r\n", "\n").trim();
    if (!notes) throw new Error("Release notes cannot be empty");
    for (const latest of [gh(githubAPI + "/latest"), await cnb(cnbAPI + "/latest")]) {
      if (!stableTag.test(latest.tag_name) || isOlder(tag, latest.tag_name)) throw new Error("A newer stable release is already public");
    }
    const componentsTag = "components-" + tag;
    const componentNotes = `EditorX ${tag} 的按需组件。程序首次使用时自动下载并校验对应组件。`;
    const componentLinks = `[GitHub](${githubWeb}/releases/tag/${componentsTag}) · [CNB](${cnbWeb}/-/releases/tag/${componentsTag})`;
    await publishGroup(componentsTag, `EditorX ${tag} 按需组件`, componentNotes, components, commit, true);
    await publishGroup(tag, `EditorX ${tag}`, `${notes.trim()}\n\n按需组件单独发布，EditorX 会自动下载。${componentLinks}`, application, commit, false);
  }
}
