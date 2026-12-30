/**
 * Electron Playwright tests against two local fake NeoPBX servers:
 * - adding and switching phone systems without reloading or sharing storage
 * - background system incoming call during a live call on the front system,
 *   native notification actions and bringing the ringing system forward on answer
 * - tel:, sip: and emergency links arriving at a running instance with confirmation
 * - call-page trigger on answered (#528)
 * - unreachable page with retry countdown and recovery
 * - permissions (mic + camera allowed, renderer blocked from neopbx-app://)
 * - redacted diagnostics export
 *
 * Runs anywhere without an external server:
 *   node build.ts && npx playwright test e2e/multi-system.spec.ts
 */
import { _electron as electron, expect, test, type ElectronApplication, type Page } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { deviceNameHint } from '../src/bridge.ts';

const here = path.dirname(fileURLToPath(import.meta.url));
const appDir = path.resolve(here, '..');

test.describe.configure({ mode: 'serial' });

interface FakeServer {
	name: string;
	port: number;
	url: string;
	server: http.Server;
	stop(): Promise<void>;
	restart(): Promise<void>;
}

function fakePhoneHtml(label: string): string {
	return `<!doctype html>
<html>
<head><meta charset="utf-8"><title>${label}</title></head>
<body>
<h1 id="server-label">${label}</h1>
<p id="boot-id"></p>
<p id="dial-log"></p>
<script>
const bootId = String(Math.random());
window.__bootId = bootId;
window.__dials = [];
window.__actions = [];
window.__events = [];
window.__systems = null;
window.__statuses = [];
document.getElementById('boot-id').textContent = bootId;
if (window.neopbxDesktop) {
  window.neopbxDesktop.onDial((r) => {
    window.__dials.push(r);
    document.getElementById('dial-log').textContent = JSON.stringify(window.__dials);
  });
  window.neopbxDesktop.onCallAction((a) => window.__actions.push(a));
  window.neopbxDesktop.onSystemsChange((s) => { window.__systems = s; });
  window.neopbxDesktop.onSystemEvent((e) => window.__events.push(e));
  window.neopbxDesktop.onStatusChange((s) => window.__statuses.push(s));
}
</script>
</body>
</html>`;
}

/** #1612: every request the fake servers got, with its time, for a Connect that found no answer. */
const requests: string[] = [];

async function startFakeServer(name: string, fixedPort = 0): Promise<FakeServer> {
	const handler: http.RequestListener = (req, res) => {
		requests.push(`${new Date().toISOString()} ${name} ${req.method} ${req.url}`);
		if (req.url === '/api/health') {
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(JSON.stringify({ success: true, data: { status: 'ok', product: 'neopbx', version: '0.0.92' } }));
			return;
		}
		if (req.url === '/api/me/status') {
			res.writeHead(200, { 'Content-Type': 'application/json' });
			res.end(
				JSON.stringify({
					success: true,
					data: { extension_id: '200', status: 'available', names: { custom_1: 'Lunch', custom_2: '' } }
				})
			);
			return;
		}
		res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
		res.end(fakePhoneHtml(name));
	};

	const listenOn = async (port: number) => {
		const s = http.createServer(handler);
		await new Promise<void>((r) => s.listen(port, '127.0.0.1', r));
		return s;
	};

	let srv = await listenOn(fixedPort);
	const port = (srv.address() as AddressInfo).port;
	const state: FakeServer = {
		name,
		port,
		url: `http://127.0.0.1:${port}`,
		server: srv,
		async stop() {
			await new Promise<void>((resolve) => {
				srv.closeAllConnections();
				srv.close(() => resolve());
			});
		},
		async restart() {
			srv = await listenOn(port);
			state.server = srv;
		}
	};
	return state;
}

let srvA: FakeServer;
let srvB: FakeServer;
let app: ElectronApplication;
let profile: string;
let pageA: Page;
let pageB: Page;
let sysAId = '';
let sysBId = '';

const opened = () => app.evaluate(() => (globalThis as unknown as { opened: string[] }).opened);

