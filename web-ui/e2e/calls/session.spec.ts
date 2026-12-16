import { expect, test } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	deviceState,
	dropSockets,
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	registration,
	signIn,
	signOut,
	waitIdle
} from './harness.ts';

/**
 * The web caller's connection: one owner across tabs, a socket that
 * breaks during a call, and signing out.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

test('two tabs: only one registers and rings, the other takes over when it closes', async ({
	page,
	context
}) => {
	await openWebCaller(page);
	const second = await context.newPage();
	logConsole(second, 'second tab');
	await openWebCaller(second, 'other_tab');

	const ben = phone('b1');
	const out = await ben.dial('201');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'ringing_in');
	await out.do('wait-ringing');
	await expect(second.getByTestId('call')).toHaveCount(0);
	await out.do('hangup');
	await expectCallState(page, id, 'ended');

	await page.close();
	await expect(registration(second)).toHaveAttribute('data-state', 'registered', { timeout: 30_000 });
	await expect.poll(() => deviceState('7001'), { timeout: 20_000 }).toBe('online');
	const again = await ben.dial('201');
	const id2 = await newestCallId(second);
	await expectCallState(second, id2, 'ringing_in');
	await again.do('hangup');
});

test('a call goes on when the socket drops and comes back', async ({ page }) => {
	await openWebCaller(page);
	const ben = phone('b1');
	const benTone = await ben.tone();
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await ben.waitCall();
	await far.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);

	expect(await dropSockets()).toBe(1);
	await expectCallState(page, id, 'recovering');
	// The audio does not use the socket: it keeps flowing meanwhile
	await far.do('hears-only', { hz: BROWSER_TONE });
	await expect(registration(page)).toHaveAttribute('data-state', 'registered', { timeout: 30_000 });
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await far.do('hears-only', { hz: BROWSER_TONE });

	// The call's signalling works over the new socket: the far end's hang-up arrives
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect(page.getByTestId('call-end')).toHaveAttribute('data-end', 'remote');
});

test('signing out ends the registration', async ({ page }) => {
	await openWebCaller(page);
	await expect.poll(() => deviceState('7001'), { timeout: 20_000 }).toBe('online');
	await signOut(page);
	await expect(registration(page)).toHaveAttribute('data-state', 'failed', { timeout: 20_000 });
	await expect(page.getByTestId('registration-error')).toBeVisible();
	await expect.poll(() => deviceState('7001'), { timeout: 20_000 }).toBe('offline');
	const out = await phone('b1').dial('201');
	const status = (await out.do('wait-failed')).status as number;
	expect(status).toBeGreaterThanOrEqual(400);
});
