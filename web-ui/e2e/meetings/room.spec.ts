/**
 * Real meetings through the SFU: browsers with fake cameras and with
 * microphones that each play their own tone join one meeting on a server
 * that runs with NEOPBX_MEETINGS on next to a LiveKit. Each browser must
 * get the others' video frames and hear each one's tone on that
 * participant's own audio track, by frequency. A guest waits in the lobby
 * until the organiser admits them; the chat and a raised hand reach the
 * others; an organiser asks for a camera and shows somebody large; a shared
 * screen arrives; the quality chosen changes the picture; a camera with the
 * blur on is sent blurred or not at all; the self test
 * before joining measures the way there and back; a removed guest is
 * dropped; a second meeting does not see the first one's people; whoever
 * knocks at a personal room shows in the console and the web caller.
 *
 *   E2E_MEET=1 NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test meetings/room
 */
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { chromium, request, type Browser, type Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';

test.skip(process.env.E2E_MEET !== '1', 'needs a server with meetings on and its SFU (E2E_MEET=1)');
test.describe.configure({ mode: 'serial', timeout: 300_000 });

const BASE = process.env.NEOPBX_URL ?? 'http://localhost:3376';
const TONES = { anna: 700, kai: 1300, lea: 2100 } as const;
const ALL = Object.values(TONES);

/** A sine tone as 48 kHz 16-bit mono WAV, which Chromium's fake microphone loops */
function toneFile(hz: number): string {
	const rate = 48000;
	const n = rate * 10;
	const buf = Buffer.alloc(44 + 2 * n);
	buf.write('RIFF', 0);
	buf.writeUInt32LE(36 + 2 * n, 4);
	buf.write('WAVEfmt ', 8);
	buf.writeUInt32LE(16, 16);
	buf.writeUInt16LE(1, 20);
	buf.writeUInt16LE(1, 22);
	buf.writeUInt32LE(rate, 24);
	buf.writeUInt32LE(rate * 2, 28);
	buf.writeUInt16LE(2, 32);
	buf.writeUInt16LE(16, 34);
	buf.write('data', 36);
	buf.writeUInt32LE(2 * n, 40);
	for (let i = 0; i < n; i++)
		buf.writeInt16LE(Math.round(0.3 * 32767 * Math.sin((2 * Math.PI * hz * i) / rate)), 44 + 2 * i);
	const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-meet-')), `tone-${hz}.wav`);
	fs.writeFileSync(file, buf);
	return file;
}

const browsers: Browser[] = [];

async function person(hz: number, storageState?: string): Promise<Page> {
	const b = await chromium.launch({
		args: [
			'--use-fake-ui-for-media-stream',
			'--use-fake-device-for-media-stream',
			`--use-file-for-fake-audio-capture=${toneFile(hz)}`,
			'--autoplay-policy=no-user-gesture-required'
		]
	});
	browsers.push(b);
	// Playwright gives new contexts the test's sign-in; a guest has none
	const ctx = await b.newContext({
		baseURL: BASE,
		permissions: ['camera', 'microphone'],
		storageState: storageState ?? { cookies: [], origins: [] }
	});
	// The test build sends the microphone without noise suppression, which
	// would wear a steady tone down
	await ctx.addInitScript(() => {
		(window as unknown as { neopbxRawAudio: boolean }).neopbxRawAudio = true;
	});
	const page = await ctx.newPage();
	page.on('console', (m) => {
		if (m.type() === 'error') console.warn(`[${hz}] ${m.text()}`);
	});
	return page;
}

test.afterEach(async ({ page: _page }, info) => {
	if (info.status === info.expectedStatus) return;
	for (const [name, p] of Object.entries({ anna, kai, lea })) {
		if (p && !p.isClosed())
			await info
				.attach(name, { body: await p.screenshot(), contentType: 'image/png' })
				.catch(() => undefined);
	}
});

test.afterAll(async () => {
	for (const b of browsers) await b.close().catch(() => undefined);
});

async function joinAs(page: Page, link: string, name: string): Promise<void> {
	await page.goto(`/meet/${link}`);
	const field = page.getByLabel('Your name');
	await expect(field).toBeVisible({ timeout: 30_000 });
	await field.fill(name);
	await page.getByRole('button', { name: 'Join' }).click();
}

async function live(page: Page): Promise<void> {
	await expect(page.getByRole('toolbar', { name: 'Meeting controls' })).toBeVisible({ timeout: 60_000 });
}

/** The SFU identities this page sees, besides its own */
function others(page: Page): Promise<{ identity: string; name: string }[]> {
	return page.evaluate(() => {
		const s = (
			window as unknown as { neopbxMeeting: { peers: { identity: string; name: string; local: boolean }[] } }
		).neopbxMeeting;
		return s.peers.filter((p) => !p.local).map((p) => ({ identity: p.identity, name: p.name }));
	});
}

/**
 * Listens to one remote participant's microphone track for a second and
 * answers the share of each tone in its power (Goertzel), and the level.
 */
function hears(page: Page, identity: string): Promise<{ db: number; share: Record<number, number> }> {
	return page.evaluate(
		async ([id, tones]) => {
			const s = (
				window as unknown as { neopbxMeeting: { track(i: string, s: string): MediaStreamTrack | null } }
			).neopbxMeeting;
			const track = s.track(id as string, 'microphone');
			if (!track) return { db: -200, share: {} };
			const ctx = new AudioContext();
			await ctx.resume();
			const src = ctx.createMediaStreamSource(new MediaStream([track]));
			const proc = ctx.createScriptProcessor(4096, 1, 1);
			const samples: number[] = [];
			await new Promise<void>((resolve) => {
				proc.onaudioprocess = (e) => {
					for (const v of e.inputBuffer.getChannelData(0)) samples.push(v);
					if (samples.length >= ctx.sampleRate) resolve();
				};
				src.connect(proc);
				proc.connect(ctx.destination);
			});
			const rate = ctx.sampleRate;
			const x = samples.slice(-Math.round(rate / 2));
			let sq = 0;
			for (const v of x) sq += v * v;
			const power = (hz: number) => {
				const k = 2 * Math.cos((2 * Math.PI * hz) / rate);
				let s1 = 0;
				let s2 = 0;
				for (const v of x) {
					const s0 = v + k * s1 - s2;
					s2 = s1;
					s1 = s0;
				}
				return s1 * s1 + s2 * s2 - k * s1 * s2;
			};
			const share: Record<number, number> = {};
			for (const hz of tones as number[]) share[hz] = sq > 0 ? (2 * power(hz)) / (x.length * sq) : 0;
			void ctx.close();
			return { db: sq > 0 ? 10 * Math.log10((sq / x.length) * 2) : -200, share };
		},
		[identity, ALL] as const
	);
}

/** Waits until a page hears a participant's tone and none of the others on that track */
async function expectHears(page: Page, name: string, hz: number): Promise<void> {
	await expect
		.poll(
			async () => {
				const peer = (await others(page)).find((p) => p.name === name);
				if (!peer) return 'not in the room';
				const h = await hears(page, peer.identity);
				const best = Number(Object.entries(h.share).sort((a, b) => b[1] - a[1])[0]?.[0] ?? 0);
				return h.db > -50 && best === hz && (h.share[hz] ?? 0) > 0.5
					? 'ok'
					: `level ${h.db.toFixed(1)} dB, shares ${JSON.stringify(h.share)}`;
			},
			{ timeout: 60_000, intervals: [1000] }
		)
		.toBe('ok');
}

/** Waits until a page shows moving video of a participant */
async function expectVideo(page: Page, name: string): Promise<void> {
	const tile = page.locator('figure.tile', { has: page.getByText(name, { exact: true }) }).locator('video');
	await expect(tile).toHaveCount(1, { timeout: 60_000 });
	await expect
		.poll(
			async () =>
				tile.evaluate(async (v: HTMLVideoElement) => {
					const t0 = v.currentTime;
					await new Promise((r) => setTimeout(r, 700));
					return v.videoWidth > 0 && v.currentTime > t0;
				}),
			{ timeout: 60_000, intervals: [1000] }
		)
		.toBe(true);
}

async function meeting(lobby: boolean): Promise<string> {
	// The API alone, so no browser more competes for the runner's CPU
	const api = await request.newContext({ baseURL: BASE, storageState: 'e2e/.auth/owner.json' });
	const state = await (await api.get('/api/auth/state')).json();
	const res = await api.post('/api/meetings', {
		data: { title: lobby ? 'Room test' : 'Second room', lobby },
		headers: { 'X-CSRF-Token': state.data.csrf_token }
	});
	expect(res.status()).toBe(201);
	const link = (await res.json()).data.link as string;
	await api.dispose();
	return link;
}

let link = '';
let anna: Page;
let kai: Page;
let lea: Page;

test('two browsers: the guest waits in the lobby, then both see and hear each other', async () => {
	link = await meeting(true);
	anna = await person(TONES.anna, 'e2e/.auth/owner.json');
	await joinAs(anna, link, 'Anna Organiser');
	await live(anna);
	kai = await person(TONES.kai);
	await joinAs(kai, link, 'Kai Guest');
	await expect(kai.getByText('You are in the lobby. An organiser will let you in.')).toBeVisible({
		timeout: 30_000
	});
	await anna.getByRole('button', { name: /People, 1 waiting/ }).click({ timeout: 30_000 });
	await anna.locator('li.lobby-row', { hasText: 'Kai Guest' }).getByRole('button', { name: 'Admit' }).click();
	await live(kai);
	// The meeting itself, with the people panel open
	await expectNoAxeViolations(anna);
	await expectVideo(anna, 'Kai Guest');
	await expectVideo(kai, 'Anna Organiser');
	await expectHears(anna, 'Kai Guest', TONES.kai);
	await expectHears(kai, 'Anna Organiser', TONES.anna);
});

test('the chat and a raised hand reach the others', async () => {
	await kai.getByRole('button', { name: 'Chat' }).click();
	await kai.getByLabel('Message').fill('Hello from the lobby side');
	await kai.getByRole('button', { name: 'Send' }).click();
	await expect(anna.getByRole('button', { name: /Chat, 1 new/ })).toBeVisible({ timeout: 30_000 });
	await anna.getByRole('button', { name: /Chat, 1 new/ }).click();
	await expect(anna.getByText('Hello from the lobby side')).toBeVisible();
	await kai.getByRole('button', { name: 'Raise hand' }).click();
	await expect(anna.locator('figure.tile', { hasText: 'Kai Guest' }).getByText('Hand raised')).toBeAttached({
		timeout: 30_000
	});
});

test('three browsers: everybody hears each of the others on their own track', async () => {
	lea = await person(TONES.lea);
	await joinAs(lea, link, 'Lea Guest');
	await anna
		.getByRole('button', { name: /People/ })
		.first()
		.click();
	await anna
		.locator('li.lobby-row', { hasText: 'Lea Guest' })
		.getByRole('button', { name: 'Admit' })
		.click({ timeout: 30_000 });
	await live(lea);
	await expectVideo(lea, 'Anna Organiser');
	await expectVideo(lea, 'Kai Guest');
	await expectHears(lea, 'Anna Organiser', TONES.anna);
	await expectHears(lea, 'Kai Guest', TONES.kai);
	await expectHears(anna, 'Lea Guest', TONES.lea);
	await expectHears(kai, 'Lea Guest', TONES.lea);
});

/** The size of the picture a page gets of somebody */
function pictureOf(page: Page, name: string): Promise<{ width: number; height: number }> {
	return page.locator('figure.tile', { hasText: name }).evaluate((tile) => {
		const v = tile.querySelector('video');
		return { width: v?.videoWidth ?? 0, height: v?.videoHeight ?? 0 };
	});
}

test('a file sent in the chat reaches the others', async () => {
	await kai.locator('.chat-picker').setInputFiles({
		name: 'agenda.txt',
		mimeType: 'text/plain',
		buffer: Buffer.from('1. Welcome')
	});
	if (!(await anna.locator('.talk').isVisible()))
		await anna.getByRole('button', { name: /^Chat/ }).first().click();
	const file = anna.getByRole('button', { name: /agenda\.txt/ });
	await expect(file).toBeVisible({ timeout: 30_000 });
	const [saved] = await Promise.all([anna.waitForEvent('download'), file.click()]);
	expect(saved.suggestedFilename()).toBe('agenda.txt');
	expect(fs.readFileSync(await saved.path(), 'utf8')).toBe('1. Welcome');
	await kai.locator('.chat-picker').setInputFiles({
		name: 'page.html',
		mimeType: 'text/html',
		buffer: Buffer.from('<script>alert(1)</script>')
	});
	await expect(kai.getByText(/does not take this kind of file/).first()).toBeVisible({ timeout: 30_000 });
});

test('a question is asked for by others and answered', async () => {
	for (const p of [anna, kai, lea])
		if (!(await p.locator('.talk').isVisible()))
			await p.getByRole('button', { name: /^Chat/ }).first().click();
	for (const p of [anna, kai, lea])
		await p
			.locator('.talk-choice')
			.getByRole('button', { name: /^Questions/ })
			.click();
	await kai.getByLabel('Your question').fill('When does it ship?');
	await kai.getByRole('button', { name: 'Ask', exact: true }).click();
	await lea.getByRole('button', { name: 'I want to know too' }).click({ timeout: 30_000 });
	const asked = anna.locator('.question', { hasText: 'When does it ship?' });
	await expect(asked.getByText('Others who want to know: 1')).toBeVisible({ timeout: 30_000 });
	await expectNoAxeViolations(anna);
	await asked.getByRole('button', { name: 'Actions for When does it ship?' }).click();
	await anna.getByRole('menuitem', { name: 'Answer in writing…' }).click();
	await anna.getByLabel('Your answer').fill('In May');
	await asked.getByRole('button', { name: 'Send' }).click();
	for (const p of [kai, lea]) await expect(p.locator('.answer')).toHaveText('In May', { timeout: 30_000 });
});

test('a poll shows its result to everybody once it is closed', async () => {
	for (const p of [anna, kai, lea])
		await p
			.locator('.talk-choice')
			.getByRole('button', { name: /^Polls/ })
			.click();
	await anna.getByRole('button', { name: 'New poll' }).click();
	await anna.locator('.poll-question').fill('Where to next?');
	await anna.getByLabel('Answer 1').fill('Berlin');
	await anna.getByLabel('Answer 2').fill('Oslo');
	await expectNoAxeViolations(anna);
	await anna.getByRole('button', { name: 'Start the poll' }).click();
	for (const [p, choice] of [
		[kai, 'Berlin'],
		[lea, 'Oslo'],
		[anna, 'Oslo']
	] as const) {
		await p.getByRole('radio', { name: choice }).check({ timeout: 30_000 });
		await expect(
			p.getByText('So few people are here that the result can show who chose what.')
		).toBeVisible();
		await p.getByRole('button', { name: 'Vote', exact: true }).click();
		await expect(p.getByText('You voted. The result shows when the poll is closed.')).toBeVisible();
	}
	await expect(anna.getByText('Voted: 3')).toBeVisible({ timeout: 30_000 });
	await expect(anna.locator('.result .count')).toHaveCount(0);
	await anna.getByRole('button', { name: 'Close and show the result' }).click();
	for (const p of [anna, kai, lea])
		await expect(p.locator('.result', { hasText: 'Oslo' })).toContainText('2 (67%)', { timeout: 30_000 });
	await expect(kai.getByText('So few people voted that the result can show who chose what.')).toBeVisible();
	await expectNoAxeViolations(kai);
	// The people list again, for what follows
	await anna
		.getByRole('button', { name: /People/ })
		.first()
		.click();
});

test('an organiser asks for a camera, and only the guest turns it on', async () => {
	await kai.getByRole('button', { name: 'Stop camera' }).click();
	const tile = anna.locator('figure.tile', { hasText: 'Kai Guest' });
	await expect(tile.locator('video')).toHaveCount(0, { timeout: 30_000 });
	const ask = async () => {
		await anna.getByRole('button', { name: 'Actions for Kai Guest' }).click();
		await anna.getByRole('menuitem', { name: 'Ask to turn the camera on' }).click();
	};
	await ask();
	const question = kai.getByText('Anna Organiser asks you to turn your camera on.');
	await expect(question).toBeVisible({ timeout: 30_000 });
	await expect(tile.locator('video')).toHaveCount(0);
	await ask();
	await expect(
		anna.getByText('They were asked a moment ago. Wait a minute before you ask again.').first()
	).toBeVisible();
	await kai.locator('.camera-yes').click();
	await expect(question).toHaveCount(0);
	await expectVideo(anna, 'Kai Guest');
});

test('whom an organiser shows large is large for everybody', async () => {
	await anna.getByRole('button', { name: 'Actions for Lea Guest' }).click();
	await anna.getByRole('menuitem', { name: 'Show large to everybody' }).click();
	for (const p of [anna, kai])
		await expect(p.locator('.featured figure.tile', { hasText: 'Lea Guest' })).toBeVisible({
			timeout: 30_000
		});
	await anna.getByRole('button', { name: 'Actions for Lea Guest' }).click();
	await anna.getByRole('menuitem', { name: 'Stop showing large' }).click();
	await expect(kai.locator('.featured')).toHaveCount(0, { timeout: 30_000 });
});

test('a shared screen reaches the others and comes first', async () => {
	await kai.getByRole('button', { name: 'Share screen' }).click();
	const first = anna.locator('figure.tile').first();
	await expect(first).toContainText('Kai Guest', { timeout: 30_000 });
	await expect(first.getByText('Shares the screen')).toBeAttached();
	await expectVideo(anna, 'Kai Guest');
	await kai.getByRole('button', { name: 'Stop sharing' }).click();
	await expect(anna.getByText('Shares the screen')).toHaveCount(0, { timeout: 30_000 });
	await expectVideo(anna, 'Kai Guest');
});

/** A PDF whose pages say their number */
function pdf(pages: number): Buffer {
	const kids = Array.from({ length: pages }, (_, i) => 4 + 2 * i);
	const parts = [
		'<< /Type /Catalog /Pages 2 0 R >>',
		`<< /Type /Pages /Kids [${kids.map((k) => `${k} 0 R`).join(' ')}] /Count ${pages} >>`,
		'<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
		...kids.flatMap((k, i) => {
			const text = `BT /F1 72 Tf 60 200 Td (Page ${i + 1}) Tj ET`;
			return [
				`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 640 400] /Contents ${k + 1} 0 R /Resources << /Font << /F1 3 0 R >> >> >>`,
				`<< /Length ${text.length} >>\nstream\n${text}\nendstream`
			];
		})
	];
	let out = '%PDF-1.4\n';
	const at = parts.map((body, i) => {
		const from = out.length;
		out += `${i + 1} 0 obj\n${body}\nendobj\n`;
		return `${String(from).padStart(10, '0')} 00000 n \n`;
	});
	const xref = out.length;
	out += `xref\n0 ${parts.length + 1}\n0000000000 65535 f \n${at.join('')}`;
	return Buffer.from(
		`${out}trailer\n<< /Size ${parts.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`
	);
}

/** Draws a straight line over the shared page, from and to as shares of its width and height */
async function drawLine(p: Page, from: [number, number], to: [number, number]) {
	const box = await p.locator('.shared .lines').boundingBox();
	if (!box) throw new Error('nothing to draw on');
	await p.mouse.move(box.x + box.width * from[0], box.y + box.height * from[1]);
	await p.mouse.down();
	await p.mouse.move(box.x + box.width * to[0], box.y + box.height * to[1], { steps: 8 });
	await p.mouse.up();
}

test('on a whiteboard everybody draws, and only who shows it clears it', async () => {
	await kai.getByRole('button', { name: 'More' }).click();
	await kai.getByRole('menuitem', { name: 'Show a whiteboard' }).click();
	for (const p of [anna, kai, lea])
		await expect(p.getByRole('img', { name: 'Whiteboard' })).toBeVisible({ timeout: 30_000 });
	await expectNoAxeViolations(kai);
	await kai.getByRole('radio', { name: 'Red' }).check({ force: true });
	await drawLine(kai, [0.1, 0.2], [0.6, 0.2]);
	await drawLine(lea, [0.2, 0.7], [0.7, 0.7]);
	const lines = (p: Page) => p.locator('.shared .lines path');
	for (const p of [anna, kai, lea]) await expect(lines(p)).toHaveCount(2, { timeout: 30_000 });
	await expect(anna.locator('.shared .lines path[stroke="#c62828"]')).toHaveCount(1);
	// Lea's eraser leaves Kai's line and takes hers
	await expect(lea.getByRole('button', { name: 'Clear', exact: true })).toHaveCount(0);
	await lea.getByRole('button', { name: 'Erase' }).click();
	await drawLine(lea, [0.4, 0.1], [0.4, 0.9]);
	for (const p of [anna, kai, lea]) await expect(lines(p)).toHaveCount(1, { timeout: 30_000 });
	await drawLine(kai, [0.1, 0.5], [0.6, 0.5]);
	await expect(lines(anna)).toHaveCount(2, { timeout: 30_000 });
	await kai.getByRole('button', { name: 'Undo' }).click();
	await expect(lines(anna)).toHaveCount(1, { timeout: 30_000 });
	const [saved] = await Promise.all([
		anna.waitForEvent('download'),
		anna.getByRole('button', { name: 'Save as a picture' }).click()
	]);
	expect(saved.suggestedFilename()).toBe('Whiteboard.png');
	await kai.getByRole('button', { name: 'Stop showing' }).click();
	await kai.getByRole('dialog').getByRole('button', { name: 'Stop showing' }).click();
	for (const p of [anna, kai, lea]) await expect(p.locator('.shared')).toHaveCount(0, { timeout: 30_000 });
});

test('a document is shown page by page to everybody', async () => {
	await anna.getByRole('button', { name: 'More' }).click();
	const [picker] = await Promise.all([
		anna.waitForEvent('filechooser'),
		anna.getByRole('menuitem', { name: 'Show a document…' }).click()
	]);
	await picker.setFiles({ name: 'plan.pdf', mimeType: 'application/pdf', buffer: pdf(2) });
	const page = (p: Page) =>
		p
			.locator('.shared .page img')
			.evaluate((i: HTMLImageElement) => [i.src, i.naturalWidth, i.naturalHeight]);
	for (const p of [anna, kai, lea]) {
		await expect(p.getByRole('img', { name: 'plan.pdf, Page 1 of 2' })).toBeVisible({ timeout: 60_000 });
		await expect.poll(async () => (await page(p)).slice(1)).toEqual([1920, 1200]);
	}
	const [first] = await page(kai);
	await expect(kai.getByRole('button', { name: 'Next page' })).toHaveCount(0);
	await anna.getByRole('button', { name: 'Next page' }).click();
	await expect(kai.getByRole('img', { name: 'plan.pdf, Page 2 of 2' })).toBeVisible({ timeout: 60_000 });
	await expect.poll(async () => (await page(kai))[0]).not.toBe(first);
	await expectNoAxeViolations(anna);
	// Kai's screen comes later, so it is large; the document is back after it
	await kai.getByRole('button', { name: 'Share screen' }).click();
	await expect(anna.locator('.shared')).toHaveCount(0, { timeout: 30_000 });
	await kai.getByRole('button', { name: 'Stop sharing' }).click();
	await expect(anna.locator('.shared')).toHaveCount(1, { timeout: 30_000 });
	await anna.getByRole('button', { name: 'Stop showing' }).click();
	await expect(kai.locator('.shared')).toHaveCount(0, { timeout: 30_000 });
});

test('the quality chosen changes the picture, and the figures show it', async () => {
	await kai.getByRole('button', { name: 'More' }).click();
	await kai.getByRole('menuitem', { name: 'Audio and video…' }).click();
	const settings = kai.getByRole('dialog', { name: 'Audio and video' });
	await expectNoAxeViolations(kai);
	await settings.getByLabel('Picture quality').selectOption('save');
	await settings.locator('.modal-footer').getByRole('button', { name: 'Close' }).click();
	await expect
		.poll(async () => (await pictureOf(anna, 'Kai Guest')).height, { timeout: 60_000 })
		.toBeLessThanOrEqual(360);
	await expectVideo(anna, 'Kai Guest');
	await kai.getByRole('button', { name: 'More' }).click();
	await kai.getByRole('menuitem', { name: 'Connection quality…' }).click();
	const stats = kai.getByRole('dialog', { name: 'Connection quality' });
	await expect(stats.getByText(/640 × 360/).first()).toBeVisible({ timeout: 30_000 });
	await expect(stats.getByText(/^(Good|Fair|Poor)$/)).toBeVisible();
	await expectNoAxeViolations(kai);
	await kai.keyboard.press('Escape');
});

test('the organiser removes a guest, who is dropped and told why', async () => {
	const row = anna.locator('li', { hasText: 'Lea Guest' });
	await row.getByRole('button', { name: 'Actions for Lea Guest' }).click();
	await anna.getByRole('menuitem', { name: 'Remove…' }).click();
	await anna
		.getByRole('dialog', { name: 'Remove Lea Guest?' })
		.getByRole('button', { name: 'Remove' })
		.click();
	await expect(lea.getByText('An organiser removed you from the meeting.')).toBeVisible({ timeout: 30_000 });
	await expect
		.poll(async () => (await others(anna)).map((p) => p.name).sort(), { timeout: 30_000 })
		.toEqual(['Kai Guest']);
});

test('a second meeting does not see the first one', async () => {
	const other = await meeting(false);
	const ben = await person(TONES.lea);
	await joinAs(ben, other, 'Ben Elsewhere');
	await live(ben);
	await expect.poll(() => others(ben), { timeout: 10_000 }).toEqual([]);
	expect((await others(anna)).map((p) => p.name)).not.toContain('Ben Elsewhere');
});

test('the tiles fill the page, with one person as with nine', async () => {
	const page = await person(TONES.lea);
	await joinAs(page, await meeting(false), 'Lea Alone');
	await live(page);
	/** Puts n people into the room as this page sees it; speaking says who does */
	const people = (n: number, speaking = -1) =>
		page.evaluate(
			([n, speaking]) => {
				const s = (window as unknown as { neopbxMeeting: Record<string, unknown> })
					.neopbxMeeting as unknown as {
					room: { peers(): { identity: string; name: string; local: boolean; speaking: boolean }[] };
					syncPeers(): void;
				};
				const me = { ...s.room.peers().find((p) => p.local), speaking: false };
				const list = Array.from({ length: n }, (_, i) =>
					i
						? {
								...me,
								identity: `p${i}`,
								participantId: '',
								name: `Guest ${i}`,
								local: false,
								speaking: i === speaking
							}
						: me
				);
				s.room.peers = () => list as never;
				s.syncPeers();
			},
			[n, speaking] as const
		);
	const boxes = () =>
		page.evaluate(() => {
			const of = (e: Element) => {
				const { x, y, width, height } = e.getBoundingClientRect();
				return { x, y, width, height };
			};
			return {
				stage: of(document.querySelector('.grid') ?? document.body),
				tiles: [...document.querySelectorAll('.grid figure.tile')].map(of)
			};
		});
	const check = async (n: number) => {
		await people(n);
		await expect.poll(async () => (await boxes()).tiles.length).toBe(n);
		// The page measures the room after it drew
		await expect
			.poll(async () => {
				const { stage, tiles } = await boxes();
				const [one] = tiles;
				if (!one) return 'no tile';
				for (const t of tiles) {
					if (Math.abs(t.width - one.width) > 1 || Math.abs(t.width / t.height - 16 / 9) > 0.02)
						return `sizes ${JSON.stringify(tiles)}`;
					if (
						t.x < stage.x - 1 ||
						t.y < stage.y - 1 ||
						t.x + t.width > stage.x + stage.width + 1 ||
						t.y + t.height > stage.y + stage.height + 1
					)
						return `outside ${JSON.stringify({ stage, t })}`;
				}
				// 16 to 9 does not fill every shape, but the rows reach from side to side or from top to bottom
				const wide = Math.max(...tiles.map((t) => t.x + t.width)) - Math.min(...tiles.map((t) => t.x));
				const high = Math.max(...tiles.map((t) => t.y + t.height)) - Math.min(...tiles.map((t) => t.y));
				return wide > stage.width - 12 || high > stage.height - 12
					? 'fills'
					: `${wide} x ${high} of ${stage.width} x ${stage.height}`;
			})
			.toBe('fills');
	};
	for (const n of [1, 2, 3, 5, 9]) await check(n);
	await page.getByRole('button', { name: /^People/ }).click();
	await expect(page.locator('.panel')).toBeVisible();
	for (const n of [3, 9]) await check(n);
	// On a phone whoever speaks stays above the panel
	await page.setViewportSize({ width: 390, height: 844 });
	await people(5, 3);
	const strip = page.locator('.stage figure.tile');
	await expect(strip).toHaveCount(1);
	await expect(strip).toContainText('Guest 3');
	const [tile, panel] = [await strip.boundingBox(), await page.locator('.panel').boundingBox()];
	expect((tile?.y ?? 0) + (tile?.height ?? 0)).toBeLessThanOrEqual(panel?.y ?? 0);
	expect(panel?.height ?? 0).toBeGreaterThan(200);
	await page.getByRole('button', { name: /^People/ }).click();
	for (const n of [1, 2, 3, 5, 9]) await check(n);
});

/** The largest step between two pixels side by side in what this page gets of somebody's camera; 0 without a picture */
function sharpness(page: Page, name: string): Promise<number> {
	return page.evaluate(async (who) => {
		const s = (
			window as unknown as {
				neopbxMeeting: {
					peers: { identity: string; name: string }[];
					track(i: string, s: string): MediaStreamTrack | null;
				};
			}
		).neopbxMeeting;
		const track = s.track(s.peers.find((p) => p.name === who)?.identity ?? '', 'camera');
		if (!track) return 0;
		const video = document.createElement('video');
		video.muted = true;
		video.srcObject = new MediaStream([track]);
		await video.play();
		await new Promise((done) => setTimeout(done, 500));
		const c = document.createElement('canvas');
		c.width = video.videoWidth;
		c.height = video.videoHeight;
		const ctx = c.getContext('2d');
		if (!ctx || !c.width) return 0;
		ctx.drawImage(video, 0, 0);
		const { data } = ctx.getImageData(0, 0, c.width, c.height);
		let most = 0;
		for (let i = 4; i < data.length; i += 4)
			if ((i / 4) % c.width) most = Math.max(most, Math.abs((data[i + 1] ?? 0) - (data[i - 3] ?? 0)));
		return most;
	}, name);
}

test('a camera with the blur on is sent blurred or not at all, and nothing leaves the server', async () => {
	const room = await meeting(false);
	const host = await person(TONES.anna, 'e2e/.auth/owner.json');
	await joinAs(host, room, 'Anna Organiser');
	await live(host);

	const page = await person(TONES.lea);
	const outside: string[] = [];
	page.context().on('request', (r) => {
		if (!r.url().startsWith(BASE) && !/^(blob|data):/.test(r.url())) outside.push(r.url());
	});
	let load: 'wait' | 'refuse' | 'go' = 'wait';
	const held: (() => void)[] = [];
	await page.context().route('**/*.wasm', async (route) => {
		if (load === 'wait') await new Promise<void>((go) => held.push(go));
		await (load === 'refuse' ? route.abort() : route.continue());
	});
	await page.goto(`/meet/${room}`);
	await expect(page.locator('.preview video')).toBeVisible({ timeout: 30_000 });
	await page.getByRole('button', { name: 'Audio and video…' }).click();
	const settings = page.getByRole('dialog', { name: 'Audio and video' });
	// Small, as the machines of the tests have no graphics chip
	await settings.getByLabel('Picture quality').selectOption('save');
	await settings.getByRole('checkbox', { name: 'Blur the background' }).click();
	await expectNoAxeViolations(page);
	await settings.locator('.modal-footer').getByRole('button', { name: 'Close' }).click();

	// No picture while it loads, and none when it does not
	await expect(page.locator('.preview')).toContainText('Nobody sees your camera until then.');
	await expect(page.locator('.preview video')).toHaveCount(0);
	load = 'refuse';
	held.splice(0).forEach((go) => go());
	await expect(page.locator('.preview')).toContainText('could not be blurred', { timeout: 30_000 });
	await page.getByLabel('Your name').fill('Lea Guest');
	await page.getByRole('button', { name: 'Join' }).click();
	await live(page);
	await expect(page.getByText('could not be blurred')).toBeVisible({ timeout: 30_000 });
	await expect.poll(async () => (await others(host)).map((p) => p.name)).toContain('Lea Guest');
	expect(await sharpness(host, 'Lea Guest')).toBe(0);

	load = 'go';
	await page.getByRole('button', { name: 'Start camera' }).click();
	await expectVideo(host, 'Lea Guest');
	const blurred = await sharpness(host, 'Lea Guest');
	await page.getByRole('button', { name: 'More' }).click();
	await page.getByRole('menuitem', { name: 'Audio and video…' }).click();
	await settings.getByRole('checkbox', { name: 'Blur the background' }).click();
	await settings.locator('.modal-footer').getByRole('button', { name: 'Close' }).click();
	// The fake camera's picture has hard edges
	await expect
		.poll(() => sharpness(host, 'Lea Guest'), { timeout: 60_000 })
		.toBeGreaterThan(Math.max(40, blurred * 2));
	expect(blurred).toBeGreaterThan(0);
	expect(outside).toEqual([]);
});

test('the self test before joining measures the way to the server and back', async () => {
	const page = await person(TONES.lea);
	await page.goto(`/meet/${await meeting(true)}`);
	await page.getByRole('button', { name: 'Test the connection' }).click({ timeout: 30_000 });
	const result = page.locator('.test-result');
	await expect(result).toBeVisible({ timeout: 60_000 });
	// The figures come only with a connection that is not good, as on a busy machine
	const figures = (await result.getAttribute('data-rating')) === 'good' ? 0 : 1;
	await expect(page.getByText(/^Microphone: .*bit\/s/)).toHaveCount(figures);
	await expect(page.getByText(/^Camera: .*bit\/s, .* × /)).toHaveCount(figures);
	await expectNoAxeViolations(page);
});

test.describe('the web caller without a phone system', () => {
	test.use({ allowProblems: /WebSocket connection to .*\/ws\/sip.*Unexpected response code: 503/ });

	test('whoever knocks at a personal room shows in the console and the web caller until they are let in', async ({
		page
	}) => {
		const api = await request.newContext({ baseURL: BASE, storageState: 'e2e/.auth/owner.json' });
		const state = await (await api.get('/api/auth/state')).json();
		const room = (
			await (
				await api.post('/api/meetings/personal', { headers: { 'X-CSRF-Token': state.data.csrf_token } })
			).json()
		).data as { link: string; passcode: string | null };
		await api.dispose();
		await page.goto('/admin/people');
		const notice = page.getByRole('region', { name: 'People waiting for your meetings' });
		const guest = await person(TONES.kai);
		await guest.goto(`/meet/${room.link}`);
		await guest.getByLabel('Your name').fill('Mira Knocks');
		if (room.passcode) await guest.getByLabel('Passcode').fill(room.passcode);
		await guest.getByRole('button', { name: 'Join' }).click();
		await expect(notice.getByText('Mira Knocks')).toBeVisible({ timeout: 30_000 });
		await expectNoAxeViolations(page);
		await page.goto('/phone');
		await expect(notice.getByText('Mira Knocks')).toBeVisible({ timeout: 30_000 });
		await notice.getByRole('button', { name: 'Admit' }).click();
		await expect(notice).toHaveCount(0, { timeout: 30_000 });
		await live(guest);
	});
});
