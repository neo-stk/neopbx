// @vitest-environment node
/**
 * The console's strings live in the server's language files
 * (neopbx-server/console/static/files/lang, 26 languages). This checks:
 *
 * - every key the console names in t(), tf(), tn() or pluralKey() is in
 *   en.json, the keys of the shared UI kit too (kit/src/lib, and the list
 *   it keeps in kit/src/lib/kit/strings.json): a missing key shows the key
 *   itself or the English fallback in every language;
 * - en.json holds no key the console does not use (a literal anywhere in
 *   src or in the apps that take their texts from these files, APPS, or
 *   one of the keys DYNAMIC names), so the files stay the console's; the
 *   server's own texts (SERVER) are left to its check;
 * - every language has exactly the keys of en.json, plus plural forms
 *   ("key#few") only for count texts and only forms the language has;
 * - no text is empty, and every placeholder of the English text is there;
 * - German says du, never Sie;
 * - every file is written the same way: two spaces, keys sorted.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { LANGUAGE_FORMATS } from '#lib/i18n/format.ts';

const src = path.resolve(__dirname, '../../src');
/** The shared UI kit's library (the submodule web-ui/kit): its keys are in these files too */
const kitSrc = path.resolve(__dirname, '../../kit/src/lib');
/** The desktop app and the browser extension build their texts from these files too (docs/apps.md) */
const APPS = [
	'../../../apps/desktop/src',
	'../../../apps/browser-extension/src',
	'../../../apps/browser-extension/static'
].map((p) => path.resolve(__dirname, p));
/** Their build scripts, which name the store description's key, the phone app's list of the keys it uses, and what macOS asks for it (docs/mobile.md) */
const APP_FILES = [
	'../../../apps/browser-extension/build.ts',
	'../../../apps/mobile/l10n/keys.json',
	'../../../apps/mobile/tool/src/mac_texts.dart'
].map((p) => path.resolve(__dirname, p));
const langDir = path.resolve(__dirname, '../../../neopbx-server/console/static/files/lang');

type Tree = { [k: string]: string | Tree };

const read = (file: string): Tree => JSON.parse(fs.readFileSync(path.join(langDir, file), 'utf8')) as Tree;

/** Every key of a file with its text; meta (the language's name and direction) is not a string the console shows */
export function textsOf(tree: Tree, prefix = '', out = new Map<string, string>()): Map<string, string> {
	for (const [k, v] of Object.entries(tree)) {
		if (!prefix && k === 'meta') continue;
		if (typeof v === 'string') out.set(prefix + k, v);
		else textsOf(v, `${prefix}${k}.`, out);
	}
	return out;
}

/** Keys the console builds from a word at run time, so no literal names them */
const DYNAMIC: readonly RegExp[] = [
	// AccountMenu: chat.presence_${status}
	/^chat\.presence_(online|away|busy|offline)$/,
	// Home: fax.print.reason.${reason}, which the server also writes into its answers
	/^fax\.print\.reason\.[a-z_]+$/,
	// ErrorView: errors.${kind}_title and _message
	/^errors\.(forbidden|not_found|server_error)_(title|message)$/
];

/** Texts the server writes into its own answers (api_errors.*, server.* for navigation and role names, app_sign_in.return_* for the static /app/return page and app_sign_in.confirm_* for the app sign-in confirmation page, appliance.console.* for the VM image's console screen, which reads them through neopbx-server texts); the server's i18n check covers them */
const SERVER: readonly RegExp[] = [
	/^api_errors\./,
	/^server\./,
	/^app_sign_in\.return_/,
	/^app_sign_in\.confirm_/,
	/^discord\.(nick|msg|press)_/,
	/^appliance\.console\./
];

function sources(): { file: string; code: string }[] {
	const out: { file: string; code: string }[] = [];
	const walk = (dir: string) => {
		for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
			const full = path.join(dir, entry.name);
			if (entry.isDirectory()) walk(full);
			else if (/\.(ts|svelte|html)$/.test(entry.name)) {
				const code = fs
					.readFileSync(full, 'utf8')
					.replace(/\/\*[\s\S]*?\*\//g, '')
					.replace(/<!--[\s\S]*?-->/g, '')
					.replace(/^\s*\/\/.*$/gm, '');
				out.push({ file: path.relative(src, full).split(path.sep).join('/'), code });
			}
		}
	};
	walk(src);
	walk(kitSrc);
	for (const app of APPS) if (fs.existsSync(app)) walk(app);
	for (const f of APP_FILES)
		if (fs.existsSync(f))
			out.push({ file: path.relative(src, f).split(path.sep).join('/'), code: fs.readFileSync(f, 'utf8') });
	return out;
}

