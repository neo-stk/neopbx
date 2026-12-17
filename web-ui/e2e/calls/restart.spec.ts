import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	browserHearsSilence,
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	phoneDo,
	registration,
	restartServer,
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

/** Starts a restart with the seconds down and waits until the page has seen its socket go. */
async function restartStarted(page: Page, seconds: number): Promise<Promise<number>> {
	const back = restartServer(seconds);
	await expect(registration(page)).toHaveAttribute('data-state', 'reconnecting');
	return back;
}

test('a hold made while the server restarts goes out once it is back', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	const back = await restartStarted(page, 6);
	// What the app's Hold calls
	await phoneDo(page, 'hold', id);
	expect(await back, 'the keeper held the browser').toBe(1);
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 20_000 });
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await browserHearsSilence(page, id);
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
	const back = await restartStarted(page, 6);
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
	await await restartStarted(page, 3);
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
	const back = await restartStarted(page, 6);
	await page.getByTestId('hangup').click();
	await expectCallState(page, id, 'ended');
	await back;
	const at = Date.now();
	await far.do('wait-ended');
	expect(Date.now() - at, 'the far end hears the hang-up soon after the server is back').toBeLessThan(8000);
});
