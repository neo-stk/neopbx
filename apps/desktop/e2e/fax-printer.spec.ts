/**
 * Print to fax on Linux, like a customer: the app from dist/ in Electron
 * with two phone systems (the seeded server of the test stack, whose web
 * caller is the branch's, and the fake one of fake-pbx.ts, which keeps the
 * printer while Ben is signed out of the stack), the printer put into a
 * real CUPS, documents printed with lp, the web caller's fax sender driven
 * like a person, and the faxes checked page by page in the server's PDF.
 *
 *   node build.ts
 *   NEOPBX_URL=... E2E_SECRETS_DIR=... FAX_E2E=cups xvfb-run -a npx playwright test e2e/fax-printer.spec.ts
 *
 * FAX_E2E_LP and FAX_E2E_LPSTAT replace lp and lpstat (a cupsd in a container
 * on a developer's machine), CUPS_SERVER names cupsd's socket.
 */
import { _electron as electron, expect, request, test, type ElectronApplication, type Page } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { startFakePbx } from './fake-pbx.ts';
import { barAt, pdfImages, testPdf, type PdfPage } from './fax-docs.ts';

const here = path.dirname(fileURLToPath(import.meta.url));
const appDir = path.resolve(here, '..');
const server = process.env.NEOPBX_URL ?? '';
const secrets = process.env.E2E_SECRETS_DIR ?? '';

test.skip(!server || !secrets || process.env.FAX_E2E !== 'cups', 'needs NEOPBX_URL, E2E_SECRETS_DIR and FAX_E2E=cups (a CUPS this account may add printers to)');
test.describe.configure({ mode: 'serial' });

