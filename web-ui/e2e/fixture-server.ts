/**
 * A stand-in for the NeoPBX server, for the kit's browser tests and
 * screenshots: it serves the build in build/ and answers the addresses
 * API-NEEDS.md lists with the answers in tests/fixtures, as a signed-in
 * owner; a browser with the cookie neopbx_fixture_session=signed-out sees
 * a server without a session instead, so the sign-in page draws. It writes /console-boot.js the way the server must: the head in
 * boot/console-boot.js, the boot object as JSON, and ");".
 *
 *   node e2e/fixture-server.ts [port]     (Node 22.18 or newer runs it as it is)
 *
 * Writes are answered with { success: true } and change nothing; the
 * people pages' routes answer their own fixtures (fixture-accounts.ts). It
 * is a test tool: it listens on 127.0.0.1 only.
 */
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { accountsAnswer } from './fixture-accounts.ts';

const UI = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const BUILD = path.join(UI, 'build');
const FIXTURES = path.join(UI, 'tests', 'fixtures');
const FILES = path.join(UI, '..', 'neopbx-server', 'console', 'static', 'files');
const LANG = path.join(FILES, 'lang');

const port = Number(process.argv[2] ?? process.env.NEOPBX_FIXTURE_PORT ?? 4173);

type Tree = { [k: string]: string | Tree };

const fixture = (name: string): unknown => JSON.parse(fs.readFileSync(path.join(FIXTURES, name), 'utf8'));
const palettes = JSON.parse(
	fs.readFileSync(path.join(FILES, 'config', 'theme-palettes.json'), 'utf8')
) as Record<'light' | 'dark', Record<string, string>>;

/** A language's strings merged over English, as the server sends them */
function strings(lang: string): Tree {
	const read = (code: string): Tree =>
		JSON.parse(fs.readFileSync(path.join(LANG, `${code}.json`), 'utf8')) as Tree;
	const merge = (base: Tree, over: Tree): Tree => {
		const out: Tree = { ...base };
		for (const [k, v] of Object.entries(over)) {
			const b = out[k];
			out[k] = typeof v === 'object' && typeof b === 'object' ? merge(b, v) : v;
		}
		return out;
	};
	const known = /^[a-z]{2}(-[A-Z]{2})?$/.test(lang) && fs.existsSync(path.join(LANG, `${lang}.json`));
	return known && lang !== 'en' ? merge(read('en'), read(lang)) : read('en');
}

/** The languages the sign-in page offers, from the meta block of each language file */
function languages(): { languages: unknown[]; default: string } {
	const list = fs
		.readdirSync(LANG)
		.filter((f) => f.endsWith('.json'))
		.map(
			(f) =>
				(JSON.parse(fs.readFileSync(path.join(LANG, f), 'utf8')) as { meta: Record<string, string> }).meta
		)
		.map((m) => ({ code: m.lang, name: m.name, native_name: m.native_name, rtl: m.direction === 'rtl' }))
		.sort((a, b) => String(a.code).localeCompare(String(b.code)));
	return { languages: list, default: 'en' };
}

/** Whether the browser asked for a server without a session (signedOutCookie) */
const signedOutCookie = 'neopbx_fixture_session=signed-out';
function signedOut(req: http.IncomingMessage): boolean {
	return (req.headers.cookie ?? '').split(/;\s*/).includes(signedOutCookie);
}

/** The boot object of /console-boot.js; `lang` from the neopbx_lang cookie, English by default */
function bootObject(lang: string, signedIn = true): Record<string, unknown> {
	const rtl = lang === 'ar';
	return {
		lang,
		dir: rtl ? 'rtl' : 'ltr',
		theme_mode: 'system',
		palettes,
		branding_revision: '1',
		app_name: 'NeoPBX',
		signed_in: signedIn,
		strings_url: `/api/console/strings/${lang}`,
		public_paths: ['/login', '/setup', '/error']
	};
}

function bootScript(lang: string, signedIn = true): string {
	const head = fs.readFileSync(path.join(UI, 'boot', 'console-boot.js'), 'utf8').trimEnd();
	return `${head}(${JSON.stringify(bootObject(lang, signedIn)).replaceAll('<', '\\u003c')});\n`;
}

/** The palettes as the variables tokens.css reads */
function brandingCss(): string {
	const name = (k: string) => '--' + k.replace(/[A-Z]/g, (c) => '-' + c.toLowerCase());
	const block = (sel: string, p: Record<string, string>) =>
		`${sel} {\n${Object.entries(p)
			.map(([k, v]) => `\t${name(k)}: ${v};`)
			.join('\n')}\n}\n`;
	return (
		block(":root[data-theme='light']", palettes.light) + block(":root[data-theme='dark']", palettes.dark)
	);
}

const TYPES: Record<string, string> = {
	'.html': 'text/html; charset=utf-8',
	'.js': 'application/javascript; charset=utf-8',
	'.css': 'text/css; charset=utf-8',
	'.json': 'application/json',
	'.svg': 'image/svg+xml',
	'.ttf': 'font/ttf',
	'.woff2': 'font/woff2',
	'.png': 'image/png',
	'.txt': 'text/plain; charset=utf-8'
};

function send(res: http.ServerResponse, status: number, type: string, body: string | Buffer): void {
	res.writeHead(status, { 'Content-Type': type, 'Cache-Control': 'no-store' });
	res.end(body);
}

