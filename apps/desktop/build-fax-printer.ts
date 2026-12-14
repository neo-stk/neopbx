/**
 * Builds the printer program neopbx-fax-printer (neopbx-server/cmd/
 * neopbx-fax-printer, docs/desktop-fax.md) into build/fax-printer/<os>-<arch>,
 * where the app finds it while developing and electron-builder packs it
 * (electron-builder.yml, extraResources). Go comes from GO or the PATH.
 *
 *   node build-fax-printer.ts                  # this computer's system
 *   node build-fax-printer.ts mac-arm64 mac-x64 win-x64 linux-x64
 */

import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const server = path.resolve(here, '../../neopbx-server');
const GOOS: Record<string, string> = { mac: 'darwin', win: 'windows', linux: 'linux' };
const GOARCH: Record<string, string> = { x64: 'amd64', arm64: 'arm64' };
const own = `${process.platform === 'darwin' ? 'mac' : process.platform === 'win32' ? 'win' : 'linux'}-${process.arch}`;
const targets = process.argv.slice(2).length ? process.argv.slice(2) : [own];

for (const t of targets) {
	const [os, arch] = t.split('-') as [string, string];
	if (!GOOS[os] || !GOARCH[arch]) throw new Error(`unknown target ${t}: <mac|win|linux>-<x64|arm64>`);
	const out = path.join(here, 'build', 'fax-printer', t, os === 'win' ? 'neopbx-fax-printer.exe' : 'neopbx-fax-printer');
	// Windows: a program without a console, so the printer at sign-in opens no window (and none a person could close)
	const ldflags = os === 'win' ? '-ldflags=-s -w -H windowsgui' : '-ldflags=-s -w';
	execFileSync(process.env.GO ?? 'go', ['build', '-trimpath', ldflags, '-o', out, './cmd/neopbx-fax-printer'], {
		cwd: server,
		stdio: 'inherit',
		env: { ...process.env, GOOS: GOOS[os], GOARCH: GOARCH[arch], CGO_ENABLED: '0' }
	});
	console.log(`built ${path.relative(here, out)}`);
}
