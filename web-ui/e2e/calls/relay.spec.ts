import { expect, test } from '@playwright/test';
import {
	blockBrowser,
	BROWSER_TONE,
	browserHearsOnly,
	callQuality,
	expectCallState,
	latestCall,
	logConsole,
	newestCallId,
	openApp,
	openWebCaller,
	phone,
	phoneDo,
	relay,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * The relay run: Chromium is on a network of its own where Asterisk is out
 * of reach, and the only way for its audio is the TURN relay that stands in
 * both networks, with credentials the console makes from the relay's
 * shared secret (GET /api/media/ice-servers).
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await relay('resume');
	await waitIdle();
});

async function callBen(page: import('@playwright/test').Page) {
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

test('only the TURN relay reaches Asterisk: both hear each other through it', async ({ page }) => {
	await openWebCaller(page);
	const { id, far } = await callBen(page);
	await expect
		.poll(async () => (await callQuality(page, id))?.relayed ?? null, { timeout: 10_000 })
		.toBe(true);
	await page.waitForTimeout(3000);
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect
		.poll(
			async () => (await latestCall()).legs.find((l) => l.device_id === '7001')?.quality?.relayed ?? null,
			{
				timeout: 20_000
			}
		)
		.toBe(true);
});

// #3205: the browser gets the relay at an address an admin blocked too, before
// the page opens there.
test('at a blocked address 112 has audio both ways through the TURN relay alone', async ({ page }) => {
	await blockBrowser(true);
	try {
		await openApp(page, '7001');
		const operator = phone('operator');
		const tone = await operator.tone();
		await phoneDo(page, 'call', '112');
		const id = await newestCallId(page);
		const incoming = await operator.waitCall();
		await incoming.do('answer');
		await expectCallState(page, id, 'active');
		await browserHearsOnly(page, id, tone);
		await incoming.do('hears-only', { hz: BROWSER_TONE });
		await expect
			.poll(async () => (await callQuality(page, id))?.relayed ?? null, { timeout: 10_000 })
			.toBe(true);
		await incoming.do('hangup');
		await expectCallState(page, id, 'ended');
	} finally {
		await blockBrowser(false);
	}
});

test('the relay stops passing audio for eight seconds: the call notices, restarts ICE and both hear each other again', async ({
	page
}) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	await relay('pause');
	// ICE drops or the selected pair sees no STUN consent responses or bytes, so the call recovers
	await expectCallState(page, id, 'recovering', 15_000);
	await page.waitForTimeout(5000);
	await relay('resume');
	await expectCallState(page, id, 'active', 30_000);
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect
		.poll(
			async () => (await latestCall()).legs.find((l) => l.device_id === '7001')?.quality?.recoveries ?? 0,
			{
				timeout: 20_000
			}
		)
		.toBeGreaterThanOrEqual(1);
});