test.beforeAll(async () => {
	expect(fs.existsSync(path.join(appDir, 'dist/main.cjs')), 'run node build.ts first').toBe(true);
	srvA = await startFakeServer('Fernhill IT');
	srvB = await startFakeServer('Branch Office');
	profile = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-multi-'));
	fs.writeFileSync(
		path.join(profile, 'settings.json'),
		JSON.stringify({
			version: 2,
			sealed: false,
			systems: [],
			activeSystemId: '',
			defaultLinkSystemId: '',
			launchAtLogin: false,
			protocols: true,
			confirmLinks: true,
			hotkeys: { dial: '', answer: '', hangup: '' },
			callPage: 'https://crm.example.com/find?phone={number}',
			callPageTrigger: 'answered',
			windowBounds: {}
		})
	);
	const cleanEnv: Record<string, string> = {};
	for (const [k, v] of Object.entries(process.env)) {
		if (v !== undefined && k !== 'ELECTRON_RUN_AS_NODE') cleanEnv[k] = v;
	}
	cleanEnv.LANG = 'en_US.UTF-8';
	cleanEnv.LANGUAGE = 'en';
	app = await electron.launch({
		args: [appDir, `--profile=${profile}`, '--use-fake-device-for-media-stream', '--lang=en-US'],
		env: cleanEnv
	});
	await app.evaluate(({ shell, Notification }) => {
		const g = globalThis as unknown as {
			opened: string[];
			notifications: Array<{ title: string; body: string; actions: unknown[]; instance: Electron.Notification }>;
		};
		g.opened = [];
		g.notifications = [];
		shell.openExternal = async (url: string) => {
			g.opened.push(url);
		};
		const origShow = Notification.prototype.show;
		Notification.prototype.show = function showSpy(this: Electron.Notification) {
			g.notifications.push({
				title: this.title,
				body: this.body,
				actions: [...(this.actions ?? [])],
				instance: this
			});
			try {
				origShow.call(this);
			} catch {
				/* headless CI without notification daemon */
			}
		};
	});
});

test.afterAll(async () => {
	await app?.close();
	await srvA?.stop().catch(() => undefined);
	await srvB?.stop().catch(() => undefined);
	if (profile) fs.rmSync(profile, { recursive: true, force: true });
});

