import { chromium, expect, test, type Browser, type Page } from '@playwright/test';
import {
	ADA,
	BROWSER_TONE,
	DANA,
	ERIK,
	browserHearsOnly,
	deviceState,
	expectCallState,
	logConsole,
	newestCallId,
	offerSDP,
	phone,
	phoneDo,
	serveColleague,
	showsPictures,
	signIn,
	waitIdle,
	type Colleague
} from './harness.ts';

/**
 * Video between colleagues (#396), with the browser's fake camera, through
 * NeoPBX's Asterisk and call engine. Ada (201) and Dana (204) are web
 * devices that may carry video; Erik (205) is a web device whose
 * department has video calls between colleagues off, so his endpoint
 * offers audio only; Ben (202) is a desk phone of the phone farm.
 */

test.beforeEach(async () => {
	await waitIdle();
});

test.afterEach(async () => {
	await waitIdle();
});

/** Signs the colleague in on the page and opens the web caller until it is registered. */
async function open(page: Page, who: Colleague): Promise<void> {
	logConsole(page, who.user);
	await signIn(page, who.user, who.password);
	await serveColleague(page, who);
	await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone');
	await expect(page.getByRole('combobox', { name: 'Name or number' })).toBeVisible();
	await expect
		.poll(
			() =>
				page.evaluate(() => {
					const w = window as unknown as { neopbxWebCaller?: { snapshot: { registration: string } } };
					return w.neopbxWebCaller?.snapshot.registration ?? 'none';
				}),
			{ timeout: 30_000, message: `${who.user}'s web caller registers` }
		)
		.toBe('registered');
	await expect
		.poll(() => deviceState(who.device), { timeout: 20_000, message: `${who.user}'s web device is online` })
		.toBe('online');
}

/** A second browser for a colleague: its own context. */
async function colleague(browser: Browser, who: Colleague): Promise<Page> {
	const page = await (await browser.newContext({ baseURL: test.info().project.use.baseURL })).newPage();
	await open(page, who);
	return page;
}

/** Ada dials a number on the pad and presses Call. */
async function dial(page: Page, number: string): Promise<string> {
	await page.getByRole('combobox', { name: 'Name or number' }).fill(number);
	await page.locator('.np-call-button').click();
	return newestCallId(page);
}

/** The colleague answers the ringing call on their page. */
async function answer(page: Page): Promise<string> {
	await expect(page.locator('.np-incoming')).toBeVisible({ timeout: 20_000 });
	await page.getByRole('button', { name: 'Answer' }).click();
	const id = await newestCallId(page);
	await expectCallState(page, id, 'active');
	return id;
}

const camera = (page: Page) => page.getByRole('button', { name: 'Camera' });

/** The running call large: the camera's key is there, not on the bar. */
async function large(page: Page): Promise<void> {
	await page.locator('.np-callbar').getByRole('button', { name: 'Show the call large' }).click();
	await expect(page.locator('.np-call')).toBeVisible();
}

/** What the page plays can be measured in Chromium alone; connection.spec.ts checks Firefox's sound. */
async function hearsOnly(page: Page, id: string, hz: number): Promise<void> {
	if (test.info().project.name !== 'firefox') await browserHearsOnly(page, id, hz);
}

/**
 * The call screen with both pictures in light and dark, on a phone and a
 * desktop, once the far picture moves after each change of layout (with
 * -calls.shots).
 */
async function videoShots(page: Page, name: string): Promise<void> {
	const dir = process.env.CALLS_SHOTS;
	if (!dir) return;
	const size = page.viewportSize();
	for (const theme of ['light', 'dark'] as const) {
		await page.emulateMedia({ colorScheme: theme });
		for (const [width, height] of [
			[390, 844],
			[1440, 900]
		] as const) {
			await page.setViewportSize({ width, height });
			await expect.poll(() => showsPictures(page, 'video.far'), { timeout: 10_000 }).toBe(true);
			await page.screenshot({ path: `${dir}/${name}-${width}-${theme}.png` });
		}
	}
	await page.emulateMedia({ colorScheme: null });
	if (size) await page.setViewportSize(size);
}