const cmd = (env: string, fallback: string) => (process.env[env] ?? fallback).split(' ');
/** The queue the printer program made: its name and port, from its state in the profile. */
const ours = (): { queue: string; port: number } => {
	try {
		const st = JSON.parse(fs.readFileSync(path.join(profile, 'fax-printer', 'state.json'), 'utf8')) as { queue?: string; port?: number };
		return { queue: st.queue ?? '', port: st.port ?? 0 };
	} catch {
		return { queue: '', port: 0 };
	}
};
/** Prints a file on the paper a person picks in the print dialog (A4 unless said). */
const lp = (file: string, media = 'A4') => {
	const [bin, ...pre] = cmd('FAX_E2E_LP', 'lp');
	return execFileSync(bin!, [...pre, '-d', ours().queue, '-o', `media=${media}`, file], { encoding: 'utf8' });
};
/** The line of lpstat -v of the account's queue, "" while it is not there with its address. */
const ourLine = () => {
	const { queue, port } = ours();
	return (queue && lpstat().split('\n').find((l) => l.startsWith(`device for ${queue}:`) && l.includes(`127.0.0.1:${port}/`))) || '';
};
const lpstat = () => {
	const [bin, ...pre] = cmd('FAX_E2E_LPSTAT', 'lpstat');
	try {
		return execFileSync(bin!, [...pre, '-v'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
	} catch {
		return '';
	}
};

/** The jobs CUPS still holds for the account's queue: "" once the printer program took them all. */
const jobs = () => {
	const [bin, ...pre] = cmd('FAX_E2E_LPSTAT', 'lpstat');
	try {
		return execFileSync(bin!, [...pre, '-o', ours().queue], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
	} catch {
		return '';
	}
};

/** The rows of a page in the server's PDF, every fourth, with their longest black run in millimetres. */
function rows(p: PdfPage): { y: number; mm: number }[] {
	const out: { y: number; mm: number }[] = [];
	for (let y = 0; y < p.height; y += 4) out.push({ y, mm: barAt(p, (y * 25.4) / 196, ((y + 1) * 25.4) / 196) });
	return out;
}

/** The height in millimetres between the first and the last row with a long black run (the frame's top and bottom). */
function frameHeightMm(p: PdfPage): number {
	const long = rows(p).filter((r) => r.mm > 100);
	if (!long.length) return 0;
	return ((long[long.length - 1]!.y - long[0]!.y) * 25.4) / 196;
}

let app: ElectronApplication;
let profile: string;
let docs: string;
let phone: Page;
let fake: Awaited<ReturnType<typeof startFakePbx>>;
const STACK_ID = 'sys-stack';
const FAKE_ID = 'sys-fake';

/**
 * The stack allows many faxes in 10 minutes, so the spec can run again and
 * again on one stack (--repeat-each): each run sends about four, and the
 * server's default of 30 refused the eighth run's send (#1641). The owner
 * steps up with the password and saves the one setting.
 */
async function allowManyFaxes(): Promise<void> {
	const password = fs.readFileSync(path.join(secrets, 'e2e_password'), 'utf8').trim();
	const ctx = await request.newContext({ baseURL: new URL(server).origin, extraHTTPHeaders: { Accept: 'application/json' } });
	try {
		const csrf = async () =>
			((await (await ctx.get('/api/auth/state')).json()) as { data: { csrf_token: string } }).data.csrf_token;
		const send = async (method: 'POST' | 'PATCH', url: string, data: unknown) => {
			const res = await ctx.fetch(url, { method, data, headers: { 'X-CSRF-Token': await csrf() } });
			expect(res.ok(), `${method} ${url}: ${res.status()}`).toBe(true);
		};
		await send('POST', '/api/auth/login', { username: 'e2e_owner', password, remember: false });
		await send('POST', '/api/auth/step-up', { password });
		await send('PATCH', '/api/fax/settings', { max_faxes_per_10_minutes: 1000 });
	} finally {
		await ctx.dispose();
	}
}

test.beforeAll(async () => {
	expect(fs.existsSync(path.join(appDir, 'dist/main.cjs')), 'run node build.ts first').toBe(true);
	await allowManyFaxes();
	fake = await startFakePbx();
	// Signed out of both systems at first, as on a first start: the app stops the printer, then starts it on Ben's sign-in
	fake.state.signedIn = false;
	profile = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-fax-'));
	// The documents go where cupsd reads them (a shared folder when cupsd runs in a container)
	docs = process.env.FAX_E2E_DOCS ?? fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-fax-docs-'));
	fs.chmodSync(docs, 0o755);
	fs.writeFileSync(path.join(docs, 'letter-2.pdf'), testPdf(2));
	fs.writeFileSync(path.join(docs, 'note-1.pdf'), testPdf(1));
	fs.writeFileSync(path.join(docs, 'landscape-1.pdf'), testPdf(1, { landscape: true }));
	fs.writeFileSync(path.join(docs, 'us-letter-1.pdf'), testPdf(1, { letter: true }));
	for (const f of fs.readdirSync(docs)) fs.chmodSync(path.join(docs, f), 0o644);
	fs.writeFileSync(
		path.join(profile, 'settings.json'),
		JSON.stringify({
			version: 2,
			sealed: false,
			systems: [
				{ id: STACK_ID, name: 'Fernhill IT', origin: new URL(server).origin, partition: `persist:neopbx-system-${STACK_ID}` },
				{ id: FAKE_ID, name: 'Branch office', origin: fake.url, partition: `persist:neopbx-system-${FAKE_ID}` }
			],
			activeSystemId: STACK_ID,
			defaultLinkSystemId: '',
			launchAtLogin: false,
			protocols: false,
			confirmLinks: true,
			hotkeys: { dial: '', answer: '', hangup: '' },
			callPage: '',
			callPageTrigger: 'ringing',
			windowBounds: {}
		})
	);
	await launch();
});

async function launch(): Promise<void> {
	const env: Record<string, string> = {};
	for (const [k, v] of Object.entries(process.env)) if (v !== undefined && k !== 'ELECTRON_RUN_AS_NODE') env[k] = v;
	env.LANG = 'en_US.UTF-8';
	env.LANGUAGE = 'en';
	app = await electron.launch({ args: [appDir, `--profile=${profile}`, '--manage-printer', '--lang=en-US'], env });
	// Notifications are kept to be read; the system's own stay quiet
	await app.evaluate(({ Notification }) => {
		const g = globalThis as unknown as { notes: { title: string; body: string }[] };
		g.notes = [];
		// A virtual display has no notification service: these are read, not shown
		Notification.isSupported = () => true;
		Notification.prototype.show = function (this: Electron.Notification) {
			g.notes.push({ title: this.title, body: this.body });
		};
	});
	// Both systems open a window: Ben signs in to the stack's
	const origin = new URL(server).origin;
	try {
		await expect.poll(() => app.windows().some((w) => w.url().startsWith(origin)), { timeout: 60_000 }).toBe(true);
	} catch (e) {
		console.log(`#1931 no window on ${origin}:\n${await launchState()}`);
		throw e;
	}
	phone = app.windows().find((w) => w.url().startsWith(origin))!;
	const username = phone.getByLabel('Username');
	const fax = phone.getByRole('link', { name: 'Fax', exact: true }).first();
	await expect(username.or(fax)).toBeVisible({ timeout: 30_000 });
	if (await username.isVisible()) await signIn();
	await expect(fax).toBeVisible({ timeout: 30_000 });
}

/**
 * #1931: the app's windows as the app and Playwright see them, the systems in its settings, and the end of
 * its log, when a start opened no window on the stack's origin.
 */
async function launchState(): Promise<string> {
	const seen = app.windows().map((w) => w.url());
	const own = await Promise.race([
		app
			.evaluate(({ BrowserWindow }) =>
				BrowserWindow.getAllWindows().map((w) => `${w.getTitle()} | ${w.webContents.getURL()} | shown ${w.isVisible()} | loading ${w.webContents.isLoading()}`)
			)
			.catch((e: Error) => [`the app did not answer: ${e.message}`]),
		new Promise<string[]>((r) => setTimeout(() => r(['the app did not answer within 10 s']), 10_000))
	]);
	const read = (f: string, tail: number) => {
		try {
			return fs.readFileSync(path.join(profile, f), 'utf8').slice(-tail);
		} catch (e) {
			return `${f}: ${(e as Error).message}`;
		}
	};
	let systems = read('settings.json', 100_000);
	try {
		const parsed = JSON.parse(systems) as { systems?: { id: string; origin: string; name: string }[]; activeSystemId?: string };
		systems = JSON.stringify({ systems: parsed.systems?.map((x) => ({ id: x.id, origin: x.origin, name: x.name })), active: parsed.activeSystemId });
	} catch {
		// shown as it is
	}
	// The stack's server at this moment, from outside the app
	const health = await fetch(new URL('/api/health', server), { signal: AbortSignal.timeout(5000) })
		.then((r) => `${r.status}`)
		.catch((e: Error) => e.message);
	// The service workers that run in each window's session, and whether a stuck window loads at a second try
	const origin = new URL(server).origin;
	const second = await Promise.race([
		app
			.evaluate(async ({ BrowserWindow }, at) => {
				const out: string[] = [];
				for (const w of BrowserWindow.getAllWindows()) {
					const running = w.webContents.session.serviceWorkers.getAllRunning();
					out.push(`${w.getTitle()}: service workers running ${JSON.stringify(Object.values(running).map((r) => r.scope))}`);
				}
				const stuck = BrowserWindow.getAllWindows().find((w) => w.webContents.getURL() === '' && w.webContents.isLoading());
				if (stuck) {
					stuck.webContents.stop();
					void stuck.webContents.loadURL(`${at}/phone`);
					for (let i = 0; i < 30 && !stuck.webContents.getURL().startsWith(at); i++) await new Promise((r) => setTimeout(r, 500));
					out.push(`a second load of the stuck window: ${stuck.webContents.getURL() || '(still none)'}`);
				}
				return out;
			}, origin)
			.catch((e: Error) => [`the app did not answer: ${e.message}`]),
		new Promise<string[]>((r) => setTimeout(() => r(['the app did not answer within 25 s']), 25_000))
	]);
	return [
		`Playwright's pages: ${seen.join(', ')}`,
		`the app's windows:\n${own.join('\n')}`,
		`the stack's /api/health: ${health}`,
		second.join('\n'),
		`settings: ${systems}`,
		`log:\n${read(path.join('logs', 'desktop.log'), 6000)}`
	].join('\n');
}

async function signIn(): Promise<void> {
	await phone.waitForURL(/\/login/);
	await phone.getByLabel('Username').fill('e2e_user');
	await phone.getByLabel('Password', { exact: false }).first().fill(fs.readFileSync(path.join(secrets, 'e2e_password'), 'utf8').trim());
	await phone.getByRole('button', { name: 'Sign in', exact: true }).click();
	await phone.waitForURL(/\/phone/);
	// The first sign-in on a device asks to test the audio
	const audio = phone.getByRole('heading', { level: 1, name: 'Test your audio' });
	await expect(audio.or(phone.getByRole('link', { name: 'Fax', exact: true }).first())).toBeVisible({ timeout: 30_000 });
	if (await audio.isVisible()) await phone.getByRole('button', { name: 'Start' }).click();
}

test.afterAll(async () => {
	await app?.evaluate(({ dialog }) => {
		dialog.showMessageBox = async () => ({ response: 1, checkboxChecked: false });
	}).catch(() => undefined);
	await app?.close();
	fake?.server.close();
	if (profile) fs.rmSync(profile, { recursive: true, force: true });
});

const notes = () => app.evaluate(() => (globalThis as unknown as { notes: { title: string; body: string }[] }).notes);

/** The web caller's sender */
const sheet = () => phone.getByRole('dialog', { name: 'New fax' });
const documents = () => sheet().getByRole('list', { name: 'Documents' }).getByRole('listitem');
const previewPages = () => sheet().getByRole('img', { name: /^Page \d+ of \d+$/ });

/** The newest fax Ben sent, with its document as the server keeps it */
async function lastSent(): Promise<{ id: string; pages: number; remote_number: string; cover: boolean; pdf: string }> {
	return phone.evaluate(async () => {
		const list = (await (await fetch('/api/faxes?direction=out&limit=1')).json()) as {
			data: { items: { id: string; pages: number; remote_number: string; cover: boolean }[] };
		};
		const f = list.data.items[0]!;
		const pdf = new Uint8Array(await (await fetch(`/api/faxes/${f.id}/document`)).arrayBuffer());
		let bin = '';
		for (const b of pdf) bin += String.fromCharCode(b);
		return { ...f, pdf: btoa(bin) };
	});
}

test('the printer goes into CUPS once Ben is signed in, its secret hidden', async () => {
	await expect.poll(ourLine, { timeout: 60_000 }).not.toBe('');
	const line = ourLine();
	expect(line).toMatch(/^device for NeoPBX_Fax[A-Za-z0-9_]*: ipp:\/\/127\.0\.0\.1:\d+\/ipp\/print$/);
	expect(line).not.toContain('fax:');
});

test('a printout the print system kept until the printer program ran is offered with how many and since when, never opened by itself', async () => {
	fake.state.signedIn = true;
	// With the worker registered, Playwright relaunched into a visible window with an empty URL. Three manual tray quits and reopens loaded the phone.
	await phone.evaluate(async () => {
		for (const registration of await navigator.serviceWorker.getRegistrations()) await registration.unregister();
	});
	await app.close();
	const [bin, ...pre] = cmd('FAX_E2E_LP', 'lp');
	const { queue } = ours();
	// The queue holds every print until the printer program takes it for the app (P149)
	const receipt = execFileSync(bin!, [...pre, '-d', queue, '-o', 'media=A4', path.join(docs, 'letter-2.pdf')], { encoding: 'utf8' });
	const job = receipt.split(/\s+/).find((word) => new RegExp(`^${queue}-\\d+$`).test(word));
	if (!job) throw new Error('lp did not return the submitted job ID');
	const heldJobs = () => jobs().split('\n').map((line) => line.split(/\s+/)[0]);
	// The app is closed: its page with it
	await new Promise((r) => setTimeout(r, 3000));
	expect(heldJobs()).toContain(job);
	await launch();
	await phone.getByRole('link', { name: 'Team', exact: true }).first().click();
	await phone.waitForURL(/\/phone\/team$/);
	const offer = phone.getByText(/^1 printout waiting since \d/).first();
	await expect(offer.or(sheet()).first()).toBeVisible({ timeout: 60_000 });
	await expect(offer).toBeVisible();
	// Not opened, so said outside the page too: the window may be in the tray. Its line says why where the
	// app knows it, as of its look at that moment (right after the start that may be before the sign-in)
	await expect.poll(async () => (await notes()).map((n) => n.title)).toContain('1 printout waiting');
	await phone.waitForTimeout(2000);
	await expect(sheet()).toBeHidden();
	await phone.getByRole('link', { name: 'Fax', exact: true }).first().click();
	await phone.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(sheet()).toBeVisible();
	await expect(documents()).toHaveCount(1);
	await expect(documents().first()).toContainText('.tif');
});

test("the sender shows the printout's pages as the recipient gets them and checks the number as the server does", async () => {
	// Nothing typed yet: the To field says what goes there, and no pages are drawn
	await expect(sheet().getByLabel('To')).toHaveValue('');
	await expect(sheet().getByLabel('To')).toHaveAttribute('placeholder', 'Fax number or name');
	await expect(previewPages()).toHaveCount(0);
	await expect(sheet().getByRole('button', { name: /^Send/ })).toBeDisabled();
	await sheet().getByLabel('To').fill('fax the hotel 0');
	await expect(sheet().getByText('This is not a fax number. Check it and type it again.')).toBeVisible({ timeout: 30_000 });
	await sheet().getByLabel('To').fill('+49 30 23125 941');
	await expect(previewPages()).toHaveCount(2, { timeout: 30_000 });
	await expect(sheet().getByRole('button', { name: 'Send 2 pages' })).toBeEnabled();
	if (process.env.FAX_SHOTS_DIR) {
		for (const colorScheme of ['light', 'dark'] as const) {
			await phone.emulateMedia({ colorScheme });
			// The colours change with a short transition
			await phone.waitForTimeout(600);
			await phone.screenshot({ path: path.join(process.env.FAX_SHOTS_DIR, `sender-${colorScheme}.png`) });
		}
		await phone.emulateMedia({ colorScheme: null });
	}
});

test('a page of the printout opens large enough to read, page by page, and going back keeps the fax', async () => {
	await sheet().getByRole('button', { name: 'Page 1 of 2' }).click();
	const reader = sheet().getByRole('region', { name: 'Page 1 of 2' });
	await expect(reader).toBeVisible();
	const big = reader.locator('.big img');
	// Drawn for the viewer's width, larger than the preview's 640 pixels, and shown across most of the sender
	await expect.poll(() => big.evaluate((img: HTMLImageElement) => img.naturalWidth), { timeout: 30_000 }).toBeGreaterThan(640);
	const sheetBox = (await sheet().boundingBox())!;
	expect((await big.boundingBox())!.width).toBeGreaterThan(sheetBox.width * 0.6);
	if (process.env.FAX_SHOTS_DIR) {
		for (const colorScheme of ['light', 'dark'] as const) {
			await phone.emulateMedia({ colorScheme });
			// The colours change with a short transition
			await phone.waitForTimeout(600);
			await phone.screenshot({ path: path.join(process.env.FAX_SHOTS_DIR, `viewer-${colorScheme}.png`) });
		}
		await phone.emulateMedia({ colorScheme: null });
	}
	await reader.focus();
	await phone.keyboard.press('ArrowRight');
	await expect(sheet().getByRole('region', { name: 'Page 2 of 2' })).toBeVisible();
	await sheet().getByRole('button', { name: 'Page 1', exact: true }).click();
	await expect(sheet().getByRole('region', { name: 'Page 1 of 2' })).toBeVisible();
	// Escape goes back to the sender, not out of it, with nothing lost
	await phone.keyboard.press('Escape');
	await expect(sheet().getByRole('region', { name: /^Page \d of 2$/ })).toBeHidden();
	await expect(sheet()).toBeVisible();
	await expect(sheet().getByLabel('To')).toHaveValue('+49 30 23125 941');
	await expect(documents()).toHaveCount(1);
	await expect(previewPages()).toHaveCount(2);
});

test('a second printout waits behind the first and joins it when asked', async () => {
	lp(path.join(docs, 'note-1.pdf'));
	await expect(sheet().getByText('1 more printout waiting')).toBeVisible({ timeout: 60_000 });
	await sheet().getByRole('button', { name: 'Add its pages to this fax' }).click();
	await expect(documents()).toHaveCount(2);
	await expect(previewPages()).toHaveCount(3, { timeout: 30_000 });
	await expect(sheet().getByText('1 more printout waiting')).toBeHidden();
});

test('the fax goes to the phone system with every page as printed', async () => {
	// #1641: the preview's answers while the cover goes in, for a Send that never says its pages
	const answers: string[] = [];
	const seen = (r: { url(): string; status(): number; request(): { method(): string } }) => {
		if (r.url().includes('/api/')) answers.push(`${new Date().toISOString()} ${r.request().method()} ${r.status()} ${r.url().replace(/^https?:\/\/[^/]+/, '')}`);
	};
	phone.on('response', seen);
	await sheet().getByRole('switch', { name: 'Cover page' }).click();
	await sheet().getByPlaceholder('A note for the recipient').fill('Please sign and send back.');
	try {
		await sheet().getByRole('button', { name: 'Send 4 pages' }).click({ timeout: 30_000 });
	} catch (e) {
		const send = await sheet()
			.getByRole('button', { name: /^Send/ })
			.allInnerTexts()
			.catch((err: Error) => [err.message]);
		const pages = await previewPages()
			.count()
			.catch(() => -1);
		console.log(`#1641 no "Send 4 pages": the Send buttons ${JSON.stringify(send)}, ${pages} preview pages\nanswers:\n${answers.join('\n')}`);
		throw e;
	} finally {
		phone.off('response', seen);
	}
	await expect(sheet()).toBeHidden({ timeout: 60_000 });
	await expect.poll(notes).toContainEqual({ title: 'Fax to +493023125941', body: 'Waiting to be sent.' });
	// The server keeps the fax as it will send it: the cover page, then the printed pages
	const sent = await lastSent();
	expect(sent.remote_number).toBe('+493023125941');
	expect(sent.cover).toBe(true);
	expect(sent.pages).toBe(4);
	const pages = pdfImages(Buffer.from(sent.pdf, 'base64'));
	expect(pages).toHaveLength(4);
	expect(pages.map((p) => p.width)).toEqual([1728, 1728, 1728, 1728]);
	// Pages 2 to 4: the two pages of the letter, then the note's page
	const bars = pages.slice(1).map((p) => barAt(p, 37, 47));
	[30, 60, 30].forEach((want, i) => expect(Math.abs(bars[i]! - want), `page ${i + 2}: ${bars[i]} mm`).toBeLessThanOrEqual(3));
	// The frame 15 mm inside the edges came through on every side
	for (const p of pages.slice(1)) {
		expect(barAt(p, 14, 18)).toBeGreaterThan(160);
		expect(barAt(p, 278, 283)).toBeGreaterThan(160);
	}
});

test('a printout opens the sender with its pages while the web caller shows another tab, and brings the window up from the tray', async () => {
	await phone.getByRole('link', { name: 'Team', exact: true }).first().click();
	await phone.waitForURL(/\/phone\/team$/);
	// To the tray: the window is hidden, as when its close button was clicked
	await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().forEach((w) => w.hide()));
	lp(path.join(docs, 'landscape-1.pdf'));
	await expect(sheet()).toBeVisible({ timeout: 60_000 });
	expect(await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().some((w) => w.isVisible()))).toBe(true);
	await expect(phone).toHaveURL(/\/phone\/fax$/);
	await expect(documents()).toHaveCount(1);
	await sheet().getByLabel('To').fill('+49 30 23125 942');
	await sheet().getByRole('button', { name: 'Send 1 page' }).click({ timeout: 30_000 });
	await expect(sheet()).toBeHidden({ timeout: 60_000 });
	const land = pdfImages(Buffer.from((await lastSent()).pdf, 'base64'))[0]!;
	expect(land.width).toBe(1728);
	// Upright: the frame runs most of the fax page's height; a page left on its side would be shrunk to the width (about 150 mm)
	expect(frameHeightMm(land)).toBeGreaterThan(170);
	expect(barAt(land, 0, 300)).toBeGreaterThan(170);
});

test('a US Letter page arrives whole, upright and within the fax line', async () => {
	lp(path.join(docs, 'us-letter-1.pdf'), 'Letter');
	await expect(sheet()).toBeVisible({ timeout: 60_000 });
	await sheet().getByLabel('To').fill('+49 30 23125 943');
	await sheet().getByRole('button', { name: 'Send 1 page' }).click({ timeout: 30_000 });
	await expect(sheet()).toBeHidden({ timeout: 60_000 });
	const sent = await lastSent();
	expect(sent.remote_number).toBe('+493023125943');
	const letter = pdfImages(Buffer.from(sent.pdf, 'base64'))[0]!;
	expect(letter.width).toBe(1728);
	// The whole frame came through: 30 mm less than Letter's 11 inches high, and nearly the fax line's width
	expect(Math.abs(frameHeightMm(letter) - (279.4 - 30))).toBeLessThanOrEqual(6);
	expect(barAt(letter, 0, 300)).toBeGreaterThan(180);
});

test('a printout made while Ben is signed out waits, and is offered at his sign-in with how many and since when', async () => {
	await phone.evaluate(async () => {
		const st = (await (await fetch('/api/auth/state')).json()) as { data: { csrf_token: string } };
		await fetch('/api/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': st.data.csrf_token } });
	});
	// Signed out, the page goes to the sign-in page itself: a reload on top of that navigation is aborted
	await phone.reload().catch(() => undefined);
	await phone.waitForURL(/\/login/);
	// The branch office keeps the printer: the printout reaches the printer program and waits there
	const waitingNotes = async () => (await notes()).filter((n) => n.title === '1 printout waiting').length;
	const before = await waitingNotes();
	lp(path.join(docs, 'note-1.pdf'));
	await expect.poll(jobs, { timeout: 60_000 }).toBe('');
	// No page listens (the sign-in page): said outside the page
	await expect.poll(waitingNotes, { timeout: 30_000 }).toBe(before + 1);
	await phone.waitForTimeout(3000);
	const said = phone.getByText(/^1 printout waiting since \d/).first().waitFor({ timeout: 60_000 });
	await signIn();
	await said;
	await phone.waitForTimeout(2000);
	await expect(sheet()).toBeHidden();
	await phone.getByRole('link', { name: 'Fax', exact: true }).first().click();
	await expect(phone.getByText(/^1 printout waiting since \d/).first()).toBeVisible();
	if (process.env.FAX_SHOTS_DIR) {
		await expect(phone.getByText(/^1 printout waiting since \d/)).toHaveCount(1);
		for (const colorScheme of ['light', 'dark'] as const) {
			await phone.emulateMedia({ colorScheme });
			// The colours change with a short transition
			await phone.waitForTimeout(600);
			await phone.screenshot({ path: path.join(process.env.FAX_SHOTS_DIR, `waiting-${colorScheme}.png`) });
		}
		await phone.emulateMedia({ colorScheme: null });
	}
	// A script on the page cannot take it: taking needs a click (#1550). Playwright's evaluate counts as
	// one, so the page's script asks only once that activation ran out (Chromium keeps it 5 seconds).
	expect(
		await phone.evaluate(async () => {
			await new Promise((r) => setTimeout(r, 6000));
			const activation = navigator.userActivation.isActive;
			const taken = await (
				window as unknown as { neopbxDesktop: { takeFaxPrintout(): Promise<unknown> } }
			).neopbxDesktop.takeFaxPrintout();
			return { activation, taken };
		})
	).toEqual({ activation: false, taken: null });
	await expect(phone.getByText(/^1 printout waiting since \d/).first()).toBeVisible();
	// Closing the sender without Send loses nothing: the printout is offered again (#1549)
	await phone.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(documents()).toHaveCount(1);
	await sheet().getByRole('button', { name: 'Close', exact: true }).click();
	await expect(sheet()).toBeHidden();
	await expect(phone.getByText(/^1 printout waiting since \d/).first()).toBeVisible();
	await phone.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(documents()).toHaveCount(1);
	await sheet().getByLabel('To').fill('+49 30 23125 944');
	await sheet().getByRole('button', { name: 'Send 1 page' }).click({ timeout: 30_000 });
	await expect(sheet()).toBeHidden({ timeout: 60_000 });
	const sent = await lastSent();
	expect(sent.remote_number).toBe('+493023125944');
	expect(sent.pages).toBe(1);
	await expect.poll(notes).toContainEqual({ title: 'Fax to +493023125944', body: 'Waiting to be sent.' });
});