test('adds two phone systems with isolated partitions and switches without reloading', async () => {
	const setup = await app.firstWindow();
	await expect(setup.getByRole('heading', { level: 1, name: 'Connect to your phone system' })).toBeVisible();
	await setup.getByLabel('Server address').fill(srvA.url);
	await setup.getByLabel('Display name').fill('Fernhill IT');
	const winA = app.waitForEvent('window', { timeout: 45_000 });
	await setup.getByRole('button', { name: 'Connect' }).click();
	try {
		pageA = await winA;
	} catch (e) {
		// #1612: what the setup page said, which requests reached the server, and the app's log
		const said = await setup.locator('body').innerText().catch((err: Error) => err.message);
		let log = '';
		try {
			log = fs.readFileSync(path.join(profile, 'logs', 'desktop.log'), 'utf8').slice(-6000);
		} catch (err) {
			log = (err as Error).message;
		}
		console.log(`#1612 Connect opened no window at ${new Date().toISOString()}:\nthe page: ${said}\nrequests:\n${requests.join('\n')}\nlog:\n${log}`);
		throw e;
	}
	await expect(pageA.locator('#server-label')).toHaveText('Fernhill IT');

	// Store partition-scoped state and capture boot id
	const expectedDeviceName = deviceNameHint(os.hostname());
	expect(expectedDeviceName.length).toBeGreaterThan(0);
	expect(
		await pageA.evaluate(
			() => (window as unknown as { neopbxDesktop?: { deviceName?: string } }).neopbxDesktop?.deviceName
		)
	).toBe(expectedDeviceName);
	await pageA.evaluate(() => {
		localStorage.setItem('partition_marker', 'system-a');
		localStorage.setItem('neopbx_client_id', 'desktop-client-system-a-0001');
	});
	const bootA = await pageA.evaluate(() => (window as unknown as { __bootId: string }).__bootId);

	// Open settings from bridge to add the second phone system
	const settingsOpened = app.waitForEvent('window');
	await pageA.evaluate(() => {
		(window as unknown as { neopbxDesktop: { openSystemsManager(): void } }).neopbxDesktop.openSystemsManager();
	});
	const settingsWin = await settingsOpened;
	await expect(settingsWin.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
	await settingsWin.getByRole('button', { name: 'Add phone system' }).click();
	await settingsWin.getByLabel('Server address').fill(srvB.url);
	await settingsWin.getByLabel('Display name').fill('Branch Office');

	const winB = app.waitForEvent('window');
	await settingsWin.getByRole('button', { name: 'Add' }).click();
	pageB = await winB;
	await expect(pageB.locator('#server-label')).toHaveText('Branch Office');
	await settingsWin.close();

	// Partitions are isolated: system B does not see system A's localStorage and exposes the device name
	expect(
		await pageB.evaluate(
			() => (window as unknown as { neopbxDesktop?: { deviceName?: string } }).neopbxDesktop?.deviceName
		)
	).toBe(expectedDeviceName);
	expect(await pageB.evaluate(() => localStorage.getItem('partition_marker'))).toBeNull();
	expect(await pageB.evaluate(() => localStorage.getItem('neopbx_client_id'))).toBeNull();
	await pageB.evaluate(() => {
		localStorage.setItem('partition_marker', 'system-b');
		localStorage.setItem('neopbx_client_id', 'desktop-client-system-b-0002');
	});
	const bootB = await pageB.evaluate(() => (window as unknown as { __bootId: string }).__bootId);

	// Bridge lists both systems without exposing origins or partitions
	const snap = await pageB.evaluate(() =>
		(
			window as unknown as {
				neopbxDesktop: {
					getSystems(): Promise<{ activeId: string; systems: Array<{ id: string; name: string; active: boolean }> }>;
				};
			}
		).neopbxDesktop.getSystems()
	);
	expect(snap.systems.map((s) => s.name)).toEqual(['Fernhill IT', 'Branch Office']);
	expect(JSON.stringify(snap)).not.toContain('127.0.0.1');
	expect(JSON.stringify(snap)).not.toContain('persist:');
	sysAId = snap.systems[0]!.id;
	sysBId = snap.systems[1]!.id;
	expect(snap.activeId).toBe(sysBId);

	// Background system A cannot hijack focus via switchSystem
	const hijack = await pageA.evaluate(
		(id) => (window as unknown as { neopbxDesktop: { switchSystem(x: string): Promise<boolean> } }).neopbxDesktop.switchSystem(id),
		sysAId
	);
	expect(hijack).toBe(false);

	// Front system B switches cleanly to A without reloading either page
	const switched = await pageB.evaluate(
		(id) => (window as unknown as { neopbxDesktop: { switchSystem(x: string): Promise<boolean> } }).neopbxDesktop.switchSystem(id),
		sysAId
	);
	expect(switched).toBe(true);
	expect(await pageA.evaluate(() => (window as unknown as { __bootId: string }).__bootId)).toBe(bootA);
	expect(await pageB.evaluate(() => (window as unknown as { __bootId: string }).__bootId)).toBe(bootB);
	expect(await pageA.evaluate(() => localStorage.getItem('partition_marker'))).toBe('system-a');
	expect(await pageB.evaluate(() => localStorage.getItem('partition_marker'))).toBe('system-b');
	expect(await pageA.evaluate(() => localStorage.getItem('neopbx_client_id'))).toBe('desktop-client-system-a-0001');
	expect(await pageB.evaluate(() => localStorage.getItem('neopbx_client_id'))).toBe('desktop-client-system-b-0002');
});

test('rings on a background system during a live call without interrupting and brings it forward on answer', async () => {
	// System A is in front and has a live call
	await pageA.evaluate(() => {
		const w = window as unknown as {
			__actions: unknown[];
			neopbxDesktop: { reportState(s: unknown): void };
		};
		w.__actions = [];
		w.neopbxDesktop.reportState({
			registration: 'registered',
			in_call: true,
			ringing: [],
			active_calls: [
				{ call_id: 'held-a', number: '202', name: 'Lea Brandt' },
				{ call_id: 'live-a', number: '201', name: 'Jonas Weber' }
			]
		});
	});
	// Answered call on A triggers callPage (#528)
	await expect.poll(opened).toContain('https://crm.example.com/find?phone=201');

	// System B (in the background) starts ringing
	const incomingShown = app.waitForEvent('window');
	await pageB.evaluate(() => {
		const w = window as unknown as {
			__actions: unknown[];
			neopbxDesktop: { reportState(s: unknown): void };
		};
		w.__actions = [];
		w.neopbxDesktop.reportState({
			registration: 'registered',
			in_call: false,
			ringing: [{ call_id: 'ring-b', number: '+493023125417', name: 'Nordlicht' }],
			active_calls: []
		});
	});

	const incoming = await incomingShown;
	await expect(incoming.getByText('Incoming call on Branch Office')).toBeVisible();
	await expect(incoming.getByText('Nordlicht')).toBeVisible();
	await expect(incoming.getByText(/Another call is active/)).toBeVisible();

	// Call page must NOT open while call is only ringing (trigger is 'answered', #528)
	expect(await opened()).not.toContain('https://crm.example.com/find?phone=%2B493023125417');

	// System A stays visible until the person acts; window title names the ringing system
	const frontState = await app.evaluate(({ BrowserWindow }, aUrl) => {
		const w = BrowserWindow.getAllWindows().find((win) => win.webContents.getURL().startsWith(aUrl));
		return { visible: w?.isVisible() ?? false, title: w?.getTitle() ?? '' };
	}, srvA.url);
	expect(frontState.visible).toBe(true);
	expect(frontState.title).toContain('Incoming call on Branch Office');

	// System A received no hold/interrupt action before user clicks Answer
	expect(await pageA.evaluate(() => (window as unknown as { __actions: unknown[] }).__actions)).toEqual([]);

	// Clicking Answer brings Branch Office forward and notifies both systems
	await incoming.getByRole('button', { name: 'Answer' }).click();
	await expect
		.poll(() => pageB.evaluate(() => (window as unknown as { __actions: unknown[] }).__actions))
		.toEqual([{ action: 'answer', call_id: 'ring-b' }]);
	await expect
		.poll(() => pageA.evaluate(() => (window as unknown as { __actions: unknown[] }).__actions))
		.toEqual([{ action: 'hold', call_id: '' }]);

	const bVisible = await app.evaluate(({ BrowserWindow }, bUrl) => {
		const w = BrowserWindow.getAllWindows().find((win) => win.webContents.getURL().startsWith(bUrl));
		return w?.isVisible() ?? false;
	}, srvB.url);
	expect(bVisible).toBe(true);

	// Now system B reports the call as answered: call page opens once (#528)
	await pageB.evaluate(() => {
		(window as unknown as { neopbxDesktop: { reportState(s: unknown): void } }).neopbxDesktop.reportState({
			registration: 'registered',
			in_call: true,
			ringing: [],
			active_calls: [{ call_id: 'ring-b', number: '+493023125417', name: 'Nordlicht' }]
		});
	});
	await expect.poll(opened).toContain('https://crm.example.com/find?phone=%2B493023125417');

	// Clear calls before next tests
	for (const p of [pageA, pageB]) {
		await p.evaluate(() => {
			(window as unknown as { neopbxDesktop: { reportState(s: unknown): void } }).neopbxDesktop.reportState({
				registration: 'registered',
				in_call: false,
				ringing: [],
				active_calls: []
			});
		});
	}

	// Native OS notification was posted with Answer & Decline actions and handles Decline action
	const supported = await app.evaluate(({ Notification }) => Notification.isSupported());
	if (supported) {
		await app.evaluate(() => {
			(globalThis as unknown as { notifications: unknown[] }).notifications = [];
		});
		await pageA.evaluate(() => {
			const w = window as unknown as {
				__actions: unknown[];
				neopbxDesktop: { reportState(s: unknown): void };
			};
			w.__actions = [];
			w.neopbxDesktop.reportState({
				registration: 'registered',
				in_call: false,
				ringing: [{ call_id: 'notif-call', number: '+493023125999', name: 'Hannah Klein' }],
				active_calls: []
			});
		});
		await expect
			.poll(() =>
				app.evaluate(() =>
					(globalThis as unknown as { notifications: Array<{ title: string; body: string; actions: unknown[] }> }).notifications.map(
						(n) => ({ title: n.title, body: n.body, actions: n.actions })
					)
				)
			)
			.toEqual([
				{
					title: 'Incoming call on Fernhill IT',
					body: 'Hannah Klein, +49 30 23125 999',
					actions: [
						{ type: 'button', text: 'Answer' },
						{ type: 'button', text: 'Decline' }
					]
				}
			]);
		// Trigger Decline action (index 1) on the native notification
		await app.evaluate(() => {
			const list = (
				globalThis as unknown as { notifications: Array<{ instance: Electron.Notification }> }
			).notifications;
			const last = list[list.length - 1]!.instance;
			(last as unknown as NodeJS.EventEmitter).emit('action', { actionIndex: 1 }, 1);
		});
		await expect
			.poll(() => pageA.evaluate(() => (window as unknown as { __actions: unknown[] }).__actions))
			.toEqual([{ action: 'decline', call_id: 'notif-call' }]);
		await pageA.evaluate(() => {
			(window as unknown as { neopbxDesktop: { reportState(s: unknown): void } }).neopbxDesktop.reportState({
				registration: 'registered',
				in_call: false,
				ringing: [],
				active_calls: []
			});
		});
	}
});

test('asks beside an emergency call, on its own page, before another system turns to a call', async () => {
	type Bridge = {
		reportState(s: unknown): void;
		mayTakeCall(id: string): Promise<string>;
		emergencyDialled(): void;
		getBesideQuestion(): Promise<{ id: number } | null>;
		besideQuestionShown(id: number, inSight: boolean): void;
		answerBesideQuestion(id: number, take: boolean): void;
	};
	type Win = { neopbxDesktop: Bridge };
	const report = (page: Page, state: object) =>
		page.evaluate(
			(s) =>
				(window as unknown as Win).neopbxDesktop.reportState({
					registration: 'registered',
					in_call: false,
					ringing: [],
					active_calls: [],
					...s
				}),
			state
		);
	const emergency = { in_call: true, emergency_call: 'talking' };
	const turn = (page: Page, id: string) =>
		page.evaluate((id) => (window as unknown as Win).neopbxDesktop.mayTakeCall(id), id);
	const question = (page: Page) =>
		page.evaluate(() => (window as unknown as Win).neopbxDesktop.getBesideQuestion());
	/** The page has the question on its screen, as the web caller says */
	const shows = async (page: Page) => {
		await expect.poll(() => question(page), { intervals: [50] }).not.toBeNull();
		const id = (await question(page))!.id;
		await page.evaluate((id) => (window as unknown as Win).neopbxDesktop.besideQuestionShown(id, true), id);
		return id;
	};
	const answer = (page: Page, id: number, take: boolean) =>
		page.evaluate(
			([id, take]) =>
				(window as unknown as Win).neopbxDesktop.answerBesideQuestion(id as number, take as boolean),
			[id, take]
		);
	const front = (srv: FakeServer) =>
		app.evaluate(
			({ BrowserWindow }, url) => {
				const w = BrowserWindow.getAllWindows().find((w) => w.webContents.getURL().startsWith(url));
				w?.show();
				return w?.isVisible() ?? false;
			},
			srv.url
		);
	const inFront = (srv: FakeServer) =>
		app.evaluate(
			({ BrowserWindow }, url) =>
				BrowserWindow.getAllWindows()
					.find((w) => w.webContents.getURL().startsWith(url))
					?.isVisible() ?? false,
			srv.url
		);
	expect(await front(srvB)).toBe(true);

	// Without an emergency call nothing is asked
	expect(await turn(pageB, 'ring-b')).toBe('go');
	await report(pageA, emergency);
	await report(pageB, {
		ringing: [{ call_id: 'ring-b', number: '201', name: 'Jonas Weber' }],
		active_calls: [{ call_id: 'held-b', number: '202', name: 'Lea Brandt' }]
	});

	// A page that shows nothing holds nobody up
	expect(await turn(pageB, 'ring-b')).toBe('unasked');
	expect(await question(pageA)).toBeNull();

	const yes = turn(pageB, 'ring-b');
	const first = await shows(pageA);
	await expect.poll(() => inFront(srvA)).toBe(true);
	expect(await question(pageB)).toBeNull();
	await answer(pageA, first, true);
	expect(await yes).toBe('go');
	// The same call again: nobody asks
	expect(await turn(pageB, 'ring-b')).toBe('go');

	// An emergency number waits for nobody and ends the question
	const left = turn(pageB, 'held-b');
	await shows(pageA);
	await pageB.evaluate(() => (window as unknown as Win).neopbxDesktop.emergencyDialled());
	expect(await left).toBe('stay');
	expect(await question(pageA)).toBeNull();

	await report(pageA, {});
	await report(pageB, {});
});

test('confirms tel:, sip: and emergency links arriving at a running instance', async () => {
	await pageA.evaluate(() => {
		(window as unknown as { __dials: unknown[] }).__dials = [];
	});
	await pageB.evaluate(() => {
		(window as unknown as { __dials: unknown[] }).__dials = [];
	});

	// Second instance passes a tel: link -> opens confirmation dialog with system picker
	const confirmWinPromise = app.waitForEvent('window');
	await app.evaluate(({ app: a }) => {
		a.emit('second-instance', {}, ['neopbx-desktop', 'tel:+49-30-23125417'], '');
	});
	const confirmWin = await confirmWinPromise;
	await expect(confirmWin.getByRole('heading', { level: 1, name: 'Call from phone link' })).toBeVisible();
	await expect(confirmWin.getByText('+49 30 23125 417')).toBeVisible();

	// Nothing dialled before user confirms
	expect(await pageA.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials)).toEqual([]);
	expect(await pageB.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials)).toEqual([]);

	// Pick Fernhill IT and click Call
	await confirmWin.getByRole('radio', { name: 'Fernhill IT' }).click();
	await confirmWin.getByRole('button', { name: 'Call' }).click();
	await expect
		.poll(() => pageA.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials))
		.toEqual([{ number: '+493023125417', call: true }]);

	// Emergency number shows amber warning and never dials on Escape
	const emWinPromise = app.waitForEvent('window');
	await app.evaluate(({ app: a }) => {
		a.emit('open-url', { preventDefault() {} }, 'tel:112');
	});
	const emWin = await emWinPromise;
	await expect(emWin.getByText('This is an emergency number. Confirm before calling.')).toBeVisible();
	const emClosed = emWin.waitForEvent('close');
	await emWin.keyboard.down('Escape').catch(() => undefined);
	await emClosed;
	expect(await pageA.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials)).toHaveLength(1);

	// sip: link normalises and guards against mid-prompt link swaps
	const sipWinPromise = app.waitForEvent('window');
	await app.evaluate(({ app: a }) => {
		a.emit('open-url', { preventDefault() {} }, 'sip:202@example.com');
	});
	const sipWin = await sipWinPromise;
	await expect(sipWin.getByText('From a sip: link')).toBeVisible();

	// A stale promptId decision cannot trigger a call or close the active confirmation
	await sipWin.evaluate(() => {
		(
			window as unknown as {
				neopbxApp: { linkDecision(d: { promptId: string; action: 'call' }): void };
			}
		).neopbxApp.linkDecision({ promptId: 'stale-prompt-id', action: 'call' });
	});
	expect(sipWin.isClosed()).toBe(false);
	expect(await pageB.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials)).toEqual([]);

	// Replacing an open prompt briefly disarms Call/Prefill, then accepts the confirmed new number
	await app.evaluate(({ app: a }) => {
		a.emit('open-url', { preventDefault() {} }, 'sip:202@example.com');
	});
	await expect(sipWin.getByRole('button', { name: 'Put in dial pad' })).toBeEnabled();
	await sipWin.getByRole('radio', { name: 'Branch Office' }).click();
	await sipWin.getByRole('button', { name: 'Put in dial pad' }).click();
	await expect
		.poll(() => pageB.evaluate(() => (window as unknown as { __dials: unknown[] }).__dials))
		.toEqual([{ number: '202', call: false }]);
});