const json = (res: http.ServerResponse, status: number, body: unknown) =>
	send(res, status, 'application/json', JSON.stringify(body));

function langOf(req: http.IncomingMessage): string {
	const m = /(?:^|;\s*)neopbx_lang=([a-zA-Z-]+)/.exec(req.headers.cookie ?? '');
	return m?.[1] ?? 'en';
}

async function api(req: http.IncomingMessage, res: http.ServerResponse, url: URL): Promise<void> {
	const p = url.pathname;
	// The people pages' answers (e2e/fixture-accounts.ts)
	if (await accountsAnswer(req, res, url)) return;
	if (req.method !== 'GET') {
		json(res, 200, { success: true });
		return;
	}
	const lang = /^\/api\/console\/strings\/([\w-]+)$/.exec(p);
	if (lang) return json(res, 200, strings(lang[1] ?? 'en'));
	// What the sign-in page asks, as a server without mail, passkeys or other providers answers it
	if (p === '/api/auth/state')
		return json(res, 200, {
			success: true,
			data: {
				setup_needed: false,
				signed_in: !signedOut(req),
				must_enrol: false,
				csrf_token: 'fixture-csrf-token',
				password_reset: false,
				passkey_sign_in: false,
				setup_code_required: false
			}
		});
	if (p === '/api/auth/sign-in-options')
		return json(res, 200, { success: true, data: { providers: [], directory: false } });
	if (p === '/api/i18n/languages') return json(res, 200, { success: true, data: languages() });
	const answers: Record<string, string> = {
		'/api/console/bootstrap': 'bootstrap.json',
		'/api/notifications': 'notifications.json',
		'/api/auth/verify': 'verify.json',
		'/api/search': 'search.json',
		'/api/users/avatars': 'avatars.json',
		// The start page and the call pages (recorded with a simulated Asterisk)
		'/api/console/home': 'home/running.json',
		'/api/overview': 'calls/overview.json',
		'/api/calls': 'calls/calls.json',
		'/api/calls/live': 'calls/live.json',
		'/api/supervisor/live': 'calls/supervisor-live.json',
		'/api/supervisor/live/people': 'calls/supervisor-live-people.json',
		'/api/me/queue-missed': 'calls/queue-missed.json',
		'/api/calls/filters': 'calls/filters.json',
		// An account's page asks for the person's extension
		'/api/extensions': 'extensions/extension-of-account.json'
	};
	const file = answers[p];
	if (file) return json(res, 200, fixture(file));
	json(res, 404, { success: false, error: 'Not found', code: 'not_found' });
}

function staticFile(res: http.ServerResponse, pathname: string): void {
	let rel: string;
	try {
		rel = decodeURIComponent(pathname).replace(/^\/+/, '');
	} catch {
		// An address that cannot be decoded (/%E0%A4%A) is the caller's mistake, not the server's end
		send(res, 400, 'text/plain; charset=utf-8', 'Bad request');
		return;
	}
	const file = path.resolve(BUILD, rel);
	const inside = file === BUILD || file.startsWith(BUILD + path.sep);
	if (inside && rel && fs.existsSync(file) && fs.statSync(file).isFile()) {
		send(res, 200, TYPES[path.extname(file)] ?? 'application/octet-stream', fs.readFileSync(file));
		return;
	}
	// The app's fallback page answers every other address; the app shows its own 404
	send(res, 200, TYPES['.html']!, fs.readFileSync(path.join(BUILD, 'index.html')));
}

const server = http.createServer((req, res) => {
	const url = new URL(req.url ?? '/', 'http://localhost');
	// As the server answers it; the browser tests wait for it
	if (url.pathname === '/api/health')
		return send(res, 200, TYPES['.json']!, JSON.stringify({ success: true, data: { status: 'ok' } }));
	if (url.pathname === '/console-boot.js')
		return send(res, 200, TYPES['.js']!, bootScript(langOf(req), !signedOut(req)));
	if (url.pathname === '/css/branding.css') return send(res, 200, TYPES['.css']!, brandingCss());
	if (url.pathname === '/branding/favicon.svg')
		return send(
			res,
			200,
			TYPES['.svg']!,
			fs.readFileSync(path.join(UI, 'static', 'img', 'brand', 'favicon.svg'))
		);
	if (url.pathname.startsWith('/api/')) {
		void api(req, res, url);
		return;
	}
	staticFile(res, url.pathname);
});

// /ws/console-events: the handshake, then an open socket that sends nothing
server.on('upgrade', (req, socket) => {
	const key = req.headers['sec-websocket-key'];
	if (req.url?.split('?')[0] !== '/ws/console-events' || typeof key !== 'string') {
		socket.destroy();
		return;
	}
	const accept = crypto
		.createHash('sha1')
		.update(key + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11')
		.digest('base64');
	socket.write(
		'HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n' +
			`Sec-WebSocket-Accept: ${accept}\r\n\r\n`
	);
	socket.on('error', () => socket.destroy());
});

if (!fs.existsSync(path.join(BUILD, 'index.html'))) {
	console.error('No build: run "NEOPBX_KIT=1 npm run build" first.');
	process.exit(1);
}
server.listen(port, '127.0.0.1', () => console.warn(`fixture server on http://localhost:${port}`));
