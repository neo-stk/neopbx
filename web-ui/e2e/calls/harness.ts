/**
 * What the browser call specs share: signing the browser in, opening the
 * web caller's test page, the Go harness's control API for the phones,
 * and the audio checks on what the browser receives. The checks follow
 * the phone farm's (docs/phonefarm.md): 20 ms blocks, Goertzel filters at
 * the farm's tone table, a tone must hold 80 % of every block in the
 * window and no other table tone more than 5 %.
 */

import { expect, type Page, type Route } from '@playwright/test';

export const CONTROL = process.env.CALLS_CONTROL ?? 'http://localhost:4000';
export const BROWSER_TONE = Number(process.env.CALLS_TONE_HZ ?? 2700);
const USER = process.env.CALLS_USER ?? 'ada';
const PASSWORD = process.env.CALLS_PASSWORD ?? '';

/** The phone farm's tone table. */
export const TONES = [1550, 1700, 1900, 2000, 2200, 2500, 2700, 2800];

/** Signs the browser's account in; the page's context keeps the cookie. */
export async function signIn(page: Page, username = USER, password = PASSWORD): Promise<void> {
	const state = (await (await page.request.get('/api/auth/state')).json()) as {
		data: { csrf_token: string };
	};
	const res = await page.request.post('/api/auth/login', {
		data: { username, password, remember: false },
		headers: { 'X-CSRF-Token': state.data.csrf_token, Accept: 'application/json' }
	});
	expect(res.ok(), `sign-in: ${res.status()}`).toBe(true);
}

const profiled = new WeakSet<Page>();

/**
 * Answers the web caller's profile (GET /api/webcaller/me) with Ada's
 * extension. The harness's console keeps Ada's extension and web devices in
 * memory for the SIP socket, not in its store, so the server's own answer
 * says she has none, and the caller asks for no credentials then (#828).
 * Only the first call for a page counts.
 */
export async function serveAdasProfile(
	page: Page,
	extra: { move?: boolean; webDeviceId?: string } = {}
): Promise<void> {
	if (profiled.has(page)) return;
	profiled.add(page);
	await page.route('**/api/webcaller/me', async (route: Route) => {
		const res = await route.fetch();
		const body = (await res.json()) as {
			data: { features: Record<string, unknown>; extension: unknown; web_device_id: string | null };
		};
		body.data.extension = { id: 'ada', number: '201', name: 'Ada Lang', department_id: '1', enabled: true };
		if (extra.move) body.data.features.move = true;
		if (extra.webDeviceId) body.data.web_device_id = extra.webDeviceId;
		await route.fulfill({ response: res, json: body });
	});
}