async function clickAndWaitForPickerClose(picker: Page, name: string) {
	await Promise.all([
		picker.waitForEvent('close'),
		picker
			.getByRole('button', { name })
			.click()
			.catch((error: unknown) => {
				if (
					!picker.isClosed() ||
					!(error instanceof Error) ||
					!error.message.includes('Target page, context or browser has been closed')
				) {
					throw error;
				}
			})
	]);
}

test('allows microphone and camera for system origins and blocks navigation to app pages', async () => {
	const perms = await pageA.evaluate(async () => {
		const a = await navigator.mediaDevices.getUserMedia({ audio: true });
		a.getTracks().forEach((tr) => tr.stop());
		const v = await navigator.mediaDevices.getUserMedia({ video: true });
		v.getTracks().forEach((tr) => tr.stop());
		return { audio: a.getAudioTracks().length, video: v.getVideoTracks().length };
	});
	expect(perms).toEqual({ audio: 1, video: 1 });

	// A compromised server page cannot open or navigate itself to neopbx-app://
	expect(await pageA.evaluate(() => window.open('neopbx-app://pages/setup.html?mode=settings'))).toBeNull();
	await pageA.evaluate(() => {
		location.href = 'neopbx-app://pages/setup.html?mode=settings';
	});
	await pageA.waitForTimeout(300);
	expect(new URL(pageA.url()).origin).toBe(srvA.url);
	expect(await pageA.evaluate(() => document.getElementById('server-label')?.textContent)).toBe('Fernhill IT');

	// Cross-origin subframes are blocked without opening external browser tabs; same-origin subframes get no bridge
	const openedBefore = (await opened()).length;
	const frameChecks = await pageA.evaluate(async (otherOrigin) => {
		const cross = document.createElement('iframe');
		cross.src = `${otherOrigin}/phone`;
		document.body.appendChild(cross);
		await new Promise((r) => setTimeout(r, 250));
		let crossHref = 'blocked';
		try {
			crossHref = cross.contentWindow?.location.href ?? 'null';
		} catch {
			crossHref = 'cross-origin-loaded';
		}
		cross.remove();

		const same = document.createElement('iframe');
		const loaded = new Promise<void>((r) => {
			same.onload = () => r();
		});
		same.src = '/subframe';
		document.body.appendChild(same);
		await loaded;
		const sameHasBridge = Boolean(
			(same.contentWindow as unknown as { neopbxDesktop?: unknown } | null)?.neopbxDesktop
		);
		same.remove();
		return { crossHref, sameHasBridge };
	}, srvB.url);
	expect(frameChecks.crossHref).not.toBe('cross-origin-loaded');
	expect(frameChecks.crossHref).not.toContain(srvB.url);
	expect(frameChecks.sameHasBridge).toBe(false);
	expect((await opened()).length).toBe(openedBefore);

	// Screen picker renders thumbnail PNGs under strict img-src 'self' CSP
	await app.evaluate(
		({ desktopCapturer, nativeImage }, iconFile) => {
			const img = nativeImage.createFromPath(iconFile);
			desktopCapturer.getSources = async () =>
				[
					{
						id: 'screen:0:0',
						name: 'Primary Display',
						thumbnail: img,
						display_id: '0',
						appIcon: nativeImage.createEmpty()
					}
				] as Electron.DesktopCapturerSource[];
		},
		path.join(appDir, 'dist/pages/app-icon-64.png')
	);
	await pageB.evaluate(() => {
		const btn = document.createElement('button');
		btn.id = 'trigger-screen-share';
		btn.textContent = 'Share screen';
		btn.onclick = () => {
			(window as unknown as { __displayResult: Promise<string> }).__displayResult =
				navigator.mediaDevices.getDisplayMedia({ video: true }).then(
					() => 'shared',
					() => 'cancelled'
				);
		};
		document.body.appendChild(btn);
	});
	const pickerOpened = app.waitForEvent('window', { timeout: 10_000 });
	await pageB.locator('#trigger-screen-share').click();
	const screenWin = await pickerOpened;
	await expect(screenWin.getByRole('heading', { level: 1, name: 'Share your screen' })).toBeVisible();
	await expect(screenWin.getByText('Primary Display')).toBeVisible();
	await expect
		.poll(() =>
			screenWin.evaluate(() => {
				const img = document.querySelector<HTMLImageElement>('.screen-card img');
				return img && img.complete ? img.naturalWidth : 0;
			})
		)
		.toBe(64);
	await clickAndWaitForPickerClose(screenWin, 'Cancel');
	expect(
		await pageB.evaluate(() => (window as unknown as { __displayResult: Promise<string> }).__displayResult)
	).toBe('cancelled');

	// WebHID chooser grants only the explicitly chosen device for that system's origin
	const hidOpened = app.waitForEvent('window', { timeout: 10_000 });
	await app.evaluate(({ BrowserWindow }, aUrl) => {
		const g = globalThis as unknown as { __hidPicked: string | null };
		g.__hidPicked = null;
		const w = BrowserWindow.getAllWindows().find((win) => win.webContents.getURL().startsWith(aUrl));
		if (!w) {
			g.__hidPicked = 'missing';
			return;
		}
		(w.webContents.session as unknown as NodeJS.EventEmitter).emit(
			'select-hid-device',
			{ preventDefault() {} },
			{
				deviceList: [
					{
						deviceId: 'hid-headset-1',
						name: 'Office Headset',
						vendorId: 0x0b0e,
						productId: 0x2467,
						collections: []
					}
				],
				frame: w.webContents.mainFrame
			},
			(picked: string) => {
				g.__hidPicked = picked;
			}
		);
	}, srvA.url);
	const hidWin = await hidOpened;
	await expect(hidWin.getByRole('heading', { level: 1, name: 'Choose a headset' })).toBeVisible();
	await expect(hidWin.getByText('Office Headset')).toBeVisible();
	await clickAndWaitForPickerClose(hidWin, 'Allow');
	await expect
		.poll(() => app.evaluate(() => (globalThis as unknown as { __hidPicked: string | null }).__hidPicked))
		.toBe('hid-headset-1');
});

