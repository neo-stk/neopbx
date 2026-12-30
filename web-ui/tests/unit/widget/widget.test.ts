import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest';

// The live chat widget's script (neopbx-server/widget/assets/widget.js):
// plain JavaScript without a build, loaded here as a page would, but
// without booting from a script tag.

type WidgetLib = {
	pickLanguage(list: string[]): string;
	sha256(text: string): number[];
	zeroBits(h: number[], bits: number): boolean;
	solve(token: string, bits: number, done: (answer: string) => void): void;
	Widget: new (
		base: string,
		key: string,
		mount: HTMLElement
	) => {
		start(): Promise<void>;
		launcher: HTMLButtonElement;
		panel: HTMLElement;
	};
};
type CallLib = {
	start(o: { base: string; grant: Record<string, string>; onstate: (s: string) => void }): {
		hangup(): void;
		mute(on: boolean): void;
	};
	parse(text: string): { status?: number; method?: string; headers: Record<string, string[]>; body: string };
};

const assets = path.resolve(__dirname, '../../../../neopbx-server/widget/assets');
const asset = (name: string) => readFileSync(path.join(assets, name), 'utf8');
const en = JSON.parse(asset('lang/en.json'));
const ar = JSON.parse(asset('lang/ar.json'));
let lib: WidgetLib;
let call: CallLib;

beforeAll(() => {
	(window as unknown as { __neopbxWidgetNoBoot: boolean }).__neopbxWidgetNoBoot = true;
	// Run the scripts as classic scripts, the way a page loads them.
	window.eval(asset('widget.js'));
	window.eval(asset('call.js'));
	lib = (window as unknown as { NeoPBXWidget: WidgetLib }).NeoPBXWidget;
	call = (window as unknown as { NeoPBXWidgetCall: CallLib }).NeoPBXWidgetCall;
});

function hex(words: number[]): string {
	return words.map((w) => (w >>> 0).toString(16).padStart(8, '0')).join('');
}

describe('the proof of work', () => {
	test('hashes like SHA-256', () => {
		for (const text of ['', 'abc', 'a'.repeat(55), 'a'.repeat(56), 'a'.repeat(200), 'Grüße, 你好:42']) {
			expect(hex(lib.sha256(text))).toBe(createHash('sha256').update(text, 'utf8').digest('hex'));
		}
	});

	test('finds an answer the server accepts', async () => {
		const challenge = '1.1796565520.10.abc.def';
		const answer = await new Promise<string>((resolve) => lib.solve(challenge, 10, resolve));
		const sum = createHash('sha256').update(`${challenge}:${answer}`).digest();
		expect(sum.readUInt32BE(0) >>> 22).toBe(0);
	});
});

describe('the language', () => {
	test.each([
		[['de-DE', 'en'], 'de'],
		[['zh-Hant-TW'], 'zh-TW'],
		[['zh-CN'], 'zh'],
		[['no'], 'nb'],
		[['pt-BR'], 'pt'],
		[['xx', 'fr-CA'], 'fr'],
		[['tlh'], 'en']
	])('%j is %s', (list, want) => {
		expect(lib.pickLanguage(list)).toBe(want);
	});
});

type Reply = { status?: number; body: unknown };

// server answers the widget's requests from a table of paths. A form
// (a file) comes as its entries in order.
function server(routes: Record<string, (body: Record<string, unknown>) => Reply | Promise<Reply>>) {
	const calls: {
		path: string;
		body: Record<string, unknown>;
		init?: RequestInit;
		form?: [string, FormDataEntryValue][];
	}[] = [];
	const fetch = vi.fn(async (url: string, init?: RequestInit) => {
		const path = new URL(url).pathname;
		const form = init?.body instanceof FormData ? [...init.body.entries()] : undefined;
		const body = init?.body && !form ? JSON.parse(String(init.body)) : {};
		calls.push({ path, body, init, form });
		const key = Object.keys(routes).find((k) => path.endsWith(k));
		const r = key ? await routes[key]!(body) : { status: 404, body: { success: false, code: 'not_found' } };
		return new Response(JSON.stringify(r.body), { status: r.status ?? 200 });
	});
	vi.stubGlobal('fetch', fetch);
	return calls;
}

const look = {
	color: '#1f5fbf',
	position: 'end',
	style: 'bubble',
	theme: 'auto',
	show_on_mobile: true,
	agent_display: 'first',
	agent_name: '',
	agent_picture: 'agreed',
	font: 'system',
	animation: 'none'
};
function config(over: Record<string, unknown> = {}) {
	return {
		success: true,
		data: {
			name: 'Website',
			language: 'en',
			online: true,
			call_online: false,
			texts: { title: '', greeting_online: '', greeting_offline: '', privacy_notice: '' },
			look,
			icon: '',
			prechat: { name: 'optional', email: 'off', phone: 'off' },
			offline_form: true,
			ratings_enabled: true,
			transcript_enabled: true,
			challenge: 'off',
			max_message_runes: 2000,
			...over
		}
	};
}

async function mounted() {
	const host = document.createElement('div');
	document.body.appendChild(host);
	let root!: ShadowRoot;
	host.attachShadow = () => {
		root = HTMLElement.prototype.attachShadow.call(host, { mode: 'open' });
		return root;
	};
	const w = new lib.Widget('https://pbx.fernhill.example', 'k1', host);
	await w.start();
	return { w, root: () => root };
}

