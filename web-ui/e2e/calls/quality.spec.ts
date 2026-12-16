import { expect, test } from '@playwright/test';
import {
	callQuality,
	expectCallState,
	latestCall,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * Call quality with injected loss: the far phone drops its audio in short
 * bursts (30 % of the time), so the browser has to fill in the gaps. The
 * call view shows a poor connection for packet loss, and the summary the
 * web caller sends when the call ends is stored on its leg as poor. A call
 * without loss shows a good connection.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

test('a call with lost audio shows a poor connection, and its stored summary says poor', async ({ page }) => {
	await openWebCaller(page);
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await phone('b1').waitCall();
	await far.do('answer');
	await expectCallState(page, id, 'active');
	const indicator = page.getByTestId('call-quality');
	await expect(indicator).toHaveAttribute('data-level', 'good', { timeout: 20_000 });
	await expect(indicator).toContainText('Good connection');

	await far.do('loss-start');
	await expect(indicator).toHaveAttribute('data-level', 'poor', { timeout: 20_000 });
	await expect(indicator).toContainText('Poor connection: high packet loss');
	const q = await callQuality(page, id);
	expect(q?.reason).toBe('packet_loss');

	await page.waitForTimeout(6000);
	await far.do('loss-stop');
	await far.do('hangup');
	await expectCallState(page, id, 'ended');

	await expect
		.poll(
			async () => (await latestCall()).legs.find((l) => l.device_id === '7001')?.quality?.level ?? 'none',
			{
				timeout: 20_000,
				message: 'the stored summary of a call with loss'
			}
		)
		.toBe('poor');
	const leg = (await latestCall()).legs.find((l) => l.device_id === '7001');
	expect(leg?.quality).toMatchObject({ reason: 'packet_loss', relayed: false });
	expect(leg?.quality?.samples).toBeGreaterThanOrEqual(4);
	expect(leg?.quality?.mos).toBeLessThan(3.6);
});