test('shows the unreachable page with backoff when a server stops and recovers on retry', async () => {
	await srvB.stop();
	await pageB.reload().catch(() => undefined);
	await expect(pageB.getByRole('heading', { level: 1, name: 'The server cannot be reached' })).toBeVisible();
	await expect(pageB.getByText(/Trying again in/)).toBeVisible();
	// Fernhill IT stays healthy while Branch Office is offline
	expect(await pageA.evaluate(() => document.getElementById('server-label')?.textContent)).toBe('Fernhill IT');

	// Restart Branch Office and click Try again
	await srvB.restart();
	await pageB.getByRole('button', { name: 'Try again' }).click();
	await expect(pageB.locator('#server-label')).toHaveText('Branch Office');
});

test('refuses TLS certificate errors without click-through', async () => {
	await srvB.stop();
	const certResult = await app.evaluate(({ app: a, BrowserWindow }, bUrl) => {
		const w = BrowserWindow.getAllWindows().find((win) => win.webContents.getURL().startsWith(bUrl));
		if (!w) return { prevented: false, allowed: true };
		let allowed: boolean | null = null;
		let prevented = false;
		a.emit(
			'certificate-error',
			{
				preventDefault() {
					prevented = true;
				}
			},
			w.webContents,
			bUrl,
			'ERR_CERT_AUTHORITY_INVALID',
			{},
			(ok: boolean) => {
				allowed = ok;
			}
		);
		return { prevented, allowed };
	}, srvB.url);
	expect(certResult).toEqual({ prevented: true, allowed: false });
	await expect(
		pageB.getByRole('heading', { level: 1, name: 'The server certificate is not trusted' })
	).toBeVisible();
	await expect(pageB.getByText(/will not connect to it/)).toBeVisible();
	// Recover cleanly back to Branch Office
	await srvB.restart();
	await pageB.getByRole('button', { name: 'Try again' }).click();
	await expect(pageB.locator('#server-label')).toHaveText('Branch Office');
});