test('the end of the computer session quits the app at once without asking, also with a page that holds its unload; a printout it took is said lost at the next start, one still queued is offered', async () => {
	// A question would hold the quit for good: the person never answers
	await app.evaluate(({ dialog }) => {
		dialog.showMessageBox = () => new Promise(() => undefined);
	});
	lp(path.join(docs, 'note-1.pdf'));
	await expect(sheet()).toBeVisible({ timeout: 60_000 });
	await expect(documents()).toHaveCount(1);
	const pid = app.process().pid!;
	const program = () => {
		try {
			return execFileSync('pgrep', ['-P', String(pid), '-f', 'neopbx-fax-printer'], { encoding: 'utf8' }).trim();
		} catch {
			return '';
		}
	};
	const programPid = Number(program().split('\n')[0]);
	expect(programPid).toBeGreaterThan(0);
	const gone = (p: number) => {
		try {
			process.kill(p, 0);
			return false;
		} catch {
			return true;
		}
	};
	// A page that holds its unload, as the console's call flow editor does with unsaved changes: once a person
	// worked on it (a key), Chromium asks the app before leaving it
	await phone.evaluate(() =>
		addEventListener('beforeunload', (e) => {
			e.preventDefault();
			e.returnValue = '';
		})
	);
	await phone.keyboard.press('Shift');
	// What logind sends every process of the session at sign-out and shutdown, here to the app first
	const log = path.join(profile, 'logs', 'desktop.log');
	process.kill(pid, 'SIGTERM');
	process.kill(pid, 'SIGHUP');
	await expect.poll(() => gone(pid), { timeout: 15_000 }).toBe(true);
	// Without the app the printer program takes nothing more and ends
	await expect.poll(() => gone(programPid), { timeout: 15_000 }).toBe(true);
	expect(fs.readFileSync(log, 'utf8')).toContain('session.ending source=SIGTERM');
	// The page did not hold the quit: the app did not have to end itself after it
	expect(fs.readFileSync(log, 'utf8')).not.toContain('session.quit_held');
	// Printed while NeoPBX is closed: the print system keeps it
	lp(path.join(docs, 'letter-2.pdf'));
	await new Promise((r) => setTimeout(r, 3000));
	expect(jobs()).not.toBe('');
	// What of the ended app still runs when it starts again (#1931)
	let left = '';
	try {
		left = execFileSync('pgrep', ['-af', profile], { encoding: 'utf8' }).trim();
	} catch {
		left = 'nothing';
	}
	await launch();
	await expect.poll(notes, { timeout: 60_000 }).toContainEqual({ title: 'NeoPBX Fax', body: 'A printout was lost when NeoPBX closed. Print it again.' });
	const restarted = fs.readFileSync(log, 'utf8').split('app.ready').at(-1)!;
	if (restarted.includes('system.load_stuck'))
		console.log(`#1931 a page did not arrive and was loaded again; of the ended app still ran:\n${left}\nlog:\n${restarted}`);
	await expect.poll(jobs, { timeout: 60_000 }).toBe('');
	await expect(phone.getByText(/^1 printout waiting since \d/).first().or(sheet()).first()).toBeVisible({ timeout: 60_000 });
});

test('signing out of every phone system takes the printer out of CUPS', async () => {
	fake.state.signedIn = false;
	await phone.evaluate(async () => {
		const st = (await (await fetch('/api/auth/state')).json()) as { data: { csrf_token: string } };
		await fetch('/api/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': st.data.csrf_token } });
	});
	const { queue } = ours();
	// The web caller may go to its sign-in page by itself and abort the reload
	await phone.reload().catch(() => undefined);
	await phone.waitForURL(/\/login/);
	await expect.poll(() => lpstat().includes(`device for ${queue}:`), { timeout: 60_000 }).toBe(false);
});