test('two colleagues see each other, each camera only by its own click', async ({ page, browser }) => {
	await open(page, ADA);
	const dana = await colleague(browser, DANA);
	const id = await dial(page, '204');
	const danaId = await answer(dana);
	await expectCallState(page, id, 'active');
	await hearsOnly(page, id, BROWSER_TONE);
	await large(page);
	await large(dana);

	// The server marks the call: both get the camera toggle, nobody's camera is on
	await expect(camera(page)).toBeVisible({ timeout: 40_000 });
	await expect(camera(dana)).toBeVisible({ timeout: 40_000 });
	await expect(camera(page)).toHaveAttribute('aria-pressed', 'false');
	await expect(page.locator('video')).toHaveCount(0);
	await expect(dana.locator('video')).toHaveCount(0);

	// Ada's click: Ada sees herself small, Dana sees Ada large; Dana's camera stays off
	await camera(page).click();
	await expect(camera(page)).toHaveAttribute('aria-pressed', 'true');
	await expect(page.locator('video.own')).toBeVisible();
	await expect.poll(() => showsPictures(dana, 'video.far'), { timeout: 20_000 }).toBe(true);
	await expect(dana.locator('video.own')).toHaveCount(0);
	await expect(camera(dana)).toHaveAttribute('aria-pressed', 'false');

	// Dana's click: Ada sees Dana
	await camera(dana).click();
	await expect.poll(() => showsPictures(page, 'video.far'), { timeout: 20_000 }).toBe(true);
	await videoShots(page, 'video-call');
	// On a phone the pictures leave Hang up on the screen
	await page.setViewportSize({ width: 390, height: 844 });
	await expect.poll(() => showsPictures(page, 'video.far'), { timeout: 10_000 }).toBe(true);
	await expect(page.getByRole('button', { name: 'Hang up' })).toBeInViewport({ ratio: 1 });
	await page.setViewportSize({ width: 1280, height: 900 });
	// The pictures keep coming, also after the screen changed its layout
	await page.waitForTimeout(5000);
	await expect.poll(() => showsPictures(page, 'video.far'), { timeout: 10_000 }).toBe(true);
	await expect.poll(() => showsPictures(dana, 'video.far'), { timeout: 10_000 }).toBe(true);

	// Hold turns Ada's camera off; resuming leaves it off until she clicks again
	await page.getByRole('button', { name: 'Hold' }).click();
	await expectCallState(page, id, 'held');
	await page.getByRole('button', { name: 'Resume' }).first().click();
	await expectCallState(page, id, 'active');
	await expect(camera(page)).toHaveAttribute('aria-pressed', 'false');
	await expect(page.locator('video.own')).toHaveCount(0);

	await page.getByRole('button', { name: 'Hang up' }).click();
	await expectCallState(page, id, 'ended');
	await expectCallState(dana, danaId, 'ended');
	await dana.context().close();
});

test('with its camera on, a call to a desk phone stays audio both ways and offers the phone no video', async ({
	page
}) => {
	await open(page, ADA);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const id = await dial(page, '202');
	const incoming = await ben.waitCall();
	expect(await offerSDP(incoming)).not.toContain('m=video');
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	// The camera goes on anyway, as a page could do it by itself
	await phoneDo(page, 'turnOnCamera', id);
	await hearsOnly(page, id, benTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await large(page);
	// No toggle and no pictures: the server does not mark the call
	await expect(camera(page)).toHaveCount(0);
	await expect(page.locator('video')).toHaveCount(0);
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a call with a colleague whose department has video calls off stays audio', async ({
	page,
	browser
}) => {
	await open(page, ADA);
	const erik = await colleague(browser, ERIK);
	const id = await dial(page, '205');
	const erikId = await answer(erik);
	await expectCallState(page, id, 'active');
	await hearsOnly(page, id, BROWSER_TONE);
	// Erik's endpoint offers no video, so his call has no video line that works
	const erikCamera = await erik.evaluate(async (callId) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { turnOnCamera(id: string): Promise<void> } };
		};
		try {
			await w.neopbxWebCaller.phone.turnOnCamera(callId);
			return 'on';
		} catch (err) {
			return (err as { code?: string }).code ?? 'error';
		}
	}, erikId);
	expect(erikCamera).toBe('camera_unavailable');
	await large(page);
	await large(erik);
	await page.waitForTimeout(3000);
	await expect(camera(page)).toHaveCount(0);
	await expect(camera(erik)).toHaveCount(0);
	await expect(page.locator('video')).toHaveCount(0);
	await page.getByRole('button', { name: 'Hang up' }).click();
	await expectCallState(page, id, 'ended');
	await erik.context().close();
});