beforeEach(() => {
	sessionStorage.clear();
	document.body.textContent = '';
	vi.unstubAllGlobals();
});

describe('the widget', () => {
	test('opens a chat, sends with the token and shows answers as text', async () => {
		const hostile = '<img src=x onerror="window.pwned=1">';
		let polls = 0;
		const calls = server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 201, body: { success: true, data: { token: 'npv_t', waiting: true } } }),
			'/poll': () => {
				polls++;
				return polls === 1
					? {
							body: {
								success: true,
								data: {
									messages: [
										{ id: '2', direction: 'out', author: 'Mira', text: hostile, code: '', created_at: '' }
									],
									ended: false,
									waiting: false
								}
							}
						}
					: { body: { success: true, data: { messages: [], ended: true, waiting: false } } };
			}
		});
		const { w, root } = await mounted();
		expect(w.launcher.getAttribute('aria-label')).toBe(en.open);
		expect(w.panel.hidden).toBe(true);
		w.launcher.click();
		expect(w.panel.hidden).toBe(false);
		expect(w.launcher.getAttribute('aria-expanded')).toBe('true');
		const form = root().querySelector('form') as HTMLFormElement;
		(form.querySelector('input[name=name]') as HTMLInputElement).value = 'Pia';
		(form.querySelector('textarea') as HTMLTextAreaElement).value = 'Hello';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().textContent).toContain(hostile));
		expect(root().querySelector('img')).toBeNull();
		expect((window as unknown as { pwned?: number }).pwned).toBeUndefined();
		const start = calls.find((c) => c.path.endsWith('/sessions'))!;
		expect(start.body).toMatchObject({ name: 'Pia', text: 'Hello', language: 'en' });
		expect(start.init?.credentials).toBe('omit');
		expect(new Headers(start.init?.headers).get('Content-Type')).toMatch(/^text\/plain/);
		expect(sessionStorage.getItem('neopbx-widget:k1')).toBeNull();
		await vi.waitFor(() => expect(root().textContent).toContain(en.rate_question));
		const poll = calls.find((c) => c.path.endsWith('/poll'))!;
		expect(poll.body.token).toBe('npv_t');
		expect(document.cookie).toBe('');
	});

	test("shows the widget's own icon, and the speech bubble when it does not load", async () => {
		server({
			'/config': () => ({ body: config({ icon: 'abc123' }) }),
			'/lang/en.json': () => ({ body: en })
		});
		const { w } = await mounted();
		const img = w.launcher.querySelector('img')!;
		expect(img.src).toBe('https://pbx.fernhill.example/widget/v1/w/k1/icon?v=abc123');
		// The request then carries the page's origin, which the server checks
		expect(img.crossOrigin).toBe('anonymous');
		expect(w.launcher.querySelector('svg')).toBeNull();
		img.dispatchEvent(new Event('error'));
		expect(w.launcher.querySelector('img')).toBeNull();
		expect(w.launcher.querySelector('svg')).not.toBeNull();
	});

	test("puts the agent's picture before their name and asks for each picture once", async () => {
		const answer = (id: string, author: string, picture: string) => ({
			id,
			direction: 'out',
			author,
			text: `Line ${id}`,
			code: '',
			created_at: '',
			picture
		});
		let polls = 0;
		const calls = server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': () => {
				const messages =
					polls++ === 0
						? [answer('2', 'Mira', 'p1'), answer('3', 'Mira', 'p1'), answer('4', 'Ben', 'p2')]
						: [];
				return { body: { success: true, data: { messages, ended: polls > 1, waiting: false } } };
			},
			'/picture': (body) => (body.picture === 'p1' ? { body: 'image' } : { status: 404, body: {} })
		});
		vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:mira' }));
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		const { root } = await mounted();
		await vi.waitFor(() => expect(root().textContent).toContain('Line 4'));
		await vi.waitFor(() => expect(root().querySelectorAll('.a img')).toHaveLength(2));
		const names = [...root().querySelectorAll('.m .a')];
		expect(names.map((n) => n.textContent)).toEqual(['Mira', 'Mira', 'Ben']);
		expect(names.map((n) => n.querySelector('img')?.src)).toEqual(['blob:mira', 'blob:mira', undefined]);
		const asked = calls.filter((c) => c.path.endsWith('/picture')).map((c) => c.body);
		expect(asked).toEqual([
			{ token: 'npv_t', picture: 'p1' },
			{ token: 'npv_t', picture: 'p2' }
		]);
	});

	test("takes an agent's picture off their earlier answers once they took their word back", async () => {
		const answer = (id: string, author: string, picture: string) => ({
			id,
			direction: 'out',
			author,
			text: `Line ${id}`,
			code: '',
			created_at: '',
			picture
		});
		const rounds = [[answer('2', 'Mira', 'p1'), answer('3', 'Ben', 'p2')], [answer('4', 'Mira', '')], []];
		server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': async () => {
				// The second answer comes once both pictures show
				if (rounds.length === 2)
					await vi.waitFor(() => expect(root().querySelectorAll('.a img')).toHaveLength(2));
				const messages = rounds.shift() ?? [];
				return { body: { success: true, data: { messages, ended: rounds.length === 0, waiting: false } } };
			},
			'/picture': () => ({ body: 'image' })
		});
		vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:face' }));
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		const { root } = await mounted();
		await vi.waitFor(() => expect(root().textContent).toContain('Line 4'));
		const faces = [...root().querySelectorAll('.m .a')].map((n) => [n.textContent, !!n.querySelector('img')]);
		expect(faces).toEqual([
			['Mira', false],
			['Ben', true],
			['Mira', false]
		]);
	});

	test('loads a font only when its look has one, and only from the server', async () => {
		document.head.querySelectorAll('link').forEach((x) => x.remove());
		const with_ = (font: string) =>
			server({
				'/config': () => ({ body: config({ look: { ...look, font } }) }),
				'/lang/en.json': () => ({ body: en })
			});
		document.body.style.fontFamily = 'Fernhill, serif';
		with_('website');
		const { root } = await mounted();
		expect((root().querySelector('.w') as HTMLElement).style.getPropertyValue('--f')).toBe('Fernhill, serif');
		document.body.style.fontFamily = '';
		with_('serif');
		await mounted();
		expect(document.head.querySelector('link')).toBeNull();
		with_('ibm_plex_sans');
		await mounted();
		expect([...document.head.querySelectorAll('link')].map((x) => x.href)).toEqual([
			'https://pbx.fernhill.example/widget/v1/font.css'
		]);
	});

	test('shows the offline form when nobody is there', async () => {
		const calls = server({
			'/config': () => ({ body: config({ online: false }) }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/offline': () => ({ status: 201, body: { success: true, data: { done: true } } })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		expect(root().textContent).toContain(en.greeting_offline);
		const form = root().querySelector('form') as HTMLFormElement;
		const fields = ['name', 'email'].map((n) => form.querySelector(`input[name=${n}]`) as HTMLInputElement);
		expect(fields.every((f) => f.required)).toBe(true);
		fields[0]!.value = 'Pia';
		fields[1]!.value = 'pia@fernhill.example';
		(form.querySelector('textarea') as HTMLTextAreaElement).value = 'Call me';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().textContent).toContain(en.offline_sent));
		expect(calls.find((c) => c.path.endsWith('/offline'))!.body).toMatchObject({
			name: 'Pia',
			email: 'pia@fernhill.example',
			text: 'Call me'
		});
	});

	test('a full widget asks the visitor to try later and offers only the offline form', async () => {
		server({
			'/config': () => ({ body: config({ busy: true }) }),
			'/lang/en.json': () => ({ body: en })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		expect(root().textContent).toContain(en.busy);
		expect(root().querySelectorAll('form')).toHaveLength(1);
		expect(root().querySelector('button.pr')?.textContent).toBe(en.offline_send);
	});

	test('a full widget without an offline form shows no form', async () => {
		server({
			'/config': () => ({ body: config({ busy: true, offline_form: false }) }),
			'/lang/en.json': () => ({ body: en })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		expect(root().textContent).toContain(en.busy);
		expect(root().querySelector('form')).toBeNull();
	});

	test('a chat nobody answered in time ends with the offline form', async () => {
		let polls = 0;
		server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 201, body: { success: true, data: { token: 'npv_t', waiting: true } } }),
			'/poll': () => {
				polls++;
				const messages =
					polls === 1
						? [{ id: '2', direction: 'system', author: '', text: '', code: 'missed', created_at: '' }]
						: [];
				return { body: { success: true, data: { messages, ended: true, waiting: true } } };
			}
		});
		const { w, root } = await mounted();
		w.launcher.click();
		const form = root().querySelector('form') as HTMLFormElement;
		(form.querySelector('textarea') as HTMLTextAreaElement).value = 'Hello';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().textContent).toContain(en.missed));
		await vi.waitFor(() => expect(root().querySelector('button.pr')?.textContent).toBe(en.offline_send));
		expect(root().textContent).not.toContain(en.rate_question);
	});

	test('a chat the server no longer knows offers a new one with what the visitor was writing', async () => {
		sessionStorage.setItem('neopbx-widget:k1', 'npv_old');
		let gone = () => {};
		const calls = server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/poll': () =>
				new Promise((resolve) => {
					gone = () => resolve({ status: 404, body: { success: false, code: 'widget_session_not_found' } });
				})
		});
		const { root } = await mounted();
		await vi.waitFor(() => expect(calls.some((c) => c.path.endsWith('/poll'))).toBe(true));
		(root().querySelector('textarea') as HTMLTextAreaElement).value = 'Where is my';
		gone();
		await vi.waitFor(() => expect(root().textContent).toContain(en.error_ended));
		expect(root().querySelector('textarea')).toBeNull();
		[...root().querySelectorAll('button')].find((b) => b.textContent === en.new_chat)!.click();
		expect((root().querySelector('textarea') as HTMLTextAreaElement).value).toBe('Where is my');
	});

	test('the rating of one chat is not sent for the next', async () => {
		const calls = server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 201, body: { success: true, data: { token: 'npv_t', waiting: true } } }),
			'/rating': () => ({ body: { success: true, data: {} } }),
			'/poll': () => ({
				body: {
					success: true,
					data: {
						messages: [{ id: '2', direction: 'out', author: 'Mira', text: 'Hi', code: '', created_at: '' }],
						ended: true,
						waiting: false
					}
				}
			})
		});
		const { w, root } = await mounted();
		const button = (text: string) =>
			[...root().querySelectorAll('button')].find((b) => b.textContent === text);
		const chat = async () => {
			(root().querySelector('textarea') as HTMLTextAreaElement).value = 'Hello';
			root()
				.querySelector('form')!
				.dispatchEvent(new Event('submit', { cancelable: true }));
			await vi.waitFor(() => expect(button(en.rate_good)).toBeDefined());
		};
		const rate = () =>
			button(en.rate_send)!
				.closest('form')!
				.dispatchEvent(new Event('submit', { cancelable: true }));
		const ratings = () => calls.filter((c) => c.path.endsWith('/rating')).length;
		w.launcher.click();
		await chat();
		button(en.rate_good)!.click();
		rate();
		expect(ratings()).toBe(1);
		button(en.new_chat)!.click();
		await chat();
		rate();
		expect(ratings()).toBe(1);
	});

	test('a refusal as busy says to try later', async () => {
		server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 429, body: { success: false, code: 'widget_busy', error: 'x' } })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		const form = root().querySelector('form') as HTMLFormElement;
		(form.querySelector('textarea') as HTMLTextAreaElement).value = 'Hello';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().querySelector('[role=alert]')?.textContent).toBe(en.busy));
	});

	test('a refusal as offline offers the offline form with what the visitor wrote', async () => {
		const calls = server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 409, body: { success: false, code: 'widget_offline', error: 'x' } }),
			'/offline': () => ({ status: 201, body: { success: true, data: { done: true } } })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		const start = root().querySelector('form') as HTMLFormElement;
		(start.querySelector('textarea') as HTMLTextAreaElement).value = 'Is the backup plan monthly?';
		start.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().querySelector('button.pr')?.textContent).toBe(en.offline_send));
		expect(root().textContent).toContain(en.error_offline);
		expect(root().querySelectorAll('form')).toHaveLength(1);
		const form = root().querySelector('form') as HTMLFormElement;
		expect((form.querySelector('textarea') as HTMLTextAreaElement).value).toBe('Is the backup plan monthly?');
		(form.querySelector('input[name=name]') as HTMLInputElement).value = 'Pia';
		(form.querySelector('input[name=email]') as HTMLInputElement).value = 'pia@fernhill.example';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().textContent).toContain(en.offline_sent));
		expect(calls.find((c) => c.path.endsWith('/offline'))!.body).toMatchObject({
			text: 'Is the backup plan monthly?'
		});
	});

	test('reads right to left in Arabic and keeps the page out', async () => {
		server({
			'/config': () => ({ body: config({ language: 'ar' }) }),
			'/lang/ar.json': () => ({ body: ar })
		});
		const { root } = await mounted();
		const w = root().querySelector('.w') as HTMLElement;
		expect(w.getAttribute('dir')).toBe('rtl');
		expect(w.getAttribute('lang')).toBe('ar');
		expect(root().querySelector('button.l')?.getAttribute('aria-label')).toBe(ar.open);
	});

	test('says why when the server refuses', async () => {
		server({
			'/config': () => ({ body: config() }),
			'/lang/en.json': () => ({ body: en }),
			'/challenge': () => ({ body: { success: true, data: { kind: 'off', token: '', bits: 0 } } }),
			'/sessions': () => ({ status: 429, body: { success: false, code: 'widget_rate_limited', error: 'x' } })
		});
		const { w, root } = await mounted();
		w.launcher.click();
		const form = root().querySelector('form') as HTMLFormElement;
		(form.querySelector('textarea') as HTMLTextAreaElement).value = 'Hello';
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(root().querySelector('[role=alert]')?.textContent).toBe(en.error_rate));
	});
});

