/**
 * Real meetings through the SFU: browsers with fake cameras and with
 * microphones that each play their own tone join one meeting on a server
 * that runs with NEOPBX_MEETINGS on next to a LiveKit. Each browser must
 * get the others' video frames and hear each one's tone on that
 * participant's own audio track, by frequency. A guest waits in the lobby
 * until the organiser admits them; the chat and a raised hand reach the
 * others; an organiser asks for a camera and shows somebody large; a shared
 * screen arrives; the quality chosen changes the picture; the self test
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
