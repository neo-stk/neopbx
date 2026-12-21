/**
 * The Material Symbols names the console draws, for the self-hosted font
 * subset in static/fonts. scripts/update-material-symbols.ts builds the
 * font from this list, and tests/unit/icons.test.ts checks that the font
 * has a glyph for every name. A name the font lacks draws nothing, so its
 * button looks empty.
 *
 * Icons are drawn by the kit's Icon component (kit/src/lib/ui/Icon.svelte), directly
 * or through the icon props of Button, IconButton, MenuItem and the rest;
 * and by the shell from the icons the server sends in notifications and
 * search records. The server writes those names as `Icon: "pin"` in its Go
 * files under neopbx-server/console (read when they are there); a name
 * that comes from anywhere else goes in EXTRA_ICONS. The navigation's areas
 * name inline SVGs of the rail (RailIcon), not glyphs.
 *
 * A name counts where it is written as a quoted literal in an icon place.
 * "Named like icon" means an identifier with icon, Icon or ICON in it
 * (themeIcon, ICON, MENU_ICONS, getFileIcon), but not favicon.
 * - the name of an Icon tag, and attributes named like icon:
 *   <Icon name={open ? 'expand_less' : 'expand_more'} />, <MenuItem icon="edit">
 * - variables, properties and maps named like icon:
 *   const themeIcon = $derived(...), { icon: 'home' }, const ICON = { done: 'check_circle' }
 * - what a function named like icon returns: fileIcon(e), getFileIcon(entry)
 * - the argument given for a parameter named like icon, or for one the body
 *   draws as an icon (Icon's name, an attribute named like icon):
 *   function addItem(label, icon, action) {...} addItem(t(...), 'folder_open', ...)
 *   {#snippet iconBox(name: string)}<Icon {name} />{/snippet} {@render iconBox('forum')}
 * - icon spans in markup or built in strings, and CSS content: 'expand_more'
 * In code, every quoted name counts except the ones it is compared with,
 * translation keys and object keys, so
 * `choice === 'light' ? 'light_mode' : 'dark_mode'` gives light_mode and dark_mode.
 * So keep icon names in places named like icon; a name that only arrives
 * as data at run time goes in EXTRA_ICONS.
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const UI = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

/**
 * Folders and files that draw icons, from web-ui: the console and the shared
 * UI kit's library (the submodule web-ui/kit)
 */
const SCAN_ROOTS = ['src', 'kit/src/lib', 'static'];

/** The server's Go code, which names the icons it sends as data: `Icon: "pin"` */
const SERVER_ROOT = '../neopbx-server/console';
const SERVER_ICON = /(?<![\w$])Icon:\s*"([a-z][a-z0-9_]{1,48})"/g;
const SCAN_EXTS = new Set(['.js', '.mjs', '.ts', '.svelte', '.html', '.css']);
const SKIP_DIRS = new Set(['node_modules', '.git', 'coverage', 'vendor', 'generated', 'tests', 'data']);

/** Names that only arrive as data at run time (none yet) */
export const EXTRA_ICONS: readonly string[] = [];

const NAME = /^[a-z][a-z0-9_]{1,48}$/;
const ICONISH = String.raw`[\w$]*?(?<![Ff]av|FAV)(?:icon|Icon|ICON)[\w$]*`;
const ICONISH_WORD = new RegExp(`^${ICONISH}$`);