/** Opens the app in a page and waits until its device is online in Asterisk. */
export async function openApp(page: Page, device: string): Promise<void> {
	await serveAdasProfile(page);
	await page.addInitScript(() => window.localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone');
	await expect
		.poll(
			() =>
				page.evaluate(() => {
					const w = window as unknown as {
						neopbxWebCaller?: { snapshot: { registration: string; device_id: string | null } };
					};
					const s = w.neopbxWebCaller?.snapshot;
					return s ? `${s.registration} ${s.device_id}` : 'none';
				}),
			{ timeout: 30_000, message: 'the app registers' }
		)
		.toBe(`registered ${device}`);
	await expect
		.poll(() => deviceState(device), { timeout: 20_000, message: `${device} is online` })
		.toBe('online');
}

/** Signs the browser's session out through the API. */
export async function signOut(page: Page): Promise<void> {
	const state = (await (await page.request.get('/api/auth/state')).json()) as {
		data: { csrf_token: string };
	};
	const res = await page.request.post('/api/auth/logout', {
		headers: { 'X-CSRF-Token': state.data.csrf_token }
	});
	expect(res.ok(), `sign-out: ${res.status()}`).toBe(true);
}

/** Opens the web caller's test page and waits until it is registered. */
export async function openWebCaller(page: Page, state = 'registered'): Promise<void> {
	await page.goto('/dev/web-caller');
	await expect
		.poll(
			async () => {
				const now = await page.getByTestId('registration').getAttribute('data-state');
				const error = await page.evaluate(() => {
					const w = window as unknown as { neopbxWebCaller?: { snapshot: { error: string | null } } };
					return w.neopbxWebCaller?.snapshot.error ?? null;
				});
				return error && now !== state ? `${now} (${error})` : now;
			},
			{ timeout: 30_000, message: 'the web caller registers' }
		)
		.toBe(state);
	// Asterisk answers the REGISTER before it has checked the contact, and
	// the engine rings only devices that are online.
	if (state === 'registered')
		await expect
			.poll(() => deviceState('7001'), { timeout: 20_000, message: 'the web device is online' })
			.toBe('online');
}

/** Passes the page's console to the test's output, for a failed run. */
export function logConsole(page: Page, name = 'page'): void {
	page.on('console', (m) => console.warn(`${name} ${m.type()}: ${m.text()}`));
	page.on('pageerror', (e) => console.warn(`${name} error: ${e.message}`));
}

/** The registration state the page shows. */
export function registration(page: Page) {
	return page.getByTestId('registration');
}

// ---- The control API -----------------------------------------------------

async function step(
	path: string,
	body: Record<string, unknown> = {},
	method = 'POST'
): Promise<Record<string, unknown>> {
	const res = await fetch(CONTROL + path, {
		method,
		headers: { 'Content-Type': 'application/json' },
		body: method === 'GET' ? undefined : JSON.stringify(body)
	});
	const out = (await res.json()) as Record<string, unknown>;
	if (!res.ok) throw new Error(`${path}: ${String(out.error ?? res.status)}`);
	return out;
}

export interface PhoneCall {
	id: string;
	do(action: string, body?: Record<string, unknown>): Promise<Record<string, unknown>>;
}

function phoneCall(id: string): PhoneCall {
	return { id, do: (action, body) => step(`/calls/${id}/${action}`, body) };
}

/** A phone of the farm in the Go harness. */
export function phone(device: string) {
	return {
		async tone(): Promise<number> {
			return (await step(`/phones/${device}/tone`, {}, 'GET')).hz as number;
		},
		async dial(target: string): Promise<PhoneCall> {
			return phoneCall((await step(`/phones/${device}/dial`, { target })).call as string);
		},
		async waitCall(): Promise<PhoneCall & { from: string; name: string }> {
			const out = await step(`/phones/${device}/wait-call`);
			return { ...phoneCall(out.call as string), from: out.from as string, name: out.name as string };
		}
	};
}

/** Breaks every web caller socket at the server, as a lost network does. */
export async function dropSockets(): Promise<number> {
	return (await step('/sockets/drop')).dropped as number;
}

/** Breaks every web caller socket and refuses new ones for the seconds given. */
export async function cutSockets(seconds: number): Promise<number> {
	return (await step('/sockets/cut', { seconds })).dropped as number;
}

/**
 * Restarts the console as an update does: the web caller's socket closes
 * with 4012 while the SIP keeper holds its connection to Asterisk, nothing
 * answers for the seconds given, then the new console serves. Resolves
 * once it does, with how many connections the keeper held before.
 */
export async function restartServer(seconds: number): Promise<number> {
	return (await step('/server/restart', { seconds })).held as number;
}

/** What the SIP keeper holds, and how many connections to Asterisk it ended so far. */
export async function keeper(): Promise<{ held: number; ended: number }> {
	const out = await step('/keeper', {}, 'GET');
	return { held: out.held as number, ended: out.ended as number };
}

/** Pauses the TURN relay of the relay run, or lets it run again. */
export async function relay(action: 'pause' | 'resume'): Promise<void> {
	await step(`/relay/${action}`);
}

/** A leg of a call in the console's journal, with what its device measured. */
export interface JournalLeg {
	device_id: string;
	quality: {
		level: string;
		reason: string | null;
		mos: number;
		samples: number;
		recoveries: number;
		relayed: boolean;
	} | null;
}

/** The newest call of the browser's device as the console's journal has it. */
export async function latestCall(): Promise<{ id: string; legs: JournalLeg[] }> {
	return (await step('/calls/latest', {}, 'GET')) as unknown as { id: string; legs: JournalLeg[] };
}

/** Records every state the call goes through, for a spec that must see a short one. */
export async function recordStates(page: Page, callId: string): Promise<void> {
	await page.evaluate((cid) => {
		const w = window as unknown as {
			neopbxWebCaller: {
				phone: { subscribe(fn: (s: { calls: { id: string; state: string }[] }) => void): void };
			};
			__states?: string[];
		};
		w.__states = [];
		w.neopbxWebCaller.phone.subscribe((s) => {
			const st = s.calls.find((c) => c.id === cid)?.state;
			if (st && w.__states?.at(-1) !== st) w.__states?.push(st);
		});
	}, callId);
}

/** The states recordStates saw. */
export async function seenStates(page: Page): Promise<string[]> {
	return page.evaluate(() => (window as unknown as { __states?: string[] }).__states ?? []);
}

/** The call's last measured quality, as the softphone has it. */
export async function callQuality(page: Page, callId: string) {
	return page.evaluate((cid) => {
		const w = window as unknown as {
			neopbxWebCaller: {
				snapshot: {
					calls: { id: string; quality: { level: string; reason: string | null; relayed: boolean } | null }[];
				};
			};
		};
		return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === cid)?.quality ?? null;
	}, callId);
}

