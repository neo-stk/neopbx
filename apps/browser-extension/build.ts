/**
 * Builds the extension for Chromium browsers and Firefox from one source:
 *
 *   node build.ts              dist/chromium and dist/firefox
 *   node build.ts --zip        the same, and a zip per browser for the stores
 *   node build.ts --test       a build for the browser tests: it may reach
 *                              servers on 127.0.0.1 without asking
 *
 * The texts (keys extension.* and apps.* of the server's language files)
 * and the number plans (neopbx-server/numbering/countries) go into the
 * bundles; the version is the repository's VERSION. Nothing is loaded
 * from anywhere at run time.
 */

import { build, type Plugin } from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';
import { countries, strings } from './sources.ts';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, '../..');
const args = new Set(process.argv.slice(2));
const testBuild = args.has('--test');
const version = fs.readFileSync(path.join(root, 'VERSION'), 'utf8').trim().replace(/-.*$/, '');

const virtual: Plugin = {
	name: 'neopbx-virtual',
	setup(b) {
		b.onResolve({ filter: /^neopbx:/ }, (a) => ({ path: a.path, namespace: 'neopbx' }));
		b.onLoad({ filter: /.*/, namespace: 'neopbx' }, (a) => ({
			contents: JSON.stringify(a.path === 'neopbx:strings' ? strings() : countries()),
			loader: 'json'
		}));
	}
};

// Locale folders the stores accept, for the name and description in the
// store and the browser's list of extensions; the extension's own pages
// use all 26 languages from the bundle
const STORE_LOCALES: Record<string, string> = {
	ar: 'ar',
	cs: 'cs',
	da: 'da',
	de: 'de',
	en: 'en',
	es: 'es',
	fi: 'fi',
	fr: 'fr',
	hi: 'hi',
	hu: 'hu',
	id: 'id',
	it: 'it',
	ja: 'ja',
	ko: 'ko',
	nl: 'nl',
	pl: 'pl',
	pt: 'pt_BR',
	ro: 'ro',
	sv: 'sv',
	th: 'th',
	tr: 'tr',
	uk: 'uk',
	vi: 'vi',
	zh: 'zh_CN',
	'zh-TW': 'zh_TW'
};

type Browser = 'chromium' | 'firefox';

function manifest(browser: Browser): Record<string, unknown> {
	const m: Record<string, unknown> = {
		manifest_version: 3,
		name: 'NeoPBX',
		short_name: 'NeoPBX',
		description: '__MSG_description__',
		default_locale: 'en',
		version,
		icons: {
			16: 'icons/app-icon-16.png',
			32: 'icons/app-icon-32.png',
			48: 'icons/app-icon-48.png',
			128: 'icons/app-icon-128.png'
		},
		action: {
			default_popup: 'popup.html',
			default_title: 'NeoPBX',
			default_icon: { 16: 'icons/app-icon-16.png', 32: 'icons/app-icon-32.png' }
		},
		options_ui: { page: 'options.html', open_in_tab: true },
		// activeTab: the page the person is on when they click the button or
		// the menu; scripting: the content script; contextMenus: "Call the
		// selected number"; storage: the settings and the token
		permissions: ['activeTab', 'contextMenus', 'scripting', 'storage'],
		// Asked for one site at a time: the server at pairing, and each site
		// the person switches on. Never every site unless the person chooses
		// "every site" in the options
		optional_host_permissions: ['http://*/*', 'https://*/*'],
		content_security_policy: { extension_pages: "script-src 'self'; object-src 'none'; base-uri 'none'" }
	};
	if (testBuild) m.host_permissions = ['http://127.0.0.1/*', 'http://localhost/*'];
	if (browser === 'chromium') {
		m.background = { service_worker: 'background.js' };
		m.minimum_chrome_version = '121';
	} else {
		m.background = { scripts: ['background.js'] };
		m.browser_specific_settings = {
			gecko: {
				id: 'click-to-call@neopbx.org',
				strict_min_version: '128.0',
				data_collection_permissions: { required: ['none'] }
			}
		};
	}
	return m;
}

