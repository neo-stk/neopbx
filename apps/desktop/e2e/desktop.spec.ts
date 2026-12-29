/**
 * The desktop app in Electron against a seeded server (docs/test-stack.md):
 * the first start checks the address, the web caller opens and signs Ben
 * Schulz in, a tel: link confirms and reaches the dial pad through the
 * bridge, the mini window stays on top at the screen's corner and opens
 * where it was moved to, the incoming call window answers through the
 * bridge, other sites open in the browser, microphone and camera are
 * granted while other permissions are denied, and a ringing call opens
 * the page set for incoming calls.
 *
 *   node build.ts
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> xvfb-run -a npx playwright test e2e/desktop.spec.ts
 */
import { _electron as electron, expect, test, type ElectronApplication, type Page } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const appDir = path.resolve(here, '..');
const server = process.env.NEOPBX_URL ?? '';
const secrets = process.env.E2E_SECRETS_DIR ?? '';

test.skip(!server || !secrets, 'needs NEOPBX_URL and E2E_SECRETS_DIR (the main instance of the test stack)');
test.describe.configure({ mode: 'serial' });

const CRM = 'https://crm.fernhill.example/search?phone={number}';

let app: ElectronApplication;
let profile: string;
let phone: Page;
let other: http.Server;
let otherURL: string;