test('saves a redacted diagnostics file without leaked phone numbers', async () => {
	const outPath = path.join(profile, 'diag-out.txt');
	await app.evaluate(({ dialog }, targetPath) => {
		dialog.showSaveDialog = async () => ({ canceled: false, filePath: targetPath });
	}, outPath);

	const settingsOpened = app.waitForEvent('window');
	await pageB.evaluate(() => {
		(window as unknown as { neopbxDesktop: { openSystemsManager(): void } }).neopbxDesktop.openSystemsManager();
	});
	const settingsWin = await settingsOpened;
	await settingsWin.getByRole('button', { name: 'Save diagnostics…' }).click();
	await expect(settingsWin.getByText('Diagnostics saved.')).toBeVisible();
	await settingsWin.close();

	const report = fs.readFileSync(outPath, 'utf8');
	expect(report).toContain('NeoPBX Desktop Diagnostics (redacted)');
	expect(report).toContain('Phone systems (2)');
	expect(report).not.toContain('23125417');
});

test('renames, reorders and removes a phone system while clearing its partition', async () => {
	const removedPartition = `persist:neopbx-${sysBId}`;
	await pageB.evaluate(() => {
		localStorage.setItem('wipe_check', 'secret-session-data');
		document.cookie = 'neopbx_sid=secret-cookie-value; path=/';
	});
	expect(await pageB.evaluate(() => localStorage.getItem('wipe_check'))).toBe('secret-session-data');
	const cookiesBefore = await app.evaluate(
		({ session }, part) => session.fromPartition(part).cookies.get({ name: 'neopbx_sid' }),
		removedPartition
	);
	expect(cookiesBefore).toHaveLength(1);

	const settingsOpened = app.waitForEvent('window');
	await pageB.evaluate(() => {
		(window as unknown as { neopbxDesktop: { openSystemsManager(): void } }).neopbxDesktop.openSystemsManager();
	});
	const settingsWin = await settingsOpened;

	// Rename Branch Office to Berlin HQ
	const rows = settingsWin.locator('#systems-list .list-row');
	await expect(rows).toHaveCount(2);
	await rows.nth(1).getByRole('button', { name: 'Rename' }).click();
	await rows.nth(1).locator('input[type="text"]').fill('Berlin HQ');
	await rows.nth(1).getByRole('button', { name: 'Save' }).click();
	await expect(rows.nth(1).locator('strong')).toHaveText('Berlin HQ');

	// Move Berlin HQ up to first position
	await rows.nth(1).getByRole('button', { name: 'Move up' }).click();
	await expect(rows.nth(0).locator('strong')).toHaveText('Berlin HQ');
	await expect(rows.nth(1).locator('strong')).toHaveText('Fernhill IT');

	// Remove Berlin HQ -> closes its window, wipes its exact partition and keeps Fernhill IT visible
	const bClosed = pageB.waitForEvent('close');
	await rows.nth(0).getByRole('button', { name: 'Remove' }).click();
	await bClosed;
	await expect(rows).toHaveCount(1);
	await expect(rows.nth(0).locator('strong')).toHaveText('Fernhill IT');

	await expect
		.poll(() =>
			app.evaluate(
				({ session }, part) => session.fromPartition(part).cookies.get({ name: 'neopbx_sid' }),
				removedPartition
			)
		)
		.toEqual([]);
	const aStillVisible = await app.evaluate(({ BrowserWindow }, aUrl) => {
		const w = BrowserWindow.getAllWindows().find((win) => win.webContents.getURL().startsWith(aUrl));
		return w?.isVisible() ?? false;
	}, srvA.url);
	expect(aStillVisible).toBe(true);

	// Re-adding srvB creates a fresh partition without any old localStorage data
	await settingsWin.getByRole('button', { name: 'Add phone system' }).click();
	await settingsWin.getByLabel('Server address').fill(srvB.url);
	await settingsWin.getByLabel('Display name').fill('Branch Reborn');
	const freshWin = app.waitForEvent('window');
	await settingsWin.getByRole('button', { name: 'Add' }).click();
	const pageB2 = await freshWin;
	await expect(pageB2.locator('#server-label')).toHaveText('Branch Office');
	expect(await pageB2.evaluate(() => localStorage.getItem('wipe_check'))).toBeNull();
	expect(await pageB2.evaluate(() => localStorage.getItem('partition_marker'))).toBeNull();
	expect(await pageB2.evaluate(() => localStorage.getItem('neopbx_client_id'))).toBeNull();
	expect(
		await pageB2.evaluate(
			() => (window as unknown as { neopbxDesktop?: { deviceName?: string } }).neopbxDesktop?.deviceName
		)
	).toBe(deviceNameHint(os.hostname()));
	await settingsWin.close();
	pageB = pageB2;
});