describe('the visitor’s files', () => {
	const files = { enabled: true, types: ['.png', '.txt'], max_bytes: 2048, max_per_message: 5 };
	const ok = (data: unknown, status = 200): Reply => ({ status, body: { success: true, data } });

	// A running chat: the token is in the tab, the poll waits.
	async function chat(
		routes: Record<string, (body: Record<string, unknown>) => Reply | Promise<Reply>>,
		cfg = {}
	) {
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		const calls = server({
			'/config': () => ({ body: config({ files, ...cfg }) }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': () => new Promise<Reply>(() => {}),
			...routes
		});
		const m = await mounted();
		return { calls, root: m.root };
	}

	function choose(root: ShadowRoot, list: File[]) {
		const pick = root.querySelector('input[type=file]') as HTMLInputElement;
		Object.defineProperty(pick, 'files', { value: list, configurable: true });
		pick.dispatchEvent(new Event('change'));
	}
	const lines = (root: ShadowRoot) => [...root.querySelectorAll('ul.fl li')].map((li) => li.textContent);

	test('checks the files in the browser, uploads them one at a time with the token first, and sends a message of files alone by name', async () => {
		let n = 0;
		let open = 0;
		let most = 0;
		const { calls, root } = await chat({
			// The server reads one upload of an address at a time.
			'/files': async () => {
				n++;
				most = Math.max(most, ++open);
				await new Promise((done) => setTimeout(done, 20));
				open--;
				return ok(
					{
						id: String(40 + n),
						name: n === 1 ? 'router.png' : 'notes.txt',
						media_type: 'x',
						size_bytes: n === 1 ? 70 : 1536
					},
					201
				);
			},
			'/messages': (b) =>
				ok(
					{
						id: '9',
						direction: 'in',
						author: '',
						text: b.text,
						code: '',
						created_at: '',
						files: [
							{ name: 'router.png', size_bytes: 70 },
							{ name: 'notes.txt', size_bytes: 1536 }
						]
					},
					201
				)
		});
		const r = root();
		const attach = r.querySelector('button.at') as HTMLButtonElement;
		expect(attach.getAttribute('aria-label')).toBe(en.file_attach);
		expect((r.querySelector('input[type=file]') as HTMLInputElement).accept).toBe('.png,.txt');
		expect(r.querySelector('ul.fl')?.getAttribute('aria-label')).toBe(en.file_list);
		choose(r, [
			new File([new Uint8Array(70)], 'router.png', { type: 'image/png' }),
			new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' }),
			new File([new Uint8Array(4096)], 'scan.png', { type: 'image/png' }),
			new File(['The router blinks.'], 'notes.TXT')
		]);
		expect(lines(r)[1]).toContain(en.file_type);
		expect(lines(r)[2]).toContain('Files can be up to 2 KB.');
		expect(r.querySelectorAll('ul.fl [role=alert]')).toHaveLength(2);
		await vi.waitFor(() => expect(lines(r)[0]).toBe('router.png70 B×'));
		await vi.waitFor(() => expect(lines(r)[3]).toBe('notes.TXT1.5 KB×'));
		const uploads = calls.filter((c) => c.path.endsWith('/files'));
		expect(uploads).toHaveLength(2);
		expect(most).toBe(1);
		expect(uploads[0]!.form!.map(([k]) => k)).toEqual(['token', 'file']);
		expect(uploads[0]!.form![0]![1]).toBe('npv_t');
		expect(uploads[0]!.init?.headers).toBeUndefined();
		expect(uploads[0]!.init?.credentials).toBe('omit');
		const remove = r.querySelectorAll('ul.fl button')[0] as HTMLButtonElement;
		expect(remove.getAttribute('aria-label')).toBe('Remove router.png');
		// Without text: the files alone.
		const form = r.querySelector('form.f') as HTMLFormElement;
		form.dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() =>
			expect(r.querySelector('.m.in')?.textContent).toBe('Yourouter.png 70 Bnotes.txt 1.5 KB')
		);
		expect(calls.find((c) => c.path.endsWith('/messages'))!.body).toEqual({
			token: 'npv_t',
			text: '',
			files: ['41', '42']
		});
		expect(r.querySelectorAll('ul.fl li')).toHaveLength(0);
		expect((r.querySelector('ul.fl') as HTMLElement).hidden).toBe(true);
		expect(r.querySelector('a, img')).toBeNull();
	});

	test('takes five files a message, removes one before sending, and says why the server refused one', async () => {
		let n = 0;
		const { calls, root } = await chat({
			'/files': () => {
				n++;
				return n === 2
					? { status: 409, body: { success: false, code: 'widget_files_off', error: 'x' } }
					: ok({ id: String(n), name: 'a.txt', media_type: 'x', size_bytes: 1 }, 201);
			},
			'/messages': (b) =>
				ok({ id: '9', direction: 'in', author: '', text: b.text, code: '', created_at: '', files: [] }, 201)
		});
		const r = root();
		choose(r, [new File(['a'], 'a.txt'), new File(['b'], 'b.txt')]);
		await vi.waitFor(() => expect(lines(r)[1]).toContain(en.file_off));
		await vi.waitFor(() => expect(lines(r)[0]).toBe('a.txt1 B×'));
		// A new choice drops the refused line; the sixth file is refused.
		choose(
			r,
			['c', 'd', 'e', 'f', 'g'].map((x) => new File([x], `${x}.txt`))
		);
		expect(lines(r)).toHaveLength(6);
		expect(lines(r)[5]).toContain('Up to 5 files a message.');
		await vi.waitFor(() => expect(r.querySelectorAll('ul.fl li[aria-busy]')).toHaveLength(0));
		(r.querySelectorAll('ul.fl button')[0] as HTMLButtonElement).click();
		expect(lines(r)).toHaveLength(5);
		(r.querySelector('textarea') as HTMLTextAreaElement).value = 'Two of them';
		(r.querySelector('form.f') as HTMLFormElement).dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(calls.some((c) => c.path.endsWith('/messages'))).toBe(true));
		expect(calls.find((c) => c.path.endsWith('/messages'))!.body.files).toEqual(['3', '4', '5', '6']);
	});

	test('a message the server refuses for a file says so', async () => {
		const { root } = await chat({
			'/files': () => ok({ id: '5', name: 'a.txt', media_type: 'x', size_bytes: 1 }, 201),
			'/messages': () => ({ status: 404, body: { success: false, code: 'chat_file_not_found', error: 'x' } })
		});
		const r = root();
		choose(r, [new File(['a'], 'a.txt')]);
		await vi.waitFor(() => expect(lines(r)[0]).toBe('a.txt1 B×'));
		(r.querySelector('form.f') as HTMLFormElement).dispatchEvent(new Event('submit', { cancelable: true }));
		await vi.waitFor(() => expect(r.querySelector('p.e[role=alert]')?.textContent).toBe(en.file_gone));
	});

	test('a widget without files offers none', async () => {
		const { root } = await chat(
			{},
			{ files: { enabled: false, types: [], max_bytes: 0, max_per_message: 0 } }
		);
		expect(root().querySelector('textarea')).not.toBeNull();
		expect(root().querySelector('button.at, input[type=file]')).toBeNull();
	});
});