/** Takes Ada's browser device away at the server, as an administrator does; restoreDevice puts it back. */
export async function removeDevice(): Promise<void> {
	await step('/browser-device/remove');
}
export async function restoreDevice(): Promise<void> {
	await step('/browser-device/restore');
}

/** The emergency service calls Ada's outside number; answers the tone it plays. */
export async function emergencyCallBack(): Promise<number> {
	return (await step('/emergency-service/call-back')).hz as number;
}

/** Blocks the browser's address as an admin does, or takes the block away. */
export async function blockBrowser(on: boolean): Promise<void> {
	await step(`/browser-address/${on ? 'block' : 'unblock'}`);
}

/** How many calls reached the carrier so far, emergency calls among them. */
export async function outsideCalls(): Promise<number> {
	return (await step('/outside-calls', {}, 'GET')).calls as number;
}

/** What Asterisk says about a device's endpoint: "online" with a registration. */
export async function deviceState(device: string): Promise<string> {
	return (await step(`/devices/${device}/state`, {}, 'GET')).state as string;
}

/** Runs an Asterisk console command and returns its output. */
export async function asterisk(command: string): Promise<string> {
	return (await step('/asterisk', { target: command })).output as string;
}

/** Hangs up what the phones still have and waits until nothing is left in the engine and Asterisk. */
export async function waitIdle(): Promise<void> {
	await step('/idle');
}

// ---- The browser's calls ---------------------------------------------------

/** The softphone's calls as the page shows them. */
export function calls(page: Page) {
	return page.getByTestId('call');
}

/** The id of the newest call in the softphone. */
export async function newestCallId(page: Page): Promise<string> {
	let id = '';
	await expect
		.poll(
			async () =>
				(id = await page.evaluate(() => {
					const w = window as unknown as { neopbxWebCaller: { snapshot: { calls: { id: string }[] } } };
					const list = w.neopbxWebCaller.snapshot.calls;
					return list[list.length - 1]?.id ?? '';
				})),
			{ timeout: 20_000, message: 'a call in the web caller' }
		)
		.not.toBe('');
	return id;
}

/** Calls a method of the page's softphone. */
export async function phoneDo(page: Page, method: string, ...args: unknown[]): Promise<void> {
	await page.evaluate(
		async ([m, a]) => {
			const w = window as unknown as {
				neopbxWebCaller: { phone: Record<string, (...x: unknown[]) => unknown> };
			};
			await w.neopbxWebCaller.phone[m as string]!(...(a as unknown[]));
		},
		[method, args] as const
	);
}

/** Waits until the call has the state. */
export async function expectCallState(
	page: Page,
	id: string,
	state: string,
	timeout = 20_000
): Promise<void> {
	await expect
		.poll(
			() =>
				page.evaluate((cid) => {
					const w = window as unknown as {
						neopbxWebCaller: { snapshot: { calls: { id: string; state: string }[] } };
					};
					return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === cid)?.state ?? 'gone';
				}, id),
			{ timeout, message: `call ${id} state` }
		)
		.toBe(state);
}

// ---- Audio checks on what the browser receives -----------------------------