// Last: Playwright has no page after a crash
test('a page that crashes in an emergency call holds nobody up, and is loaded again', async () => {
	type Bridge = {
		reportState(s: unknown): void;
		mayTakeCall(id: string): Promise<string>;
		getBesideQuestion(): Promise<{ id: number } | null>;
		besideQuestionShown(id: number, inSight: boolean): void;
	};
	type Win = { neopbxDesktop: Bridge };
	await pageA.evaluate(() =>
		(window as unknown as Win).neopbxDesktop.reportState({
			registration: 'registered',
			in_call: true,
			emergency_call: 'talking',
			ringing: []
		})
	);
	const may = pageB.evaluate(() => (window as unknown as Win).neopbxDesktop.mayTakeCall(''));
	const question = () => pageA.evaluate(() => (window as unknown as Win).neopbxDesktop.getBesideQuestion());
	await expect.poll(question, { intervals: [50] }).not.toBeNull();
	const id = (await question())!.id;
	await pageA.evaluate((id) => (window as unknown as Win).neopbxDesktop.besideQuestionShown(id, true), id);
	// Killed: a crash would first write a dump on some systems, and take minutes to end
	await app.evaluate(({ BrowserWindow }, url) => {
		const w = BrowserWindow.getAllWindows().find((w) => w.webContents.getURL().startsWith(url));
		process.kill(w!.webContents.getOSProcessId(), 'SIGKILL');
	}, srvA.url);
	expect(await may).toBe('go');
	expect(await pageB.evaluate(() => (window as unknown as Win).neopbxDesktop.mayTakeCall(''))).toBe('go');
	await expect
		.poll(() =>
			app.evaluate(({ BrowserWindow }, url) => {
				const c = BrowserWindow.getAllWindows().find((w) => w.webContents.getURL().startsWith(url))?.webContents;
				return c && !c.isCrashed() ? c.executeJavaScript("document.querySelector('h1')?.textContent") : null;
			}, srvA.url)
		)
		.toBe('Fernhill IT');
});
