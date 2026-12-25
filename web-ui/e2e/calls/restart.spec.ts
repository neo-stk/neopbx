import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	browserHearsSilence,
	expectCallState,
	keeper,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	phoneDo,
	recordStates,
	registration,
	restartServer,
	seenStates,
	serveAdasProfile,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * What the person does in a call while the server restarts for an update
 * (#2356): the web caller's socket closes with 4012, the SIP keeper holds
 * its connection to Asterisk, and the browser's actions wait for the new
 * socket instead of being lost, as in the apps (#2350).
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

/** The browser calls Ben (202) and both hear each other. */
async function callBen(page: Page) {
	const ben = phone('b1');
	const benTone = await ben.tone();
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await ben.waitCall();
	await far.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	return { id, far, benTone };
}

/**
 * Starts a restart with the seconds down and waits until the page has seen
 * its socket go. `back` settles once the new console serves: it is wrapped,
 * since an async function would wait for a promise it returns.
 */
async function restartStarted(page: Page, seconds: number): Promise<{ back: Promise<number> }> {
	const back = restartServer(seconds);
	await expect(registration(page)).toHaveAttribute('data-state', 'reconnecting');
	return { back };
}

test('a hold made while the server restarts goes out once it is back', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	const before = await keeper();
	const { back } = await restartStarted(page, 6);
	// What the app's Hold calls
	await phoneDo(page, 'hold', id);
	expect(await back, 'the keeper held the browser').toBe(1);
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await browserHearsSilence(page, id);
	// The call stays as it is: no recovery, and the keeper kept its connection to Asterisk
	await recordStates(page, id);
	await page.waitForTimeout(12_000);
	// Only the state it had: nothing changes after the restart
	expect(await seenStates(page)).toEqual(['held']);
	expect((await keeper()).ended).toBe(before.ended);
	await phoneDo(page, 'resume', id);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a resume made while the server restarts goes out once it is back, and the call goes on', async ({
	page
}) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	await page.getByTestId('hold').click();
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	const { back } = await restartStarted(page, 6);
	await phoneDo(page, 'resume', id);
	await back;
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a call that rang through a server restart can be answered', async ({ page }) => {
	await openWebCaller(page);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'ringing_in');
	await out.do('wait-ringing');
	await (
		await restartStarted(page, 3)
	).back;
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'ringing_in');
	await page.getByTestId('answer').click();
	await out.do('wait-answered');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await out.do('hears-only', { hz: BROWSER_TONE });
	await page.getByTestId('hangup').click();
	await out.do('wait-ended');
});

test('a hang-up made while the server restarts reaches the far end once the server is back', async ({
	page
}) => {
	await openWebCaller(page);
	const { id, far } = await callBen(page);
	const { back } = await restartStarted(page, 6);
	// What Hang up calls: the test page's buttons wait while its console reconnects
	await phoneDo(page, 'hangup', id);
	await expectCallState(page, id, 'ended');
	await back;
	const at = Date.now();
	await far.do('wait-ended');
	expect(Date.now() - at, 'the far end hears the hang-up soon after the server is back').toBeLessThan(8000);
});

test('a call ringing out through a server restart is answered, and both hear each other', async ({
	page
}) => {
	await openWebCaller(page);
	const ben = phone('b1');
	const benTone = await ben.tone();
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await ben.waitCall();
	await expectCallState(page, id, 'ringing_out');
	await (
		await restartStarted(page, 4)
	).back;
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'ringing_out');
	await far.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a call ringing out that is cancelled while the server restarts stops ringing once it is back', async ({
	page
}) => {
	await openWebCaller(page);
	const ben = phone('b1');
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await ben.waitCall();
	await expectCallState(page, id, 'ringing_out');
	const { back } = await restartStarted(page, 6);
	await phoneDo(page, 'hangup', id);
	await expectCallState(page, id, 'ended');
	await back;
	const at = Date.now();
	await far.do('wait-ended');
	expect(Date.now() - at, 'the callee stops ringing soon after the server is back').toBeLessThan(8000);
});

test('a hang-up while the server is down longer than the keeper waits is told, and still reaches the far end', async ({
	page
}) => {
	test.setTimeout(150_000);
	await openWebCaller(page);
	const { id, far } = await callBen(page);
	const { back } = await restartStarted(page, 31);
	await phoneDo(page, 'hangup', id);
	const hungUpAt = Date.now();
	await expectCallState(page, id, 'ended');
	await expect(registration(page)).toHaveAttribute('data-hangups-waiting', '1');
	// Nothing is said while the keeper may still hold the connection
	await page.waitForTimeout(20_000);
	await expect(page.getByTestId('notice')).toHaveCount(0);
	await expect(page.getByTestId('notice')).toHaveAttribute('data-code', 'hangup_not_sent', {
		timeout: 20_000
	});
	await back;
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 30_000 });
	await expect(registration(page)).toHaveAttribute('data-hangups-waiting', '0');
	await expect(page.getByTestId('notice')).toHaveAttribute('data-code', 'hangup_sent');
	await far.do('wait-ended');
	// Asterisk ends a browser call without audio after 45 s by itself: the BYE came before. After
	// so many failed tries Chromium holds the next socket back for up to 5 seconds
	expect(Date.now() - hungUpAt, 'the far end ended through the BYE').toBeLessThan(42_000);
});