const KEY = String.raw`[a-z][\w-]*(?:\.[\w-]+)+`;

/** The literal keys of t(), tf(), tn() and pluralKey() calls, with a file that names each */
export function calledKeys(files: { file: string; code: string }[]): Map<string, string> {
	const found = new Map<string, string>();
	for (const { file, code } of files) {
		for (const m of code.matchAll(new RegExp(String.raw`\bt[fn]?\(\s*(['"])(${KEY})\1`, 'g')))
			if (!found.has(m[2]!)) found.set(m[2]!, file);
		for (const m of code.matchAll(
			new RegExp(String.raw`\b(?:tn|pluralKey)\(\s*(['"])(${KEY})\1\s*,\s*(['"])(${KEY})\3`, 'g')
		))
			if (!found.has(m[4]!)) found.set(m[4]!, file);
	}
	return found;
}

/** Every quoted string in the code that has the form of a key: tables of keys count too */
export function literalKeys(files: { file: string; code: string }[]): Set<string> {
	const out = new Set<string>();
	for (const { code } of files)
		for (const m of code.matchAll(new RegExp(String.raw`(['"\x60])(${KEY})\1`, 'g'))) out.add(m[2]!);
	return out;
}

/** The count texts: the other form of tn() and pluralKey() calls */
function countKeys(files: { file: string; code: string }[]): Set<string> {
	const out = new Set<string>();
	for (const { code } of files)
		for (const m of code.matchAll(
			new RegExp(String.raw`\b(?:tn|pluralKey)\(\s*(['"])${KEY}\1\s*,\s*(['"])(${KEY})\2`, 'g')
		))
			out.add(m[3]!);
	return out;
}

/** German forms that address the reader formally; lowercase sie and ihr are third person */
export const FORMAL = /(?:^|[^\p{L}])(Sie|Ihr|Ihre|Ihren|Ihrem|Ihrer|Ihres|Ihnen)(?:[^\p{L}]|$)/u;

const files = sources();
const called = calledKeys(files);
const literal = literalKeys(files);
const counted = countKeys(files);
const languages = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
const en = textsOf(read('en.json'));
const base = (key: string) => key.split('#')[0]!;

