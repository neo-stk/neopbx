import { createHash } from 'node:crypto';
import { lstatSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

/** What a build is made from, in web-ui; a name that is not there counts as empty */
const SOURCES = [
	'src',
	'static',
	'kit',
	'vite-plugins',
	'package.json',
	'package-lock.json',
	'vite.config.ts'
];
/** What lies in those folders without going into a build */
const SKIP = new Set(['.git', 'node_modules', '.svelte-kit']);

/**
 * The build's version: a hash of what it is made from and the settings
 * that change it. The same sources give the same build, byte for byte
 * (SvelteKit's own version is the time of the build), and any change gives
 * another version, which the web caller's service worker names its cache
 * after.
 */
export function buildVersion(root: string, settings: string[]): string {
	const hash = createHash('sha256').update(JSON.stringify(settings));
	const add = (name: string) => {
		const path = join(root, name);
		const info = lstatSync(path, { throwIfNoEntry: false });
		if (info?.isDirectory()) {
			for (const entry of readdirSync(path).sort()) if (!SKIP.has(entry)) add(`${name}/${entry}`);
		} else if (info?.isFile()) {
			const data = readFileSync(path);
			hash.update(`\n${name} ${data.length}\n`).update(data);
		}
	};
	for (const name of SOURCES) add(name);
	return hash.digest('hex').slice(0, 16);
}