/** A zip of a folder, deflated, with the CRC-32 of node:zlib. */
function zip(dir: string, out: string): void {
	const files: string[] = [];
	const walk = (d: string) => {
		for (const e of fs.readdirSync(d, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
			const full = path.join(d, e.name);
			if (e.isDirectory()) walk(full);
			else files.push(full);
		}
	};
	walk(dir);
	const parts: Buffer[] = [];
	const central: Buffer[] = [];
	let offset = 0;
	// 2026-01-01 00:00 in DOS time, so a zip of the same files is the same bytes
	const dosTime = 0;
	const dosDate = ((2026 - 1980) << 9) | (1 << 5) | 1;
	for (const f of files) {
		const name = Buffer.from(path.relative(dir, f).split(path.sep).join('/'));
		const data = fs.readFileSync(f);
		const packed = zlib.deflateRawSync(data, { level: 9 });
		const crc = zlib.crc32(data);
		const local = Buffer.alloc(30);
		local.writeUInt32LE(0x04034b50, 0);
		local.writeUInt16LE(20, 4);
		local.writeUInt16LE(0, 6);
		local.writeUInt16LE(8, 8);
		local.writeUInt16LE(dosTime, 10);
		local.writeUInt16LE(dosDate, 12);
		local.writeUInt32LE(crc, 14);
		local.writeUInt32LE(packed.length, 18);
		local.writeUInt32LE(data.length, 22);
		local.writeUInt16LE(name.length, 26);
		local.writeUInt16LE(0, 28);
		parts.push(local, name, packed);
		const c = Buffer.alloc(46);
		c.writeUInt32LE(0x02014b50, 0);
		c.writeUInt16LE(20, 4);
		c.writeUInt16LE(20, 6);
		c.writeUInt16LE(0, 8);
		c.writeUInt16LE(8, 10);
		c.writeUInt16LE(dosTime, 12);
		c.writeUInt16LE(dosDate, 14);
		c.writeUInt32LE(crc, 16);
		c.writeUInt32LE(packed.length, 20);
		c.writeUInt32LE(data.length, 24);
		c.writeUInt16LE(name.length, 28);
		c.writeUInt32LE(offset, 42);
		central.push(c, name);
		offset += local.length + name.length + packed.length;
	}
	const cd = Buffer.concat(central);
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(files.length, 8);
	end.writeUInt16LE(files.length, 10);
	end.writeUInt32LE(cd.length, 12);
	end.writeUInt32LE(offset, 16);
	fs.writeFileSync(out, Buffer.concat([...parts, cd, end]));
}

async function buildFor(browser: Browser): Promise<string> {
	const out = path.join(here, 'dist', browser);
	fs.rmSync(out, { recursive: true, force: true });
	fs.mkdirSync(path.join(out, 'icons'), { recursive: true });
	const { metafile } = await build({
		metafile: true,
		entryPoints: ['background', 'content', 'popup', 'options', 'confirm'].map((n) => path.join(here, 'src', `${n}.ts`)),
		outdir: out,
		bundle: true,
		format: 'iife',
		target: browser === 'chromium' ? 'chrome121' : 'firefox128',
		minify: false,
		legalComments: 'none',
		plugins: [virtual],
		logLevel: 'warning'
	});
	const content = Object.values(metafile.outputs).find(
		(output) => output.entryPoint && path.resolve(output.entryPoint) === path.join(here, 'src', 'content.ts')
	);
	if (!content || Object.keys(content.inputs).some((file) => path.resolve(file) === path.join(here, 'src', 'storage.ts')))
		throw Error('The content script must be built without extension storage');
	for (const f of fs.readdirSync(path.join(here, 'static')))
		fs.copyFileSync(path.join(here, 'static', f), path.join(out, f));
	for (const f of fs.readdirSync(path.join(here, 'icons')).filter((x) => x.endsWith('.png')))
		fs.copyFileSync(path.join(here, 'icons', f), path.join(out, 'icons', f));
	fs.copyFileSync(path.join(root, 'LICENSE'), path.join(out, 'LICENSE'));
	fs.writeFileSync(path.join(out, 'manifest.json'), JSON.stringify(manifest(browser), null, 2) + '\n');
	const table = strings();
	for (const [lang, folder] of Object.entries(STORE_LOCALES)) {
		const description = table[lang]?.['extension.description'] ?? table.en?.['extension.description'] ?? '';
		fs.mkdirSync(path.join(out, '_locales', folder), { recursive: true });
		fs.writeFileSync(
			path.join(out, '_locales', folder, 'messages.json'),
			JSON.stringify({ description: { message: description } }, null, 2) + '\n'
		);
	}
	if (args.has('--zip')) {
		const file = path.join(here, 'dist', `neopbx-click-to-call-${browser}-${version}.zip`);
		zip(out, file);
		return file;
	}
	return out;
}

const done = await Promise.all((['chromium', 'firefox'] as const).map(buildFor));
for (const d of done) console.log(`built ${path.relative(here, d)}${testBuild ? ' (test build)' : ''}`);