test.beforeAll(async () => {
	expect(fs.existsSync(path.join(appDir, 'dist/main.cjs')), 'run node build.ts first').toBe(true);
	// A server that answers like something else entirely
	other = http.createServer((_req, res) => {
		res.writeHead(200, { 'Content-Type': 'application/json' });
		res.end('{"success":true,"data":{"status":"ok"}}');
	});
	await new Promise<void>((r) => other.listen(0, '127.0.0.1', r));
	otherURL = `http://127.0.0.1:${(other.address() as AddressInfo).port}`;
	// A v1 profile with a page for incoming calls set and no shortcut, migrated on load
	profile = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-desktop-'));
	fs.writeFileSync(
		path.join(profile, 'settings.json'),
		JSON.stringify({
			version: 1,
			server: '',
			sealed: false,
			launchAtLogin: false,
			protocols: true,
			hotkey: '',
			callPage: CRM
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
	// Links to other sites go to the default browser: record them instead
	await app.evaluate(({ shell }) => {
		const g = globalThis as unknown as { opened: string[] };
		g.opened = [];
		shell.openExternal = async (url: string) => {
			g.opened.push(url);
		};
	});
});

test.afterAll(async () => {
	await app?.close();
	other?.close();
	if (profile) fs.rmSync(profile, { recursive: true, force: true });
});

const password = () => fs.readFileSync(path.join(secrets, 'e2e_password'), 'utf8').trim();
const opened = () => app.evaluate(() => (globalThis as unknown as { opened: string[] }).opened);

/**
 * #1882: what the computer and the app were doing when the first window did not show its page: the
 * processes and what each waits in (Electron's, D-Bus's, a keyring's), the main process's threads, the
 * app's own log, and the session's D-Bus address.
 */
function firstStartState(): string {
	const run = (cmd: string, args: string[]) => {
		try {
			return execFileSync(cmd, args, { encoding: 'utf8', timeout: 10_000 });
		} catch (e) {
			return `${cmd}: ${(e as Error).message}`;
		}
	};
	const pid = app.process().pid;
	const threads = pid
		? run('sh', ['-c', `for t in /proc/${pid}/task/*; do echo "$(cat $t/comm) $(cat $t/wchan) $(cut -d' ' -f3 $t/stat)"; done`])
		: 'no main process';
	const logs = path.join(profile, 'logs');
	const log = fs.existsSync(logs)
		? fs.readdirSync(logs).map((f) => `${f}:\n${fs.readFileSync(path.join(logs, f), 'utf8').slice(-4000)}`).join('\n')
		: 'no log folder';
	return [
		`DBUS_SESSION_BUS_ADDRESS=${process.env.DBUS_SESSION_BUS_ADDRESS ?? '(unset)'} DISPLAY=${process.env.DISPLAY ?? '(unset)'}`,
		run('ps', ['-eo', 'pid,ppid,stat,wchan:32,etime,args', '--forest']).split('\n').filter((l) => /electron|dbus|keyring|kwallet|secret|Xvfb|NeoPBX/i.test(l)).join('\n'),
		`main process ${pid} threads (name, wait channel, state):\n${threads}`,
		`windows: ${app.windows().map((w) => w.url()).join(', ')}`,
		log
	].join('\n');
}

test('the first start checks the address and opens the server’s web caller', async () => {
	const setup = await app.firstWindow();
	try {
		await expect(setup.getByRole('heading', { level: 1, name: 'Connect to your phone system' })).toBeVisible();
	} catch (e) {
		console.log(`#1882 the first window without its page:\n${firstStartState()}`);
		throw e;
	}
	const field = setup.getByLabel('Server address');
	await field.fill('http://pbx.fernhill.example');
	await setup.getByRole('button', { name: 'Connect' }).click();
	await expect(setup.getByText(/starts with https/)).toBeVisible();
	await expect(field).toHaveAttribute('aria-invalid', 'true');

	await field.fill(otherURL);
	await setup.getByRole('button', { name: 'Connect' }).click();
	await expect(setup.getByText('This address is no NeoPBX server.')).toBeVisible();

	await field.fill(server);
	const next = app.waitForEvent('window');
	await setup.getByRole('button', { name: 'Connect' }).click();
	phone = await next;
	await phone.waitForURL(/\/login/);
	await phone.getByLabel('Username').fill('e2e_user');
	await phone.getByLabel('Password', { exact: false }).first().fill(password());
	await phone.getByRole('button', { name: 'Sign in', exact: true }).click();
	await phone.waitForURL(/\/phone/);
	// The first run in this profile offers the audio test
	await expect(phone.getByRole('heading', { level: 1, name: 'Test your audio' })).toBeVisible();
	await phone.getByRole('button', { name: 'Start' }).click();
	await expect(phone.getByRole('combobox', { name: 'Name or number' })).toBeVisible();
	expect(
		await phone.evaluate(
			() => (window as unknown as { neopbxDesktop?: { version: number } }).neopbxDesktop?.version
		)
	).toBe(1);
});

test('a tel: link puts its number on the dial pad', async () => {
	const confirmPromise = app.waitForEvent('window');
	await app.evaluate(({ app: a }) => {
		a.emit('open-url', { preventDefault() {} }, 'tel:+49-30-23125000');
	});
	const confirmWin = await confirmPromise;
	await expect(confirmWin.getByRole('heading', { level: 1, name: 'Call from phone link' })).toBeVisible();
	// The button closes the window it is in, which can end the page before
	// Playwright's click returns: only that error is fine
	await confirmWin
		.getByRole('button', { name: 'Put in dial pad' })
		.click()
		.catch((error: unknown) => {
			if (!confirmWin.isClosed()) throw error;
		});
	await expect(phone.getByRole('combobox', { name: 'Name or number' })).toHaveValue(/^\+49 ?30 ?23125 ?000$/);
});

test('the mini window stays on top at the corner of the screen and opens where it was moved to', async () => {
	const mini = async () => {
		const shown = app.waitForEvent('window');
		const opened = await phone.evaluate(() => {
			const w = window.open('', 'neopbx-mini', 'popup,width=320,height=120');
			(window as unknown as { __mini?: Window | null }).__mini = w;
			return !!w;
		});
		expect(opened).toBe(true);
		return shown;
	};
	const closedInOpener = () =>
		phone.evaluate(() => (window as unknown as { __mini?: Window | null }).__mini?.closed ?? true);
	const info = () =>
		app.evaluate(({ BrowserWindow, screen }) => {
			const w = BrowserWindow.getAllWindows().find(
				(x) => !x.isDestroyed() && !x.webContents.isDestroyed() && x.webContents.getURL() === 'about:blank'
			);
			const area = screen.getPrimaryDisplay().workArea;
			return w ? { onTop: w.isAlwaysOnTop(), bounds: w.getBounds(), area } : null;
		});
	const first = await mini();
	const a = await info();
	expect(a?.onTop).toBe(true);
	expect(a?.bounds).toMatchObject({ width: 320, height: 120 });
	expect(a!.bounds.x + a!.bounds.width).toBe(a!.area.x + a!.area.width - 16);
	expect(a!.bounds.y + a!.bounds.height).toBe(a!.area.y + a!.area.height - 16);
	// Moved, closed and opened again: where it was moved to
	await app.evaluate(({ BrowserWindow }) => {
		BrowserWindow.getAllWindows()
			.find((x) => !x.isDestroyed() && !x.webContents.isDestroyed() && x.webContents.getURL() === 'about:blank')
			?.setPosition(100, 120);
	});
	await expect.poll(() => fs.readFileSync(path.join(profile, 'settings.json'), 'utf8')).toContain('"x": 100');
	await first.close();
	await expect.poll(info).toBeNull();
	await expect.poll(closedInOpener).toBe(true);
	await mini();
	expect((await info())?.bounds).toMatchObject({ x: 100, y: 120 });
	// Any other window the page asks for is refused
	expect(await phone.evaluate(() => window.open('', 'another-window'))).toBeNull();
	await app.evaluate(({ BrowserWindow }) => {
		BrowserWindow.getAllWindows()
			.find((x) => !x.isDestroyed() && !x.webContents.isDestroyed() && x.webContents.getURL() === 'about:blank')
			?.close();
	});
	await expect.poll(info).toBeNull();
	await expect.poll(closedInOpener).toBe(true);
});

test('other sites open in the browser, never in the app', async () => {
	expect(await phone.evaluate(() => window.open('https://example.com/elsewhere'))).toBeNull();
	await phone.evaluate(() => {
		location.href = 'https://example.com/away';
	});
	await expect.poll(opened).toEqual(['https://example.com/elsewhere', 'https://example.com/away']);
	expect(new URL(phone.url()).origin).toBe(server);
});

test('the server gets the microphone and camera while other permissions are denied', async () => {
	const audio = await phone.evaluate(async () => {
		const s = await navigator.mediaDevices.getUserMedia({ audio: true });
		s.getTracks().forEach((t) => t.stop());
		return s.getAudioTracks().length;
	});
	expect(audio).toBe(1);
	const video = await phone.evaluate(async () => {
		const s = await navigator.mediaDevices.getUserMedia({ video: true });
		s.getTracks().forEach((t) => t.stop());
		return s.getVideoTracks().length;
	});
	expect(video).toBe(1);
	const geo = await phone.evaluate(async () => {
		const st = await navigator.permissions.query({ name: 'geolocation' });
		return st.state;
	});
	expect(geo).toBe('denied');
});

test('the incoming call window answers through the bridge', async () => {
	// On the account page the web caller is not mounted and does not report its own state
	await phone.goto(`${server}/account`);
	await phone.evaluate(() => {
		const w = window as unknown as {
			actions: unknown[];
			neopbxDesktop: { onCallAction(l: (a: unknown) => void): void; reportState(s: unknown): void };
		};
		w.actions = [];
		w.neopbxDesktop.onCallAction((a) => w.actions.push(a));
	});
	await app.evaluate(({ BrowserWindow }) => {
		for (const w of BrowserWindow.getAllWindows()) if (w.webContents.getURL().startsWith('http')) w.hide();
	});
	const shown = app.waitForEvent('window');
	await phone.evaluate(() =>
		(window as unknown as { neopbxDesktop: { reportState(s: unknown): void } }).neopbxDesktop.reportState({
			registration: 'registered',
			in_call: false,
			ringing: [{ call_id: 'c1', number: '+493023125000', name: 'Lena Vogt' }]
		})
	);
	const incoming = await shown;
	await expect(incoming.getByText('Lena Vogt')).toBeVisible();
	// The page for incoming calls opens in the browser with the caller's number, once
	await expect.poll(opened).toContain('https://crm.fernhill.example/search?phone=%2B493023125000');
	await expect(incoming.getByText('+493023125000')).toBeVisible();
	await incoming.getByRole('button', { name: 'Answer' }).click();
	await expect
		.poll(() => phone.evaluate(() => (window as unknown as { actions: unknown[] }).actions))
		.toEqual([{ action: 'answer', call_id: 'c1' }]);
	expect(
		await app.evaluate(({ BrowserWindow }) =>
			BrowserWindow.getAllWindows().some((w) => w.webContents.getURL().startsWith('http') && w.isVisible())
		)
	).toBe(true);
	// A state of the wrong shape changes nothing
	await phone.evaluate(() =>
		(window as unknown as { neopbxDesktop: { reportState(s: unknown): void } }).neopbxDesktop.reportState({
			registration: 'registered',
			in_call: false,
			ringing: [{ call_id: 'c 2 <script>', number: '1', name: 'x' }]
		})
	);
	await expect(incoming.getByText('Lena Vogt')).toBeVisible();
});