test('a call ringing out while the server is down longer than the keeper waits ends, and stops ringing once it is back', async ({
	page
}) => {
	test.setTimeout(150_000);
	await openWebCaller(page);
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await phone('b1').waitCall();
	await expectCallState(page, id, 'ringing_out');
	const { back } = await restartStarted(page, 33);
	// It rings on while the keeper may hold the connection, and ends once its 30 seconds are gone
	await page.waitForTimeout(25_000);
	await expectCallState(page, id, 'ringing_out');
	await expectCallState(page, id, 'ended', 10_000);
	const end = await page.evaluate((cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { snapshot: { calls: { id: string; end: string | null }[] } };
		};
		return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === cid)?.end ?? null;
	}, id);
	expect(end).toBe('network');
	await back;
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 30_000 });
	const at = Date.now();
	await far.do('wait-ended');
	expect(Date.now() - at, 'the CANCEL ends the ringing soon after the web caller is back').toBeLessThan(8000);
});

test('a socket the web caller renews itself leaves the connection to the keeper', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	const before = await keeper();
	// What a stall or a network change does: a new socket at once, closing the old one with 4010
	await phoneDo(page, 'recoverConnection');
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'active', 30_000);
	await page.waitForTimeout(12_000);
	expect((await keeper()).ended, 'the keeper ended no connection to Asterisk').toBe(before.ended);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

/** The registration of the page's softphone, for pages without the test page's line. */
function registrationOf(page: Page): Promise<string> {
	return page.evaluate(() => {
		const w = window as unknown as { neopbxWebCaller?: { snapshot: { registration: string } } };
		return w.neopbxWebCaller?.snapshot.registration ?? 'none';
	});
}

test('in the app, Hold and Hang up work while the server restarts', async ({ page }) => {
	const { id, far } = await appCallsBen(page);

	const back = restartServer(8);
	await expect.poll(() => registrationOf(page)).toBe('reconnecting');
	// The buttons work at once: nothing covers the call screen while the server is away
	await page.getByRole('button', { name: 'Hold' }).click({ timeout: 3000 });
	await expectCallState(page, id, 'held', 3000);
	await page.getByRole('button', { name: 'Hang up' }).click({ timeout: 3000 });
	await expectCallState(page, id, 'ended', 3000);
	await back;
	const at = Date.now();
	await far.do('wait-ended');
	expect(Date.now() - at, 'the phone hears the hang-up soon after the server is back').toBeLessThan(8000);
});

/** Opens the app, calls Ben from the pad and waits until he answered. */
async function appCallsBen(page: Page) {
	await serveAdasProfile(page);
	await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone');
	await expect.poll(() => registrationOf(page), { timeout: 30_000 }).toBe('registered');
	const pad = page.getByRole('group', { name: 'Keys' });
	for (const key of '202') await pad.getByRole('button', { name: key, exact: true }).click();
	await page.locator('.np-call-button').click();
	const id = await newestCallId(page);
	const far = await phone('b1').waitCall();
	await far.do('answer');
	await expectCallState(page, id, 'active');
	return { id, far };
}

for (const theme of ['light', 'dark'] as const) {
	test(`the app says a hang-up waits once the server is down past the keeper (screenshot, ${theme})`, async ({
		page
	}) => {
		test.skip(!process.env.CALLS_SHOTS, 'screenshots only with -calls.shots');
		test.setTimeout(150_000);
		await page.emulateMedia({ colorScheme: theme });
		const { far } = await appCallsBen(page);
		const back = restartServer(33);
		await expect.poll(() => registrationOf(page)).toBe('reconnecting');
		await page.getByRole('button', { name: 'Hang up' }).click({ timeout: 3000 });
		// "Call ended" first, then the waiting hang-up once the keeper's 30 seconds are gone
		const notice = page.locator('.np-notice', { hasText: 'may still be connected' });
		await expect(notice).toBeVisible({ timeout: 40_000 });
		// The notice and the call screen's lower part around it
		const box = (await notice.boundingBox())!;
		await page.screenshot({
			path: `${process.env.CALLS_SHOTS}/phone-hangup-waits-${theme}.png`,
			clip: { x: box.x - 40, y: box.y - 260, width: box.width + 80, height: box.height + 290 }
		});
		await back;
		await far.do('wait-ended');
	});
}
