import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const revision = '4f9255f7caa1049786c98a28fbd7bdcc1aef17dd';
const archiveSHA256 = 'ddce8e1f80153f52e1d2e909c8114f544f81da40fb80729e42fc45f048a6c5bc';
const root = fileURLToPath(new URL('..', import.meta.url));
const cache = join(root, '.dev', 'ctool');
const source = join(cache, `Ctool-${revision}`);
const output = join(cache, `web-${revision}-release`);

function run(program, args, cwd = root, env = process.env) {
    const result = spawnSync(program, args, { cwd, env, stdio: ['ignore', 2, 2], windowsHide: true });
    if (result.error) throw result.error;
    if (result.status !== 0) throw new Error(`${program} failed (${result.status ?? result.signal})`);
}

if (!existsSync(join(output, 'tool.html'))) {
    mkdirSync(cache, { recursive: true });
    if (!existsSync(join(source, 'pnpm-lock.yaml'))) {
        const archive = join(cache, `upstream-${revision}.zip`);
        if (!existsSync(archive)) {
            const download = join(mkdtempSync(join(cache, 'download-')), 'ctool.zip');
            run('curl', ['--fail', '--location', '--retry', '2', '--max-time', '120', '--output', download,
                `https://codeload.github.com/baiy/Ctool/zip/${revision}`]);
            if (createHash('sha256').update(readFileSync(download)).digest('hex') !== archiveSHA256) {
                throw new Error('Ctool source archive checksum mismatch');
            }
            renameSync(download, archive);
        }
        if (createHash('sha256').update(readFileSync(archive)).digest('hex') !== archiveSHA256) {
            throw new Error('Cached Ctool source archive checksum mismatch');
        }
        const unpack = mkdtempSync(join(cache, 'source-'));
        run('tar', ['-xf', archive, '-C', unpack]);
        renameSync(join(unpack, `Ctool-${revision}`), source);
    }

    process.env.npm_config_cache = join(root, '.dev', 'npm-cache');
    const windows = process.platform === 'win32';
    const npm = windows ? process.execPath : 'npm';
    const npmArgs = windows ? [join(dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js')] : [];
    const pnpmArgs = [...npmArgs, 'exec', '--prefer-offline', '--yes', '--package=pnpm@9.15.9', '--', 'pnpm'];
    if (!existsSync(join(source, 'node_modules/.modules.yaml'))) {
        run(npm, [...pnpmArgs, 'install', '--frozen-lockfile', '--ignore-scripts', '--store-dir', join(cache, 'pnpm-store')], source);
    }
    const nodeOptions = process.env.NODE_OPTIONS ?? '';
    // Vite can exceed Node's default 2 GiB heap on macOS ARM64 runners.
    const buildOptions = /--max[-_]old[-_]space[-_]size(?:=|\s|$)/.test(nodeOptions)
        ? nodeOptions
        : `${nodeOptions} --max-old-space-size=4096`.trim();
    run(npm, [...pnpmArgs, 'run', 'build'], source, { ...process.env, NODE_OPTIONS: buildOptions });

    const dist = join(source, 'packages/ctool-core/dist');
    const stage = mkdtempSync(join(cache, 'assets-'));
    const saveAsset = (name, data) => {
        const target = join(stage, name);
        mkdirSync(dirname(target), { recursive: true });
        if (!name.endsWith('.html') && data.length >= 1024) {
            const compressed = gzipSync(data, { level: 9 });
            if (compressed.length < data.length) {
                writeFileSync(`${target}.gz`, compressed);
                return;
            }
        }
        writeFileSync(target, data);
    };
    for (const entry of readdirSync(dist, { recursive: true, withFileTypes: true })) {
        if (!entry.isFile() || entry.name.endsWith('.map')) continue;
        const path = join(entry.parentPath, entry.name);
        let data = readFileSync(path);
        if (entry.name.endsWith('.html')) {
            // The upstream build timestamp otherwise changes the component digest on every release.
            data = Buffer.from(data.toString('utf8').replace(/(name="ctool-build-timestamp"\s+content=")\d+/g, (_, prefix) => `${prefix}1753039981`));
        }
        saveAsset(relative(dist, path), data);
    }

    const notices = new Map();
    const collect = (packageRoot) => {
        const manifest = join(packageRoot, 'package.json');
        if (!existsSync(manifest)) return;
        const { name, version } = JSON.parse(readFileSync(manifest, 'utf8'));
        for (const file of readdirSync(packageRoot, { withFileTypes: true })) {
            if (file.isFile() && /^(licen[sc]e|copying|notice)([.-].*)?$/i.test(file.name)) {
                notices.set(`${name}@${version}/${file.name}`, readFileSync(join(packageRoot, file.name), 'utf8'));
            }
        }
    };
    const modules = join(source, 'node_modules/.pnpm');
    for (const entry of readdirSync(modules, { withFileTypes: true })) {
        const directory = join(modules, entry.name, 'node_modules');
        if (!entry.isDirectory() || !existsSync(directory)) continue;
        for (const dependency of readdirSync(directory, { withFileTypes: true })) {
            if (!dependency.isDirectory()) continue;
            const packagePath = join(directory, dependency.name);
            if (dependency.name.startsWith('@')) {
                for (const scoped of readdirSync(packagePath, { withFileTypes: true })) {
                    if (scoped.isDirectory()) collect(join(packagePath, scoped.name));
                }
            } else {
                collect(packagePath);
            }
        }
    }
    const license = readFileSync(join(source, 'LICENSE'), 'utf8');
    const thirdParty = [...notices.keys()].sort().map(name => `${name}\n\n${notices.get(name)}`).join('\n\n');
    saveAsset('THIRD-PARTY-NOTICES.txt', Buffer.from(`Ctool · ${revision}\nhttps://github.com/baiy/Ctool\n\n${license}\n\n${thirdParty}`));
    if (!existsSync(join(stage, 'tool.html'))) throw new Error('Ctool has no Web entry page');
    renameSync(stage, output);
}

console.log(output);
