import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { selectBuilds } from "./release-platforms.mjs";
import { stageAssets, mergeReleaseBody, verifyAssets, componentDownloads } from "./publish-desktop.mjs";

const run = {
  id: 22, event: "workflow_dispatch", head_sha: "a".repeat(40), status: "in_progress",
  path: ".github/workflows/desktop-release.yml", head_repository: { full_name: "Yuands9/editorx" },
};
const platforms = ["macos-amd64", "windows-arm64", "windows-amd64", "macos-arm64"];
const digest = data => createHash("sha256").update(data).digest("hex");

test("only a successful platform can publish, even if its siblings already uploaded files", () => {
  const jobs = ["macos-15-intel", "windows-11-arm", "windows-2025", "macos-26"].map((runner, i) => ({
    labels: [runner], head_sha: run.head_sha, status: i === 1 ? "in_progress" : "completed",
    conclusion: ["success", null, "failure", "cancelled"][i],
  }));
  const files = platforms.map((platform, i) => ({
    id: i + 1, workflow_run: run, name: "editorx-" + platform, digest: "sha256:" + digest(platform),
  }));
  const plan = scope => selectBuilds(run, jobs, files, scope);
  assert.deepEqual(plan("ready").map(file => file.platform), ["macos-amd64"]);
  assert.throws(() => plan("windows-amd64"));
  assert.throws(() => plan("all"));
  jobs[3].conclusion = "success";
  assert.equal(plan("macos-arm64")[0].id, 4);
  files[3].expired = true;
  assert.throws(() => plan("macos-arm64"));
  files[0].workflow_run = { ...run, head_sha: "b".repeat(40) };
  assert.throws(() => plan("macos-amd64"));
});

async function fixture(root, platform) {
  const dir = join(root, "editorx-" + platform);
  await mkdir(dir);
  const windows = platform.startsWith("windows");
  const arm = platform.endsWith("arm64");
  const exe = arm ? "EditorX-arm64" : "EditorX";
  const kinds = ["ctool", "drawio", "extension-host-" + platform.replace("macos", "darwin")];
  if (windows) {
    kinds.push("excalidraw", "excel", "pdf-font", "pdf-preview");
    if (!arm) kinds.push("theia-windows-amd64");
    await writeFile(join(dir, exe + ".exe"), "complete executable");
    await writeFile(join(dir, arm ? "EditorX-Setup-arm64.exe" : "EditorX-Setup-x64.exe"), platform);
    for (const base of ["old", "older"]) await writeFile(join(dir, exe + "-update-" + digest(base) + ".delta"), base);
  } else {
    await writeFile(join(dir, "EditorX-" + platform + ".zip"), platform);
  }
  for (const kind of kinds) {
    const data = kind === "ctool" ? kind + windows : kind;
    await writeFile(join(dir, "EditorX-component-" + kind + "-" + digest(data).slice(0, 16) + ".zip"), data);
  }
}

const notes = "本次更新";
function draft(component) {
  return { tag_name: (component ? "components-" : "") + "v1.0.0", draft: true, body: notes, assets: [] };
}

function append(release, assets, component, cnb) {
  const present = verifyAssets(release, assets, false);
  const body = mergeReleaseBody(release, notes, assets, component);
  for (const file of assets.values()) {
    if (present.has(file.name)) continue;
    const hash = cnb ? { hash_algo: "SHA-1", hash_value: file.hashes.sha1 } :
      { state: "uploaded", digest: "sha256:" + file.hashes.sha256 };
    release.assets.push({ name: file.name, size: file.size, ...hash });
  }
  verifyAssets(release, assets, true);
  release.body = body;
  release.draft = false;
}

test("component reuse requires the same mirror, release, file identity and verified content", async t => {
  const root = await mkdtemp(join(tmpdir(), "editorx-verified-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await fixture(root, platforms[0]);
  const { components } = await stageAssets(root, [platforms[0]]);
  const release = draft(true);
  release.id = 99;
  append(release, components, true, false);
  release.assets.forEach((file, i) => { file.id = i + 1; });
  const first = componentDownloads("GitHub", release, components);
  assert.equal(first.pending.size, components.size);
  assert.equal(componentDownloads("GitHub", release, components).pending.size, components.size);
  release.body = first.verifiedBody;
  assert.equal(mergeReleaseBody(release, notes, components, true), release.body);
  assert.equal(componentDownloads("GitHub", release, components).pending.size, 0);
  assert.equal(componentDownloads("CNB", release, components).pending.size, components.size);
  release.assets[0].id = 81;
  assert.equal(componentDownloads("GitHub", release, components).pending.size, 1);
  delete release.assets[1].id;
  assert.equal(componentDownloads("GitHub", release, components).pending.size, 2);
  release.assets[0].digest = "sha256:" + digest("modified");
  assert.throws(() => componentDownloads("GitHub", release, components));
});

test("out-of-order publication, interrupted upload and retry preserve both manifests", async t => {
  const root = await mkdtemp(join(tmpdir(), "editorx-release-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const github = [draft(false), draft(true)];
  const cnb = [draft(false), draft(true)];
  for (const platform of platforms) {
    await fixture(root, platform);
    const { application, components } = await stageAssets(root, [platform]);
    if (platform === "windows-arm64") {
      const [file] = application.values();
      github[0].assets.push({ name: file.name, size: file.size, state: "uploaded", digest: "sha256:" + file.hashes.sha256 });
      assert.doesNotMatch(github[0].body, /windows-arm64/);
    }
    for (const [index, assets] of [application, components].entries()) {
      append(github[index], assets, index === 1, false);
      append(cnb[index], assets, index === 1, true);
      assert.equal(github[index].body, cnb[index].body);
      const copy = structuredClone(github[index]);
      append(github[index], assets, index === 1, false);
      assert.deepEqual(github[index], copy);
    }
    assert.match(github[0].body, new RegExp(platform));
    if (platform !== "macos-arm64") assert.doesNotMatch(github[0].body, /macos-arm64/);
  }
  assert.deepEqual(github.map(group => group.assets.length), [10, 12]);
  const full = await stageAssets(root, platforms);
  verifyAssets(github[0], full.application, true);
  verifyAssets(cnb[1], full.components, true);
  assert.throws(() => mergeReleaseBody(github[0], "different", full.application, false));
  github[0].assets[0].digest = "sha256:" + digest("wrong");
  assert.throws(() => verifyAssets(github[0], full.application, true));
  assert.throws(() => mergeReleaseBody(github[0], notes, full.application, false));
  await rm(join(root, "editorx-windows-amd64", "EditorX.exe"));
  await assert.rejects(stageAssets(root, ["windows-amd64"]), /missing EditorX.exe/);
  await stageAssets(root, ["macos-arm64"]);
});