/** One 20 ms block: the level and the share of each table tone. */
interface Block {
	db: number;
	share: Record<string, number>;
	key: string;
}

/**
 * Taps the received audio of a call: a MediaStreamTrackProcessor reads
 * every sample, cuts it into 20 ms blocks and keeps the last 50 blocks'
 * numbers and every DTMF key it heard (a key counts after two blocks in a
 * row). It holds up to 5 seconds of audio while the page is busy; a
 * ScriptProcessor dropped the audio of that time, and a key with it (#2797).
 */
async function tap(page: Page, callId: string): Promise<void> {
	await page.evaluate(
		([cid, tones]) => {
			type Tap = { blocks: unknown[]; keys: string };
			const w = window as unknown as {
				neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
				__taps?: Record<string, Tap>;
			};
			w.__taps ??= {};
			if (w.__taps[cid]) return;
			const pc = w.neopbxWebCaller.phone.connection(cid);
			if (!pc) throw new Error('no connection for ' + cid);
			const track = pc.getReceivers().find((r) => r.track.kind === 'audio')?.track;
			if (!track) throw new Error('no audio track for ' + cid);
			// Chromium's, which TypeScript's DOM types do not know
			const { MediaStreamTrackProcessor } = window as unknown as {
				MediaStreamTrackProcessor: new (o: { track: MediaStreamTrack; maxBufferSize: number }) => {
					readable: ReadableStream<AudioData>;
				};
			};
			// Chromium hands over 10 ms at a time
			const reader = new MediaStreamTrackProcessor({ track, maxBufferSize: 500 }).readable.getReader();
			let rate = 48000;
			let n = rate / 50;
			const pending: number[] = [];
			const t: Tap = { blocks: [], keys: '' };
			w.__taps[cid] = t;
			const rows = [697, 770, 852, 941];
			const cols = [1209, 1336, 1477, 1633];
			const pad = ['123A', '456B', '789C', '*0#D'];
			const power = (x: number[], hz: number) => {
				const k = (2 * Math.cos((2 * Math.PI * hz) / rate)) as number;
				let s1 = 0;
				let s2 = 0;
				for (const v of x) {
					const s0 = v + k * s1 - s2;
					s2 = s1;
					s1 = s0;
				}
				return s1 * s1 + s2 * s2 - k * s1 * s2;
			};
			// A key counts after two blocks in a row. The same key counts again
			// only after at least two blocks without one: the phone's keys
			// have 60 ms gaps, while a block lost in the middle of a tone
			// (jitter, concealment) is one block, and counted twice gave 477*
			// for 47* (#479).
			const counter = { lastKey: '', run: 0, quiet: 0, gapBefore: 0, counted: '' };
			const count = (key: string) => {
				const c = counter;
				if (!key) {
					c.quiet++;
					c.run = 0;
				} else {
					if (key === c.lastKey && c.run > 0) c.run++;
					else {
						c.run = 1;
						c.gapBefore = c.quiet;
					}
					c.quiet = 0;
					if (c.run === 2 && (key !== c.counted || c.gapBefore >= 2)) {
						t.keys += key;
						c.counted = key;
					}
				}
				c.lastKey = key;
			};
			// For the spec: the same counting over keys the test makes up
			(w as unknown as { __countKeys: (keys: string[]) => string }).__countKeys = (keys) => {
				const saved = { ...counter, keys: t.keys };
				Object.assign(counter, { lastKey: '', run: 0, quiet: 9, gapBefore: 0, counted: '' });
				t.keys = '';
				for (const k of keys) count(k);
				const heard = t.keys;
				Object.assign(counter, saved);
				t.keys = saved.keys;
				return heard;
			};
			const heard = (audio: AudioData) => {
				rate = audio.sampleRate;
				n = Math.round(rate / 50);
				const d = new Float32Array(audio.numberOfFrames);
				audio.copyTo(d, { planeIndex: 0, format: 'f32-planar' });
				audio.close();
				for (const v of d) pending.push(v);
				while (pending.length >= n) {
					const x = pending.splice(0, n);
					let sq = 0;
					for (const v of x) sq += v * v;
					const db = sq > 0 ? 10 * Math.log10((sq / n) * 2) : -200;
					const share: Record<string, number> = {};
					for (const hz of tones as number[]) share[hz] = sq > 0 ? (2 * power(x, hz)) / (n * sq) : 0;
					let key = '';
					if (db > -40) {
						const r = rows.map((hz) => (2 * power(x, hz)) / (n * sq));
						const c = cols.map((hz) => (2 * power(x, hz)) / (n * sq));
						const ri = r.indexOf(Math.max(...r));
						const ci = c.indexOf(Math.max(...c));
						if (r[ri]! > 0.25 && c[ci]! > 0.25) key = pad[ri]![ci]!;
					}
					count(key);
					t.blocks.push({ db, share, key });
					if (t.blocks.length > 50) t.blocks.shift();
				}
			};
			void (async () => {
				for (;;) {
					const { value, done } = await reader.read();
					if (done) return;
					heard(value);
				}
			})();
		},
		[callId, TONES] as const
	);
}