describe('the language files', () => {
	test('there are the 26 languages of the console', () => {
		expect(languages.map((f) => f.slice(0, -5)).sort()).toEqual(
			[
				'ar',
				'cs',
				'da',
				'de',
				'en',
				'es',
				'fi',
				'fr',
				'hi',
				'hu',
				'id',
				'it',
				'ja',
				'ko',
				'nb',
				'nl',
				'pl',
				'pt',
				'ro',
				'sv',
				'th',
				'tr',
				'uk',
				'vi',
				'zh',
				'zh-TW'
			].sort()
		);
	});

	test('the scan finds the keys the console names', () => {
		expect(called.size).toBeGreaterThan(100);
		expect(called.get('common.cancel')).toBeDefined();
	});

	test("en.json has every key of the kit's list", () => {
		const kitKeys = Object.keys(
			JSON.parse(fs.readFileSync(path.join(kitSrc, 'kit', 'strings.json'), 'utf8')) as Record<string, string>
		);
		expect(kitKeys.length).toBeGreaterThan(100);
		expect(kitKeys.filter((key) => !en.has(key))).toEqual([]);
	});

	test('every console language has a default Formats region, and only those', () => {
		expect(Object.keys(LANGUAGE_FORMATS).sort()).toEqual(languages.map((f) => f.slice(0, -5)).sort());
	});

	test('en.json has every key the console names', () => {
		const missing = [...called].filter(([key]) => !en.has(key)).map(([key, where]) => `${key} (${where})`);
		expect(missing).toEqual([]);
	});

	test('en.json holds only keys the console uses', () => {
		const unused = [...en.keys()]
			.filter((key) => !key.includes('#'))
			.filter((key) => !literal.has(key) && ![...DYNAMIC, ...SERVER].some((re) => re.test(key)));
		expect(unused).toEqual([]);
	});

	test.each(languages)('%s has exactly the keys of en.json', (file) => {
		const keys = [...textsOf(read(file)).keys()].filter((k) => !k.includes('#'));
		const english = [...en.keys()].filter((k) => !k.includes('#'));
		expect(keys.filter((k) => !en.has(k))).toEqual([]);
		expect(english.filter((k) => !keys.includes(k))).toEqual([]);
	});

	test.each(languages)(
		'%s adds plural forms only to count texts, and only forms the language has',
		(file) => {
			const forms: string[] = new Intl.PluralRules(file.slice(0, -5)).resolvedOptions().pluralCategories;
			const texts = textsOf(read(file));
			const wrong = [...texts.keys()].filter((key) => {
				if (!key.includes('#')) return false;
				const form = key.split('#')[1] ?? '';
				return !texts.has(base(key)) || !counted.has(base(key)) || form === 'other' || !forms.includes(form);
			});
			expect(wrong).toEqual([]);
		}
	);

	test.each(languages)('%s has no empty text, and every placeholder of the English text', (file) => {
		const problems: string[] = [];
		for (const [key, text] of textsOf(read(file))) {
			if (!text.trim()) problems.push(`${key}: empty`);
			const english = en.get(base(key)) ?? '';
			// A form for one count may say the number in words instead of {count}
			const wanted = [...english.matchAll(/\{(\w+)\}/g)]
				.map((m) => m[1]!)
				.filter((p) => !(key.includes('#') && p === 'count') && !(key.endsWith('_one') && p === 'count'));
			for (const p of wanted) if (!text.includes(`{${p}}`)) problems.push(`${key}: no {${p}}`);
		}
		expect(problems).toEqual([]);
	});

	test.each(languages)('%s has a name, a native name and a direction', (file) => {
		const meta = read(file).meta as Tree | undefined;
		// The same members as en.json: the server's check refuses any other
		expect(Object.keys(meta ?? {}).sort()).toEqual(['direction', 'lang', 'name', 'native_name']);
		expect(meta).toMatchObject({ lang: file.slice(0, -5) });
		expect(typeof meta?.name).toBe('string');
		expect(typeof meta?.native_name).toBe('string');
		expect(['ltr', 'rtl']).toContain(meta?.direction);
	});

	test.each(languages)('%s is written with two spaces and sorted keys', (file) => {
		const sorted = (o: Tree): Tree =>
			Object.fromEntries(
				Object.keys(o)
					.sort()
					.map((k) => [k, typeof o[k] === 'string' ? o[k] : sorted(o[k] as Tree)])
			);
		const raw = fs.readFileSync(path.join(langDir, file), 'utf8');
		expect(raw).toBe(JSON.stringify(sorted(JSON.parse(raw) as Tree), null, 2) + '\n');
	});

	// The lookup providers ship a template for NeoDesk, the other product,
	// and say so (docs/lookup.md); every other text is NeoPBX's own.
	const namesNeoDesk = new Set([
		'lookup.base_url_hint',
		'lookup.description',
		'lookup.empty',
		'lookup.secret_hint',
		'lookup.template_neodesk'
	]);

	test('the product is NeoPBX: no text names NeoDesk', () => {
		const named = languages.flatMap((file) =>
			[...textsOf(read(file))]
				.filter(([key, text]) => /NeoDesk/i.test(text) && !namesNeoDesk.has(key))
				.map(([key]) => `${file}: ${key}`)
		);
		expect(named).toEqual([]);
	});
});

describe('German says du', () => {
	test('no German text addresses the reader with Sie', () => {
		const found = [...textsOf(read('de.json'))]
			.filter(([, text]) => FORMAL.test(text))
			.map(([key, text]) => `${key}: ${text}`);
		expect(found).toEqual([]);
	});

	test('the check finds Sie and Ihr, but not sie and ihr', () => {
		expect(FORMAL.test('Melden Sie sich an.')).toBe(true);
		expect(FORMAL.test('Ihr Konto ist gesperrt.')).toBe(true);
		expect(FORMAL.test('Ändere Ihnen nichts.')).toBe(true);
		expect(FORMAL.test('Melde dich an, wenn sie fertig ist.')).toBe(false);
		expect(FORMAL.test('Die Geräte und ihr Status.')).toBe(false);
	});
});

describe('the scans', () => {
	test('a key in a comment does not count; one in a call or a table does', () => {
		const sample = [
			{
				file: 'x.ts',
				code: "t('a.called'); tn('a.one', 'a.other', 2); const K = { x: 'a.table' }; // t('a.comment')"
			}
		].map((f) => ({ ...f, code: f.code.replace(/\/\/.*$/gm, '') }));
		expect([...calledKeys(sample).keys()].sort()).toEqual(['a.called', 'a.one', 'a.other']);
		expect(literalKeys(sample)).toEqual(new Set(['a.called', 'a.one', 'a.other', 'a.table']));
	});
});