/** Longer than Asterisk waits for media of a web call (rtp_timeout, 45 seconds), with room to spare. */
const PAST_THE_TIMEOUT = 65_000;

test('a web call without a camera goes on past the audio timeout, talking and on hold, and ends in time once the browser is gone (#3016)', async ({
	page
}) => {
	test.skip(test.info().project.name === 'firefox', 'ends a Chromium of its own');
	test.setTimeout(240_000);
	await open(page, ADA);
	// A browser process of its own for Dana, to be killed
	const process = await chromium.launchServer(test.info().project.use.launchOptions);
	const dana = await colleague(await chromium.connect(process.wsEndpoint()), DANA);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const id = await dial(page, '202');
	const benCall = await ben.waitCall();
	await benCall.do('answer');
	await expectCallState(page, id, 'active');
	const cleo = phone('c1');
	const cleoTone = await cleo.tone();
	const danaId = await dial(dana, '203');
	const cleoCall = await cleo.waitCall();
	await cleoCall.do('answer');
	await expectCallState(dana, danaId, 'active');
	await phoneDo(dana, 'hold', danaId);
	await expectCallState(dana, danaId, 'held');

	await page.waitForTimeout(PAST_THE_TIMEOUT);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await benCall.do('hears-only', { hz: BROWSER_TONE });
	await expectCallState(dana, danaId, 'held');
	await phoneDo(dana, 'resume', danaId);
	await browserHearsOnly(dana, danaId, cleoTone);
	await cleoCall.do('hears-only', { hz: BROWSER_TONE });

	await benCall.do('hangup');
	await expectCallState(page, id, 'ended');

	// Dana's browser is killed soon after the hold: Cleo's call ends as fast as
	// one that was never held, not after the longer time for a hold
	const gone = Date.now();
	await process.kill();
	await expect
		.poll(
			() =>
				cleoCall.do('wait-ended').then(
					() => true,
					() => false
				),
			{ timeout: 75_000 }
		)
		.toBe(true);
	expect(Date.now() - gone).toBeGreaterThan(40_000);
});

test('a video call goes on once the camera is off, and ends when the browser is gone (#3016)', async ({
	page
}) => {
	test.skip(test.info().project.name === 'firefox', 'ends a Chromium of its own');
	test.setTimeout(240_000);
	await open(page, ADA);
	// A browser process of its own for Dana, to be killed
	const process = await chromium.launchServer(test.info().project.use.launchOptions);
	const dana = await colleague(await chromium.connect(process.wsEndpoint()), DANA);
	const id = await dial(page, '204');
	const danaId = await answer(dana);
	await expectCallState(page, id, 'active');
	await large(page);
	await expect(camera(page)).toBeVisible({ timeout: 40_000 });
	await camera(page).click();
	await expect.poll(() => showsPictures(dana, 'video.far'), { timeout: 20_000 }).toBe(true);
	await camera(page).click();
	await expect(camera(page)).toHaveAttribute('aria-pressed', 'false');

	await page.waitForTimeout(PAST_THE_TIMEOUT);
	await expectCallState(page, id, 'active');
	await expectCallState(dana, danaId, 'active');
	await browserHearsOnly(page, id, BROWSER_TONE);
	await browserHearsOnly(dana, danaId, BROWSER_TONE);

	// Dana's browser is killed: no BYE, and nothing on any stream any more. The
	// server takes that for a lost connection, so Asterisk's timeout ends the call.
	const gone = Date.now();
	await process.kill();
	await expectCallState(page, id, 'ended', 75_000);
	expect(Date.now() - gone).toBeGreaterThan(40_000);
});
