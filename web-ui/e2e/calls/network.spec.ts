import { expect, test } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	browserHearsOther,
	cutSockets,
	expectCallState,
	latestCall,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	recordStates,
	registration,
	seenStates,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * A call from the web caller survives the network: the SIP socket that is
 * gone for ten seconds, and a browser that goes offline and comes back.
 * The audio is checked by frequency on both ends before and after.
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

test('the socket is gone for ten seconds: the call keeps its audio and comes back within five seconds', async ({
	page
}) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);

	const cutAt = Date.now();
	expect(await cutSockets(10)).toBe(1);
	await expect(registration(page)).toHaveAttribute('data-state', 'reconnecting');
	const since = Number(await registration(page).getAttribute('data-since'));
	expect(since).toBeGreaterThanOrEqual(cutAt - 1000);
	await expectCallState(page, id, 'recovering');
	// The audio does not use the socket: both still hear each other
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	// Nothing gets through for ten seconds
	await page.waitForTimeout(Math.max(0, cutAt + 8000 - Date.now()));
	await expect(registration(page)).toHaveAttribute('data-state', 'reconnecting');

	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 15_000 });
	expect(Date.now() - cutAt, 'back within five seconds after the socket may open again').toBeLessThan(15_500);
	await expectCallState(page, id, 'active');
	await expect(registration(page)).toHaveAttribute('data-since', '');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	// The call's signalling runs over the new socket: the far end's hang-up arrives
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect(page.getByTestId('call-end')).toHaveAttribute('data-end', 'remote');
});

test('the browser goes offline and online: the call restarts ICE and both hear each other again', async ({
	page,
	context
}) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	await recordStates(page, id);
	await context.setOffline(true);
	await page.waitForTimeout(4000);
	await context.setOffline(false);
	await expect.poll(() => seenStates(page), { timeout: 10_000 }).toContain('recovering');
	await expectCallState(page, id, 'active', 30_000);
	await expect(registration(page)).toHaveAttribute('data-state', 'registered');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('the far side holds for fifteen seconds: the call is not disturbed', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	await recordStates(page, id);
	await far.do('hold');
	await browserHearsOther(page, id);
	await page.waitForTimeout(15_000);
	expect(await seenStates(page)).not.toContain('recovering');
	await expect(registration(page)).toHaveAttribute('data-state', 'registered');
	await far.do('resume');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect
		.poll(
			async () => (await latestCall()).legs.find((l) => l.device_id === '7001')?.quality?.recoveries ?? null,
			{
				timeout: 20_000
			}
		)
		.toBe(0);
});

test('the far side sends no RTP packets for fifteen seconds: the call is not disturbed', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, benTone } = await callBen(page);
	await recordStates(page, id);
	await far.do('pause-rtp');
	await page.waitForTimeout(1000);
	const inboundPackets = () =>
		page.evaluate(async (cid) => {
			const w = window as unknown as {
				neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
			};
			const pc = w.neopbxWebCaller.phone.connection(cid);
			if (!pc) return -1;
			let count = 0;
			(await pc.getStats()).forEach((s: { type: string; kind?: string; packetsReceived?: number }) => {
				if (s.type === 'inbound-rtp' && s.kind === 'audio' && typeof s.packetsReceived === 'number')
					count = s.packetsReceived;
			});
			return count;
		}, id);
	const before = await inboundPackets();
	await page.waitForTimeout(15_000);
	const after = await inboundPackets();
	expect(after - before, 'no inbound audio packets arrived during the silent stretch').toBeLessThanOrEqual(5);
	expect(await seenStates(page)).not.toContain('recovering');
	await expectCallState(page, id, 'active');
	await expect(registration(page)).toHaveAttribute('data-state', 'registered');
	await far.do('resume-rtp');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect
		.poll(
			async () => (await latestCall()).legs.find((l) => l.device_id === '7001')?.quality?.recoveries ?? null,
			{
				timeout: 20_000
			}
		)
		.toBe(0);
});