/** <Icon ...>, but not <IconButton> */
const ICON_TAG = /<Icon(?![\w$.-])/g;
/** icon="close", trailingIcon={...} */
const ICON_ATTR = new RegExp(String.raw`(?<![\w$.-])${ICONISH}=(?=["'{])`, 'g');
/** const themeIcon = ..., icon = ..., const ICON: Record<A, B> = ... */
const ICON_ASSIGN = new RegExp(
	String.raw`(?<![\w$])${ICONISH}(?:\.textContent)?(?:\s*:\s*[^=;\n]+?)?\s+=\s+(?![=>])`,
	'g'
);
/** { icon: 'home' }, confirmIcon: ..., ICONS: { ... } */
const ICON_PROP = new RegExp(String.raw`(?<![\w$])${ICONISH}\s*:(?!:)\s*`, 'g');
/** function fileIcon(e) { ... }, static getFileIcon(entry) { ... } */
const ICON_FUNCTION = new RegExp(String.raw`(?<![\w$])${ICONISH}\s*\(`, 'g');
/** <span class="material-icons">close</span> */
const SPAN_TEXT = /material-(?:icons|symbols)[\w-]*\b[^>\n]*>\s*([a-z][a-z0-9_]{1,48})\s*</g;
/** '<span class="material-icons">' + name + '</span>', or {name} after the tag in markup */
const SPAN_EXPR = /material-(?:icons|symbols)[\w-]*\b[^>\n]*>(?:['"]\s*\+\s*|(?=\{))/g;
const CSS_CONTENT = /(?<![\w-])content\s*:\s*(['"])([a-z][a-z0-9_]{1,48})\1/g;
const STYLE_BLOCK = /<style\b[^>]*>([\s\S]*?)<\/style>/g;

/** Function declarations, to find the ones with a parameter named like icon */
const DECLARATIONS = [
	{ re: /(?<![\w$])(?:function\s*|#snippet\s+)([\w$]+)\s*\(/g, body: /^/ },
	{ re: /(?<![\w$.])([\w$]+)\s*=\s*(?:async\s*)?\(/g, body: /^\s*(?::[^=;{]+?)?=>/ },
	{ re: /(?<![\w$.])([\w$]+)\s*=\s*(?:async\s*)?function\b[\w$\s]*\(/g, body: /^/ },
	{ re: /(?<![\w$.])([\w$]+)\s*\(/g, body: /^\s*(?::\s*[^{;=()]+?)?\{/ }
];
const KEYWORDS = new Set([
	'if',
	'for',
	'while',
	'switch',
	'catch',
	'with',
	'return',
	'typeof',
	'await',
	'new'
]);

const OPEN = '([{';
const CLOSE = ')]}';

function lineEnd(code: string, i: number): number {
	const j = code.indexOf('\n', i);
	return j < 0 ? code.length : j;
}

function blockEnd(code: string, i: number): number {
	const j = code.indexOf('*/', i + 2);
	return j < 0 ? code.length : j + 2;
}

/** Index after the string literal that starts at i; a quote left open ends at the line end */
function stringEnd(code: string, i: number): number {
	const quote = code.charAt(i);
	for (let j = i + 1; j < code.length; j++) {
		const c = code.charAt(j);
		if (c === '\\') j++;
		else if (c === quote) return j + 1;
		else if (quote === '`' && c === '$' && code.charAt(j + 1) === '{') j = closeOf(code, j + 1) - 1;
		else if (c === '\n' && quote !== '`') return j;
	}
	return code.length;
}

/** Index after the bracket that closes the one at i, skipping strings and comments */
function closeOf(code: string, i: number, limit = code.length): number {
	let depth = 0;
	for (let j = i; j < limit;) {
		const c = code.charAt(j);
		if (c === '"' || c === "'" || c === '`') j = stringEnd(code, j);
		else if (c === '/' && code.charAt(j + 1) === '/') j = lineEnd(code, j);
		else if (c === '/' && code.charAt(j + 1) === '*') j = blockEnd(code, j);
		else {
			if (OPEN.includes(c)) depth++;
			else if (CLOSE.includes(c) && --depth === 0) return j + 1;
			j++;
		}
	}
	return limit;
}

/** Whether the expression that started at start goes on after the line break at j */
function continues(code: string, start: number, j: number): boolean {
	const before = code.slice(start, j).trimEnd();
	if (!before || /(?:[=?:|&+\-*/,(]|=>)$/.test(before)) return true;
	const next = /\S/.exec(code.slice(j + 1, j + 200));
	return !!next && '?:|&+.'.includes(next[0]);
}

/** The expression that starts at i: up to one of stops or a closing bracket at its own level, or the line end */
function expressionAt(code: string, i: number, stops = ';,'): string {
	const limit = Math.min(code.length, i + 4000);
	let j = i;
	while (j < limit) {
		const c = code.charAt(j);
		if (c === '"' || c === "'" || c === '`') j = stringEnd(code, j);
		else if (c === '/' && code.charAt(j + 1) === '/') j = lineEnd(code, j);
		else if (c === '/' && code.charAt(j + 1) === '*') j = blockEnd(code, j);
		else if (OPEN.includes(c)) j = closeOf(code, j, limit);
		else if (CLOSE.includes(c) || stops.includes(c)) break;
		else if (c === '\n' && !continues(code, i, j)) break;
		else j++;
	}
	return code.slice(i, j);
}

/** The return values in a function body */
function returnsIn(body: string): string[] {
	return [...body.matchAll(/(?<![\w$.])return\b\s*/g)].map((m) =>
		expressionAt(body, m.index + m[0].length, ';')
	);
}

/** A value in an icon place; for a function, what it returns */
function valueAt(code: string, i: number, stops: string): string {
	const expr = expressionAt(code, i, stops);
	const fn =
		/^(?:async\s*)?(?:\([^()]*\)|[\w$]+)\s*(?::[^=;{]+?)?=>\s*\{|^(?:async\s*)?function\b[^{]*\{/.exec(expr);
	return fn ? returnsIn(expr.slice(fn[0].length - 1)).join('\n') : expr;
}

/** Split call arguments or parameters at their own commas */
function splitTopLevel(code: string): string[] {
	const parts: string[] = [];
	let from = 0;
	for (let j = 0; j < code.length;) {
		const c = code.charAt(j);
		if (c === '"' || c === "'" || c === '`') j = stringEnd(code, j);
		else if (OPEN.includes(c)) j = closeOf(code, j);
		else {
			if (c === ',') {
				parts.push(code.slice(from, j));
				from = j + 1;
			}
			j++;
		}
	}
	parts.push(code.slice(from));
	return parts;
}

/** Compared with (=== 'light'), tested for (.includes('x')), a translation key (t('key')) or an object key ('key':) */
function notAnIcon(code: string, start: number, end: number): boolean {
	const before = code.slice(Math.max(0, start - 16), start);
	const after = code.slice(end, end + 8);
	return (
		/(?:[=!]==?|\bcase|\.(?:includes|startsWith|endsWith|has|indexOf|test|split)\(|(?<![\w$.])(?:t|tf|tr)\()\s*$/.test(
			before
		) || /^(?:\s*[=!]==?|:(?!:))/.test(after)
	);
}

/** The quoted names in a piece of code that can be icon names */
function namesIn(code: string): string[] {
	const out: string[] = [];
	for (let j = 0; j < code.length;) {
		const c = code.charAt(j);
		if (c === '"' || c === "'" || c === '`') {
			const end = stringEnd(code, j);
			const value = code.slice(j + 1, end - 1);
			if (NAME.test(value) && !notAnIcon(code, j, end)) out.push(value);
			j = end;
		} else if (c === '/' && code.charAt(j + 1) === '/') j = lineEnd(code, j);
		else if (c === '/' && code.charAt(j + 1) === '*') j = blockEnd(code, j);
		else j++;
	}
	return out;
}

/** Index of the > that ends the tag whose attributes start at i */
function tagEnd(code: string, i: number): number {
	const limit = Math.min(code.length, i + 4000);
	for (let j = i; j < limit;) {
		const c = code.charAt(j);
		if (c === '>') return j;
		if (c === '"' || c === "'") j = stringEnd(code, j);
		else if (c === '{') j = closeOf(code, j, limit);
		else j++;
	}
	return limit;
}

/** Index after the {/snippet} that closes the snippet whose head ends at i */
function snippetEnd(code: string, i: number): number {
	const marks = /\{#snippet\b|\{\/snippet\}/g;
	marks.lastIndex = i;
	let depth = 1;
	for (let m = marks.exec(code); m; m = marks.exec(code)) {
		depth += m[0] === '{/snippet}' ? -1 : 1;
		if (depth === 0) return m.index + m[0].length;
	}
	return code.length;
}

/** The body of a function or snippet whose parameter list closes at close; after is what follows it */
function bodyAfter(code: string, close: number, after: string, snippet: boolean): string {
	if (snippet) return code.slice(close, snippetEnd(code, close));
	let k = close + after.length;
	if (code.charAt(k - 1) !== '{') {
		while (/\s/.test(code.charAt(k))) k++;
		if (code.charAt(k) !== '{' && !after.includes('=>')) k = code.indexOf('{', k);
		if (k < 0) return '';
		if (code.charAt(k) !== '{') return expressionAt(code, k, ';');
		k++;
	}
	return code.slice(k - 1, closeOf(code, k - 1));
}

/** Whether a body draws the parameter as an icon: <Icon name={p}>, <Icon {name}>, someIcon={p} */
function drawsAsIcon(body: string, param: string): boolean {
	const bare = (expr: string) => expr.replace(/\s+/g, '') === `{${param}}`;
	for (const m of body.matchAll(ICON_TAG)) {
		const start = m.index + m[0].length;
		const tag = body.slice(start, tagEnd(body, start));
		for (const attr of tag.matchAll(/(?<![\w$:-])name=(?=\{)/g)) {
			const at = attr.index + attr[0].length;
			if (bare(tag.slice(at, closeOf(tag, at)))) return true;
		}
		if (param === 'name' && /(?<![\w$=])\{\s*name\s*\}/.test(tag)) return true;
	}
	for (const m of body.matchAll(ICON_ATTR)) {
		const at = m.index + m[0].length;
		if (body.charAt(at) === '{' && bare(body.slice(at, closeOf(body, at)))) return true;
	}
	return false;
}

/** Parameter positions that take an icon name, per function or snippet declared in the code */
function iconParams(code: string): Map<string, number> {
	const found = new Map<string, number>();
	for (const { re, body } of DECLARATIONS) {
		for (const m of code.matchAll(re)) {
			const fn = m[1];
			if (fn === undefined || KEYWORDS.has(fn) || found.has(fn)) continue;
			const open = m.index + m[0].length - 1;
			const close = closeOf(code, open);
			const after = body.exec(code.slice(close, close + 200));
			if (!after) continue;
			const params = splitTopLevel(code.slice(open + 1, close - 1)).map(
				(p) => /^\s*(?:\.\.\.)?([\w$]*)/.exec(p)?.[1] ?? ''
			);
			let at = params.findIndex((p) => ICONISH_WORD.test(p));
			if (at < 0) {
				const text = bodyAfter(code, close, after[0], m[0].startsWith('#snippet'));
				at = params.findIndex((p) => p !== '' && drawsAsIcon(text, p));
			}
			if (at >= 0) found.set(fn, at);
		}
	}
	return found;
}

/** The icon names written in one file's text, as written (meanings not yet turned into glyphs) */
export function iconNamesIn(text: string, file: string): string[] {
	const names = new Set<string>();
	const take = (code: string) => namesIn(code).forEach((n) => names.add(n));
	const ext = path.extname(file);

	let code = text;
	let css = '';
	if (ext === '.css') {
		code = '';
		css = text;
	} else if (ext === '.svelte' || ext === '.html') {
		css = [...text.matchAll(STYLE_BLOCK)].map((m) => m[1]).join('\n');
		code = text.replace(STYLE_BLOCK, '');
	}
	for (const m of css.matchAll(CSS_CONTENT)) if (m[2] !== undefined) names.add(m[2]);

	for (const m of code.matchAll(ICON_TAG)) {
		const start = m.index + m[0].length;
		const tag = code.slice(start, tagEnd(code, start));
		for (const attr of tag.matchAll(/(?<![\w$:-])name=(?=["'{])/g)) {
			const at = attr.index + attr[0].length;
			take(tag.charAt(at) === '{' ? tag.slice(at, closeOf(tag, at)) : tag.slice(at, stringEnd(tag, at)));
		}
	}
	for (const m of code.matchAll(ICON_ATTR)) {
		const at = m.index + m[0].length;
		take(code.charAt(at) === '{' ? code.slice(at, closeOf(code, at)) : code.slice(at, stringEnd(code, at)));
	}
	for (const m of code.matchAll(ICON_ASSIGN)) take(valueAt(code, m.index + m[0].length, ';,'));
	for (const m of code.matchAll(ICON_PROP)) take(valueAt(code, m.index + m[0].length, ';,'));
	for (const m of code.matchAll(ICON_FUNCTION)) {
		const close = closeOf(code, m.index + m[0].length - 1);
		const body = /^\s*(?::\s*[^{;=()]+?)?\{/.exec(code.slice(close, close + 200));
		if (body) {
			const open = close + body[0].length - 1;
			returnsIn(code.slice(open, closeOf(code, open))).forEach(take);
		}
	}
	for (const [fn, at] of iconParams(code)) {
		const call = new RegExp(String.raw`(?<![\w$])${fn.replace(/\$/g, '\\$')}\s*\(`, 'g');
		for (const m of code.matchAll(call)) {
			const open = m.index + m[0].length - 1;
			const arg = splitTopLevel(code.slice(open + 1, closeOf(code, open) - 1))[at];
			if (arg) take(arg);
		}
	}
	for (const m of code.matchAll(SPAN_TEXT)) if (m[1] !== undefined) names.add(m[1]);
	for (const m of code.matchAll(SPAN_EXPR)) {
		const at = m.index + m[0].length;
		take(code.charAt(at) === '{' ? code.slice(at, closeOf(code, at)) : expressionAt(code, at, ';,+'));
	}
	return [...names];
}

/** The ICONS meaning table of the kit's util/display.ts, read from its source */
export function readMeanings(): Record<string, string> {
	const text = fs.readFileSync(path.join(UI, 'kit/src/lib/util/display.ts'), 'utf8');
	const table = /export const ICONS = \{([^}]*)\}/.exec(text);
	if (!table) throw new Error('No ICONS table in kit/src/lib/util/display.ts');
	return Object.fromEntries(
		[...(table[1] ?? '').matchAll(/([\w$]+):\s*'([a-z0-9_]+)'/g)].map((m): [string, string] => [
			m[1] ?? '',
			m[2] ?? ''
		])
	);
}

/** The icon names a Go file of the server sends: the ones written as `Icon: "name"` */
export function serverIconNames(text: string): string[] {
	return [...text.matchAll(SERVER_ICON)].map((m) => m[1] ?? '');
}

function walkGo(dir: string, out: string[] = []): string[] {
	for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
		if (SKIP_DIRS.has(ent.name)) continue;
		const full = path.join(dir, ent.name);
		if (ent.isDirectory()) walkGo(full, out);
		else if (ent.name.endsWith('.go') && !ent.name.endsWith('_test.go')) out.push(full);
	}
	return out;
}

function walkFiles(dir: string, out: string[] = []): string[] {
	for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
		if (SKIP_DIRS.has(ent.name)) continue;
		const full = path.join(dir, ent.name);
		if (ent.isDirectory()) walkFiles(full, out);
		else if (SCAN_EXTS.has(path.extname(ent.name)) && !/\.min\.js$|\.(?:test|spec)\.[jt]s$/.test(ent.name))
			out.push(full);
	}
	return out;
}

/** Every glyph name the console may draw, with the files (relative to web-ui) that draw it */
export function collectCandidateIcons(): Map<string, Set<string>> {
	const meanings = readMeanings();
	const icons = new Map<string, Set<string>>();
	const add = (name: string, where: string) => {
		let files = icons.get(name);
		if (!files) icons.set(name, (files = new Set()));
		files.add(where);
	};
	for (const name of EXTRA_ICONS) add(name, '(EXTRA_ICONS)');
	for (const root of SCAN_ROOTS) {
		const dir = path.join(UI, root);
		if (!fs.existsSync(dir)) {
			if (root.startsWith('kit/'))
				throw new Error('web-ui/kit is missing: run "git submodule update --init web-ui/kit"');
			continue;
		}
		for (const file of fs.statSync(dir).isDirectory() ? walkFiles(dir) : [dir]) {
			const rel = path.relative(UI, file).split(path.sep).join('/');
			// RailIcon renders inline SVGs for the shell chrome, not Material Symbols font ligatures
			if (rel === 'kit/src/lib/shell/RailIcon.svelte') continue;
			// The Icon component turns meanings ("copy") into glyphs; files under static/ write glyphs
			const writesGlyphs = rel.startsWith('static/');
			const glyph = writesGlyphs ? (n: string) => n : (n: string) => meanings[n] ?? n;
			for (const name of iconNamesIn(fs.readFileSync(file, 'utf8'), rel)) add(glyph(name), rel);
		}
	}
	// Absent when web-ui is checked out alone
	const server = path.join(UI, SERVER_ROOT);
	if (fs.existsSync(server))
		for (const file of walkGo(server)) {
			const rel = path.relative(UI, file).split(path.sep).join('/');
			for (const name of serverIconNames(fs.readFileSync(file, 'utf8'))) add(name, rel);
		}
	return icons;
}