async function recent(page: Page, callId: string, count: number): Promise<Block[]> {
	await tap(page, callId);
	return page.evaluate(
		([cid, k]) => {
			const w = window as unknown as { __taps: Record<string, { blocks: unknown[] }> };
			return w.__taps[cid as string]!.blocks.slice(-(k as number));
		},
		[callId, count] as const
	) as Promise<Block[]>;
}

/** The call's connection as the browser sees it, for a failed check. */
async function connection(page: Page, callId: string): Promise<string> {
	return page.evaluate(async (cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
		};
		const pc = w.neopbxWebCaller.phone.connection(cid);
		if (!pc) return 'no connection';
		let received = 'unknown';
		(await pc.getStats()).forEach((s: { type: string; kind?: string; packetsReceived?: number }) => {
			if (s.type === 'inbound-rtp' && s.kind === 'audio') received = String(s.packetsReceived);
		});
		return `connection ${pc.connectionState}, ICE ${pc.iceConnectionState}, audio packets received ${received}`;
	}, callId);
}

/** The window of a check: 10 blocks, 200 ms. */
const WINDOW = 10;

function describe(blocks: Block[]): string {
	if (!blocks.length) return 'no audio';
	const last = blocks[blocks.length - 1]!;
	const top = Object.entries(last.share).sort((a, b) => b[1] - a[1])[0];
	return `${last.db.toFixed(0)} dBFS, strongest table tone ${top?.[0]} Hz at ${Math.round((top?.[1] ?? 0) * 100)} %`;
}

async function until(page: Page, callId: string, what: string, ok: (b: Block[]) => boolean, count = WINDOW) {
	const deadline = Date.now() + 20_000;
	for (;;) {
		const last = await recent(page, callId, count);
		if (last.length >= count && ok(last)) return;
		if (Date.now() > deadline)
			throw new Error(`the browser ${what}; it hears ${describe(last)}; ${await connection(page, callId)}`);
		await page.waitForTimeout(100);
	}
}

/** The browser hears this tone and no other tone of the table. */
export async function browserHearsOnly(page: Page, callId: string, hz: number): Promise<void> {
	await until(page, callId, `should hear only ${hz} Hz`, (bs) =>
		bs.every((b) => (b.share[hz] ?? 0) >= 0.8 && TONES.every((o) => o === hz || (b.share[o] ?? 0) <= 0.05))
	);
}

/** The browser hears nothing above -47 dBFS. */
export async function browserHearsSilence(page: Page, callId: string): Promise<void> {
	await until(page, callId, 'should hear silence', (bs) => bs.every((b) => b.db < -47));
}

/** The browser hears audio that is no tone of the table: music on hold. */
export async function browserHearsOther(page: Page, callId: string): Promise<void> {
	await until(
		page,
		callId,
		'should hear music on hold',
		(bs) =>
			bs.filter((b) => b.db >= -47).length >= bs.length / 2 &&
			bs.every((b) => TONES.reduce((sum, hz) => sum + (b.share[hz] ?? 0), 0) < 0.5),
		WINDOW * 2
	);
}

/** The browser heard these DTMF keys as tones in its audio. */
export async function browserHeardKeys(page: Page, callId: string, keys: string): Promise<void> {
	await tap(page, callId);
	await expect
		.poll(
			() =>
				page.evaluate((cid) => {
					const w = window as unknown as { __taps: Record<string, { keys: string }> };
					return w.__taps[cid]!.keys;
				}, callId),
			{ timeout: 20_000, message: 'keys the browser heard' }
		)
		.toContain(keys);
}