describe('the offer of a call', () => {
	const T0 = Date.parse('2026-12-17T09:00:00Z');
	const at = (s: number) => new Date(T0 + s * 1000).toISOString();
	const msg = (id: string, direction: string, s: number, text = '') => ({
		id,
		direction,
		author: direction === 'out' ? 'Mira' : '',
		text,
		code: '',
		created_at: at(s),
		files: []
	});
	const first = msg('1', 'in', 0, 'My router has blinked red since this morning.');
	type Poll = { messages: unknown[]; waiting: boolean; ended?: boolean };

	// polls answers the widget's polls in order, then holds the next one
	// until the test answers it.
	function polls(list: Poll[]) {
		let hold: ((r: Reply) => void) | null = null;
		const answer = (p: Poll): Reply => ({ body: { success: true, data: { ended: false, ...p } } });
		return {
			route: () => {
				const p = list.shift();
				return p ? answer(p) : new Promise<Reply>((done) => (hold = done));
			},
			answer: (p: Poll) => {
				const done = hold;
				hold = null;
				done?.(answer(p));
			}
		};
	}

	// settle lets the widget's requests and answers run.
	async function settle() {
		for (let i = 0; i < 20; i++) await new Promise((done) => setImmediate(done));
	}

	// open runs the chat of the tab's token, as after the first message
	// or a reload.
	async function open(poll: { route: () => Reply | Promise<Reply> }, cfg: Record<string, unknown> = {}) {
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		const calls = server({
			'/config': () => ({ body: config({ call_online: true, offer_call_after_seconds: 30, ...cfg }) }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': poll.route,
			'/call': () => ({ status: 503, body: { success: false, code: 'widget_call_offline', error: 'x' } })
		});
		document.body.textContent = '';
		const m = await mounted();
		await settle();
		return { calls, root: m.root() };
	}
	const line = (r: ShadowRoot) => r.querySelector('.o');
	// callButton is the composer's call button, next to End chat.
	const callButton = (r: ShadowRoot) =>
		[...r.querySelectorAll('.row button')].find((b) => b.textContent === en.call) as HTMLButtonElement;
	async function wait(s: number) {
		vi.advanceTimersByTime(s * 1000);
		await settle();
	}

	beforeEach(() => {
		vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
		vi.setSystemTime(T0);
	});
	afterEach(() => vi.useRealTimers());

	test('comes after the widget’s seconds as a line of text and makes the call button the primary one', async () => {
		const { calls, root } = await open(polls([{ messages: [first], waiting: true }]));
		await wait(29);
		expect(line(root)).toBeNull();
		expect(callButton(root).className).toBe('se');
		await wait(1);
		expect(line(root)?.textContent).toBe(en.offer_call);
		expect(root.querySelectorAll('.o')).toHaveLength(1);
		expect(line(root)!.querySelector('button')).toBeNull();
		expect([...root.querySelectorAll('button')].filter((b) => b.textContent === en.call)).toHaveLength(1);
		expect(callButton(root).className).toBe('pr');
		callButton(root).click();
		await settle();
		expect(calls.filter((c) => c.path.endsWith('/call'))).toHaveLength(1);
		expect(calls.find((c) => c.path.endsWith('/call'))!.body).toEqual({ token: 'npv_t' });
		expect(root.querySelector('.cb')?.textContent).toContain(en.call_failed);
		expect(line(root)).toBeNull();
		expect(callButton(root).className).toBe('se');
	});

	test('does not come once the visitor called', async () => {
		const { calls, root } = await open(polls([{ messages: [first], waiting: true }]));
		(root.querySelector('.row button.se') as HTMLButtonElement).click();
		await settle();
		expect(calls.filter((c) => c.path.endsWith('/call'))).toHaveLength(1);
		const reloaded = await open(polls([{ messages: [first], waiting: true }]));
		await wait(2000);
		expect(line(root)).toBeNull();
		expect(line(reloaded.root)).toBeNull();
	});

	test('does not come with 0 seconds or without calls', async () => {
		for (const cfg of [{ offer_call_after_seconds: 0 }, { call_online: false }]) {
			sessionStorage.clear();
			const { root } = await open(polls([{ messages: [first], waiting: true }]), cfg);
			await wait(2000);
			expect(line(root)).toBeNull();
		}
	});

	test('does not come once an agent wrote', async () => {
		const { root } = await open(
			polls([{ messages: [first, msg('2', 'out', 10, 'Hello, I am looking into it.')], waiting: false }])
		);
		await wait(2000);
		expect(line(root)).toBeNull();
	});

	test('goes away when an agent writes, and when the chat ends', async () => {
		const p = polls([{ messages: [first], waiting: true }]);
		const { root } = await open(p);
		await wait(30);
		expect(line(root)).not.toBeNull();
		expect(callButton(root).className).toBe('pr');
		p.answer({ messages: [msg('2', 'out', 40, 'Hello, I am looking into it.')], waiting: false });
		await settle();
		expect(line(root)).toBeNull();
		expect(callButton(root).className).toBe('se');
		expect(root.textContent).toContain('Hello, I am looking into it.');

		sessionStorage.clear();
		const q = polls([{ messages: [first], waiting: true }]);
		const again = await open(q);
		await wait(30);
		expect(line(again.root)).not.toBeNull();
		q.answer({ messages: [], waiting: true, ended: true });
		await settle();
		expect(line(again.root)).toBeNull();
		expect(sessionStorage.length).toBe(0);
	});

	test('comes once per chat, also across a reload', async () => {
		const { root } = await open(polls([{ messages: [first], waiting: true }]));
		await wait(30);
		expect(line(root)).not.toBeNull();
		const reloaded = await open(polls([{ messages: [first], waiting: true }]));
		await wait(2000);
		expect(line(reloaded.root)).toBeNull();
	});

	test('counts from the first message, also across a reload', async () => {
		await open(polls([{ messages: [first], waiting: true }]));
		await wait(20);
		// The reload reads every message again, a later one included.
		const { root } = await open(
			polls([{ messages: [first, msg('2', 'in', 15, 'Still red.')], waiting: true }])
		);
		await wait(9);
		expect(line(root)).toBeNull();
		await wait(1);
		expect(line(root)).not.toBeNull();
	});

	test('counts in the server’s time when the browser’s clock is off', async () => {
		// The browser is an hour ahead, and then an hour behind.
		for (const off of [3600, -3600]) {
			sessionStorage.clear();
			vi.setSystemTime(T0 + off * 1000);
			const { root } = await open(polls([{ messages: [first], waiting: true }]));
			await wait(29);
			expect(line(root)).toBeNull();
			await wait(1);
			expect(line(root)).not.toBeNull();
		}
	});
});

describe('a call that is still being set up', () => {
	const ok = (data: unknown): Reply => ({ body: { success: true, data } });

	// calling opens the chat of the tab's token and presses Call; the grant
	// waits until the test gives it.
	async function calling() {
		let grant!: (r: Reply) => void;
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		const calls = server({
			'/config': () => ({ body: config({ call_online: true }) }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': () => new Promise<Reply>(() => {}),
			'/call': () => new Promise<Reply>((done) => (grant = done))
		});
		const ctl = { hangup: vi.fn(), mute: vi.fn(), save: () => null };
		const start = vi.fn(() => ctl);
		vi.stubGlobal('NeoPBXWidgetCall', { start });
		const { root } = await mounted();
		const button = (text: string) =>
			[...root().querySelectorAll('button')].find((b) => b.textContent === text) as HTMLButtonElement;
		await vi.waitFor(() => expect(button(en.call)).toBeTruthy());
		button(en.call).click();
		await vi.waitFor(() => expect(calls.some((c) => c.path.endsWith('/call'))).toBe(true));
		return { button, start, ctl, grant: () => grant(ok({ token: 'g' })) };
	}
	async function settle() {
		for (let i = 0; i < 20; i++) await new Promise((done) => setImmediate(done));
	}

	test('does not start after Hang up', async () => {
		const { button, start, grant } = await calling();
		button(en.hang_up).click();
		grant();
		await settle();
		expect(start).not.toHaveBeenCalled();
		expect(button(en.call).disabled).toBe(false);
	});

	test('starts muted after Mute', async () => {
		const { button, ctl, start, grant } = await calling();
		button(en.mute).click();
		grant();
		await vi.waitFor(() => expect(start).toHaveBeenCalledOnce());
		expect(ctl.mute).toHaveBeenLastCalledWith(true);
	});
});

describe('a call when the page is loaded again', () => {
	const ok = (data: unknown): Reply => ({ body: { success: true, data } });
	const call = { callID: 'c1', muted: true };

	// load opens the page of a visitor in a chat; the page before left its call.
	async function load(age: number) {
		sessionStorage.setItem('neopbx-widget:k1', 'npv_t');
		sessionStorage.setItem('neopbx-widget:k1:call', JSON.stringify({ at: Date.now() - age, call }));
		const calls = server({
			'/config': () => ({ body: config({ call_online: true }) }),
			'/lang/en.json': () => ({ body: en }),
			'/poll': () => new Promise<Reply>(() => {}),
			'/call': () => ok({ token: 'g2' })
		});
		const ctl = { hangup: vi.fn(), mute: vi.fn(), save: () => call };
		const start = vi.fn((_: { saved: unknown; back: () => Promise<unknown> }) => ctl);
		vi.stubGlobal('NeoPBXWidgetCall', { start });
		const { root } = await mounted();
		return { calls, ctl, start, bar: () => root().querySelector('.cb')?.textContent ?? '' };
	}

	test('goes on with a new grant for the same call, muted as before', async () => {
		const { calls, ctl, start, bar } = await load(2000);
		await vi.waitFor(() => expect(start).toHaveBeenCalledOnce());
		expect(bar()).toContain(en.reconnecting);
		expect(start.mock.calls[0]![0].saved).toEqual(call);
		expect(ctl.mute).toHaveBeenLastCalledWith(true);
		expect(calls.some((c) => c.path.endsWith('/call'))).toBe(false);
		await expect(start.mock.calls[0]![0].back()).resolves.toEqual({ token: 'g2' });
		expect(calls.find((c) => c.path.endsWith('/call'))!.body).toEqual({ token: 'npv_t', back: true });
		// A copy of the tab finds nothing; the next page does
		expect(sessionStorage.getItem('neopbx-widget:k1:call')).toBeNull();
		window.dispatchEvent(new Event('pagehide'));
		expect(JSON.parse(sessionStorage.getItem('neopbx-widget:k1:call')!).call).toEqual(call);
	});

	test('does not call when the call is long over', async () => {
		const { start } = await load(60_000);
		await new Promise((done) => setTimeout(done, 50));
		expect(start).not.toHaveBeenCalled();
	});
});

describe('the call script', () => {
	class Socket {
		static all: Socket[] = [];
		readyState = 0;
		sent: string[] = [];
		onopen?: () => void;
		onmessage?: (e: { data: string }) => void;
		onclose?: () => void;
		constructor() {
			Socket.all.push(this);
		}
		send(text: string) {
			this.sent.push(text.split(' ')[0]!);
		}
		close() {
			this.readyState = 3;
		}
		open() {
			this.readyState = 1;
			this.onopen?.();
		}
	}

	// dial starts a call on fakes: the browser gives the microphone and
	// finishes gathering when the test says so.
	async function dial() {
		Socket.all = [];
		const track = { enabled: true, stop: vi.fn() };
		const stream = { getTracks: () => [track], getAudioTracks: () => [track] };
		let allow!: () => void;
		let gathered!: () => void;
		vi.stubGlobal('navigator', {
			mediaDevices: { getUserMedia: () => new Promise((done) => (allow = () => done(stream))) }
		});
		vi.stubGlobal('WebSocket', Socket);
		vi.stubGlobal(
			'RTCPeerConnection',
			class {
				iceGatheringState = 'gathering';
				signalingState = 'have-local-offer';
				localDescription = { sdp: 'v=0\r\na=candidate:1\r\n' };
				addTrack() {}
				close() {}
				addEventListener(name: string, fn: () => void) {
					if (name !== 'icegatheringstatechange') return;
					gathered = () => {
						this.iceGatheringState = 'complete';
						fn();
					};
				}
				createOffer = async () => ({ type: 'offer', sdp: 'v=0\r\n' });
				async setLocalDescription() {}
				setRemoteDescription = () => new Promise<void>(() => {});
			}
		);
		const states: string[] = [];
		const ctl = call.start({
			base: 'https://pbx.fernhill.example',
			grant: { user: 'gst-w1-1', target: 'call', token: 'g', socket_path: '/ws' },
			onstate: (s) => states.push(s)
		});
		return { ctl, track, states, allow: () => allow(), gathered: () => gathered() };
	}
	async function settle() {
		for (let i = 0; i < 20; i++) await new Promise((done) => setImmediate(done));
	}

	test('opens no socket when it was hung up while the connection was prepared', async () => {
		const c = await dial();
		c.allow();
		await settle();
		c.ctl.hangup();
		c.gathered();
		await settle();
		expect(Socket.all).toHaveLength(0);
		expect(c.track.stop).toHaveBeenCalled();
		expect(c.states).toEqual(['ended']);
	});

	test('calls nobody when it was hung up while the socket opened', async () => {
		const c = await dial();
		c.allow();
		await settle();
		c.gathered();
		await settle();
		c.ctl.hangup();
		Socket.all[0]!.open();
		expect(Socket.all[0]!.sent).toEqual([]);
		expect(Socket.all[0]!.readyState).toBe(3);
	});

	test('ends an answered call with BYE before the audio stands', async () => {
		const c = await dial();
		c.allow();
		await settle();
		c.gathered();
		await settle();
		const ws = Socket.all[0]!;
		ws.open();
		ws.onmessage!({ data: 'SIP/2.0 200 OK\r\nt: <sip:call@x>;tag=2\r\nCSeq: 1 INVITE\r\n\r\nv=0\r\n' });
		c.ctl.hangup();
		expect(ws.sent).toEqual(['INVITE', 'ACK', 'BYE']);
	});

	test('keeps the microphone silent when Mute came before it', async () => {
		const c = await dial();
		c.ctl.mute(true);
		c.allow();
		await settle();
		expect(c.track.enabled).toBe(false);
		c.ctl.mute(false);
		expect(c.track.enabled).toBe(true);
	});

	test('reads SIP messages with compact headers', () => {
		const m = call.parse(
			'SIP/2.0 200 OK\r\nv: SIP/2.0/WSS a;branch=z9hG4bK1\r\nf: <sip:gst-w1-1@x>;tag=1\r\nt: <sip:call@x>;tag=2\r\nCSeq: 1 INVITE\r\nm: <sip:call@127.0.0.1:5060>\r\n\r\nv=0\r\n'
		);
		expect(m.status).toBe(200);
		expect(m.headers.to?.[0]).toBe('<sip:call@x>;tag=2');
		expect(m.headers.contact?.[0]).toBe('<sip:call@127.0.0.1:5060>');
		expect(m.body).toBe('v=0\r\n');
		expect(call.parse('BYE sip:gst-w1-1@x SIP/2.0\r\nCSeq: 2 BYE\r\n\r\n').method).toBe('BYE');
	});
});
