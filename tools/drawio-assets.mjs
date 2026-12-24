import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, renameSync, rmdirSync, rmSync } from 'node:fs';
import { basename, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const version = 'v32.7.4';
const cache = fileURLToPath(new URL('../.dev/drawio/', import.meta.url));
const archive = join(cache, `drawio-${version}.war`);
const license = join(cache, `drawio-${version}.LICENSE`);

function download(path, url, checksum, headers = []) {
    const verify = (file) => createHash('sha256').update(readFileSync(file)).digest('hex') === checksum;
    if (existsSync(path) && verify(path)) return;
    mkdirSync(cache, { recursive: true });
    const stage = mkdtempSync(join(cache, 'download-'));
    const temporary = join(stage, basename(path));
    try {
        const result = spawnSync('curl', ['--fail', '--location', '--proto', '=https', '--retry', '2', '--max-time', '120',
            '--silent', '--show-error', ...headers, '--output', temporary, url], { stdio: 'inherit', windowsHide: true });
        if (result.error) throw result.error;
        if (result.status !== 0 || !verify(temporary)) throw new Error(`draw.io download failed checksum validation: ${basename(path)}`);
        renameSync(temporary, path);
    } finally {
        rmSync(temporary, { force: true });
        rmdirSync(stage);
    }
}

download(archive, `https://github.com/jgraph/drawio/releases/download/${version}/draw.war`,
    'caf784637155f444e0b6fb7c154cae5dbad27cfc31cb16286054d43f996be42f');
download(license, `https://api.github.com/repos/jgraph/drawio/license?ref=${version}`,
    '43070e2d4e532684de521b885f385d0841030efa2b1a20bafb76133a5e1379c1', ['--header', 'Accept: application/vnd.github.raw+json']);
process.stdout.write(`${archive}\n`);
