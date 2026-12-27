import { execFileSync } from "node:child_process";
import { setTimeout as delay } from "node:timers/promises";

const runners = {
  "windows-amd64": "windows-2025",
  "windows-arm64": "windows-11-arm",
  "macos-amd64": "macos-15-intel",
  "macos-arm64": "macos-26",
};

export function selectBuilds(run, jobs, artifacts, scope) {
  if (run.path !== ".github/workflows/desktop-release.yml" ||
      run.head_repository?.full_name !== "Yuands9/editorx" ||
      !["push", "workflow_dispatch"].includes(run.event) || !/^[0-9a-f]{40}$/.test(run.head_sha)) {
    throw new Error("Expected an EditorX desktop verification run");
  }
  const selected = [];
  for (const [platform, runner] of Object.entries(runners)) {
    if (scope !== "ready" && scope !== "all" && scope !== platform &&
        !(scope === "windows" && platform.startsWith("windows-"))) continue;
    // A completed sibling cannot vouch for this build, even if its upload is already visible.
    const verified = jobs.filter(job => job.labels?.includes(runner) &&
      job.status === "completed" && job.conclusion === "success" && job.head_sha === run.head_sha);
    const files = artifacts.filter(file => file.name === "editorx-" + platform && !file.expired);
    if (!verified.length || !files.length) {
      if (scope === "ready") continue;
      throw new Error(`No successful build and archive for ${platform}`);
    }
    const [file] = files;
    if (verified.length !== 1 || files.length !== 1 || !Number.isSafeInteger(file.id) ||
        file.workflow_run?.id !== run.id || file.workflow_run.head_sha !== run.head_sha ||
        !/^sha256:[0-9a-f]{64}$/.test(file.digest)) {
      throw new Error(`Ambiguous or invalid build for ${platform}`);
    }
    selected.push({ platform, id: file.id, sha256: file.digest.slice(7) });
  }
  if (!selected.length) throw new Error("No verified platform is available");
  return selected;
}

if (import.meta.main) {
  const { RUN_ID, SCOPE } = process.env;
  if (!/^[1-9]\d*$/.test(RUN_ID)) throw new Error("Invalid run ID");
  const api = `repos/Yuands9/editorx/actions/runs/${RUN_ID}`;
  const get = path => JSON.parse(execFileSync("gh", ["api", api + path], { encoding: "utf8", maxBuffer: 8 << 20 }));
  const run = get("");
  // A newly completed job or artifact can take a few seconds to appear in the REST API.
  let builds;
  for (let attempt = 1; ; attempt++) {
    try {
      builds = selectBuilds(run, get("/jobs?per_page=100").jobs, get("/artifacts?per_page=100").artifacts, SCOPE);
      break;
    } catch (error) {
      if (attempt === 3 || run.status === "completed") throw error;
      await delay(3000 * attempt);
    }
  }
  const commit = run.head_sha;
  execFileSync("git", ["merge-base", "--is-ancestor", commit, "HEAD"]);
  const source = execFileSync("git", ["show", commit + ":internal/version/version.go"], { encoding: "utf8" });
  const version = /^const Number = "(\d+\.\d+\.\d+)"$/m.exec(source)?.[1];
  if (!version) throw new Error("Missing EditorX version");
  console.log("builds=" + JSON.stringify(builds));
  console.log("commit=" + commit);
  console.log("tag=v" + version);
}