/**
 * Screenshots for pull requests and docs: the page at 390, 768 and 1440 px,
 * light and dark, into CALLS_SHOTS (the harness's -calls.shots). Without
 * it nothing is taken.
 */
export async function shot(page: Page, name: string): Promise<void> {
	const dir = process.env.CALLS_SHOTS;
	if (!dir) return;
	const size = page.viewportSize();
	for (const theme of ['light', 'dark'] as const) {
		await page.emulateMedia({ colorScheme: theme });
		for (const width of [390, 768, 1440]) {
			await page.setViewportSize({ width, height: 900 });
			await page.waitForTimeout(150);
			await page.screenshot({ path: `${dir}/${name}-${width}-${theme}.png` });
		}
	}
	await page.emulateMedia({ colorScheme: null });
	if (size) await page.setViewportSize(size);
}

/** A colleague with a browser of their own in the Go harness (#396): their extension in the phone farm. */
export interface Colleague {
	user: string;
	password: string;
	extension: { id: string; number: string; name: string };
	device: string;
}

/** Dana: her browser may carry video, like Ada's. */
export const DANA: Colleague = {
	user: 'dana',
	password: 'test-only-dana-password',
	extension: { id: 'dana', number: '204', name: 'Dana Wolf' },
	device: '7004'
};

/** Erik: his department has video calls between colleagues off, so his browser offers audio only. */
export const ERIK: Colleague = {
	user: 'erik',
	password: 'test-only-erik-password',
	extension: { id: 'erik', number: '205', name: 'Erik Sommer' },
	device: '7005'
};

/** Ada as a colleague record, for the helpers below. */
export const ADA: Colleague = {
	user: USER,
	password: PASSWORD,
	extension: { id: 'ada', number: '201', name: 'Ada Lang' },
	device: '7001'
};

/**
 * Answers the person's profile with their farm extension, as
 * serveAdasProfile does for Ada, and GET /api/me/calls from the engine's
 * own calls of that extension, with the video mark (#396).
 */
export async function serveColleague(page: Page, who: Colleague): Promise<void> {
	await page.route('**/api/webcaller/me', async (route: Route) => {
		try {
			const res = await route.fetch();
			const body = (await res.json()) as { data: { extension: unknown } };
			body.data.extension = { ...who.extension, department_id: '1', enabled: true };
			await route.fulfill({ response: res, json: body });
		} catch {
			// The page or its context closed while the profile was asked for
		}
	});
	await page.route('**/api/me/calls?**', async (route: Route) => {
		const engine = (await (await fetch(`${CONTROL}/own-calls/${who.extension.id}`)).json()) as {
			calls: { id: string; state: string; device_id: string; video: boolean }[];
		};
		const items = engine.calls.map((c) => ({
			id: c.id,
			state: c.state,
			direction: 'internal',
			device_id: c.device_id,
			device_name: 'Chrome on Linux',
			ringing_device_ids: [],
			remote: { extension_id: '', extension: '', name: '', device_id: '', number: '', trunk_id: '' },
			called: null,
			on_hold: false,
			emergency: false,
			help_line: false,
			movable: false,
			move: null,
			started_at: new Date().toISOString(),
			answered_at: null,
			video: c.video
		}));
		await route.fulfill({
			json: { success: true, data: { items, total: items.length, limit: 500, offset: 0 } }
		});
	});
}

/** What the far side of a farm phone's incoming call was offered: the SDP of its INVITE. */
export async function offerSDP(call: PhoneCall): Promise<string> {
	return (await call.do('offer-sdp')).sdp as string;
}

/** Whether a page shows pictures in a video element of the call screen, moving ones. */
export async function showsPictures(page: Page, selector: string): Promise<boolean> {
	return page.evaluate(async (sel) => {
		const v = document.querySelector<HTMLVideoElement>(sel);
		if (!v || v.videoWidth === 0) return false;
		const before = v.currentTime;
		await new Promise((r) => setTimeout(r, 500));
		return v.currentTime > before;
	}, selector);
}
