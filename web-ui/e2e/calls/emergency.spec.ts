import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	emergencyCallBack,
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	registration,
	removeDevice,
	restoreDevice,
	signIn,
	signOut,
	waitIdle
} from './harness.ts';

/**
 * An emergency call is never refused because the microphone is not allowed
 * (P84, #1883): the web caller places it with a silent track, the emergency
 * service's operator (a phone at the carrier's sink) answers and hears
 * silence, and once the microphone is allowed during the call the
 * operator hears the browser.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

test('an emergency call goes out without the microphone and hears the browser once it is allowed', async ({
	page
}) => {
	// The browser refuses the microphone until the spec allows it, as a
	// person who blocked it and allows it again does
	await page.addInitScript(() => {
		const w = window as unknown as { micAllowed: boolean };
		w.micAllowed = false;
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		md.getUserMedia = (c) =>
			w.micAllowed ? open(c) : Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
	await openWebCaller(page);
	const operator = phone('operator');
	const operatorTone = await operator.tone();
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	// The browser hears the operator; the operator hears silence. The
	// silent track sends packets: a key pressed on the call arrives (P84a)
	await browserHearsOnly(page, id, operatorTone);
	await incoming.do('hears-silence');
	await page.evaluate(
		(callId) =>
			(
				window as unknown as { neopbxWebCaller: { phone: { sendDTMF(id: string, keys: string): void } } }
			).neopbxWebCaller.phone.sendDTMF(callId, '5'),
		id
	);
	await incoming.do('wait-dtmf', { keys: '5' });
	// The microphone is allowed during the call: the operator hears it
	await page.evaluate(async (callId) => {
		const w = window as unknown as {
			micAllowed: boolean;
			neopbxWebCaller: { phone: { turnOnMicrophone(id: string): Promise<void> } };
		};
		w.micAllowed = true;
		await w.neopbxWebCaller.phone.turnOnMicrophone(callId);
	}, id);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

// A microphone prompt that never settles holds no emergency call: it goes
// out after a second with silence, and the microphone joins the call when
// the person allows it (P84a).
test('an emergency call does not wait on a microphone prompt and takes the microphone once it is allowed', async ({
	page
}) => {
	await page.addInitScript(() => {
		const w = window as unknown as { allowMic?: () => void };
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		const waiting: (() => void)[] = [];
		let allowed = false;
		w.allowMic = () => {
			allowed = true;
			for (const go of waiting.splice(0)) go();
		};
		md.getUserMedia = (c) =>
			allowed ? open(c) : new Promise((resolve, reject) => waiting.push(() => open(c).then(resolve, reject)));
	});
	await openWebCaller(page);
	const operator = phone('operator');
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const incoming = await operator.waitCall();
	const id = await newestCallId(page);
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await incoming.do('hears-silence');
	await page.evaluate(() => (window as unknown as { allowMic: () => void }).allowMic());
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

// Only the server knows 9112 as an emergency call: the outside line 9 is
// the department's (P84a (3), P84b (3)). Its answer within the second
// places it without a microphone; a late answer leaves it to the
// browser's own reading, which does not know the line, and the call is
// refused as any call without a microphone (P84b (2)).
test('9112 behind the outside line goes out without the microphone on the server answer', async ({
	page
}) => {
	await page.addInitScript(() => {
		navigator.mediaDevices.getUserMedia = () =>
			Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
	await openWebCaller(page);
	const operator = phone('operator');
	const checked = page.waitForResponse((r) => r.url().endsWith('/api/emergency/check'));
	await page.getByTestId('number').fill('9112');
	await page.getByTestId('place-call').click();
	const answer = await checked;
	expect(answer.status()).toBe(200);
	expect(await answer.json()).toMatchObject({ data: { emergency: true, number: '112' } });
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await incoming.do('hears-silence');
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('9112 is refused without the microphone when the server answers too late', async ({ page }) => {
	await page.addInitScript(() => {
		navigator.mediaDevices.getUserMedia = () =>
			Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
	await page.route('**/api/emergency/check', async (route) => {
		await new Promise((r) => setTimeout(r, 2_500));
		await route.continue();
	});
	await openWebCaller(page);
	const code = await page.evaluate(() =>
		(
			window as unknown as { neopbxWebCaller: { phone: { call(n: string): Promise<string> } } }
		).neopbxWebCaller.phone
			.call('9112')
			.then(
				() => 'placed',
				(e: { code?: string }) => e.code ?? 'error'
			)
	);
	expect(code).toBe('microphone_denied');
	// 112 itself still goes out: the browser's own reading knows it
	const id = await page.evaluate(() =>
		(
			window as unknown as { neopbxWebCaller: { phone: { call(n: string): Promise<string> } } }
		).neopbxWebCaller.phone.call('112')
	);
	const incoming = await phone('operator').waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

async function hangUp(page: Page, id: string): Promise<void> {
	await page.evaluate(
		(callId) =>
			(
				window as unknown as { neopbxWebCaller: { phone: { hangup(id: string): void } } }
			).neopbxWebCaller.phone.hangup(callId),
		id
	);
}

// Whoever takes the browser's device away, or ends its session, does not end
// the call of the person on it (#2840).
test('an emergency call goes on with audio both ways when its device is removed, and the call back rings it', async ({
	page
}) => {
	await openWebCaller(page);
	const operator = phone('operator');
	const operatorTone = await operator.tone();
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const incoming = await operator.waitCall();
	const id = await newestCallId(page);
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, operatorTone);
	try {
		await removeDevice();
		// Longer than several checks of the socket (every 0.5 seconds here)
		await page.waitForTimeout(3000);
		await expectCallState(page, id, 'active');
		await expect(registration(page)).toHaveAttribute('data-state', 'registered');
		await browserHearsOnly(page, id, operatorTone);
		await incoming.do('hears-only', { hz: BROWSER_TONE });
		// The person's own hang-up still arrives
		await hangUp(page, id);
		await incoming.do('wait-ended');

		const serviceTone = await emergencyCallBack();
		await expect.poll(() => newestCallId(page), { timeout: 20_000 }).not.toBe(id);
		const back = await newestCallId(page);
		await expectCallState(page, back, 'ringing_in');
		await page.evaluate(
			(callId) =>
				(
					window as unknown as { neopbxWebCaller: { phone: { answer(id: string): Promise<void> } } }
				).neopbxWebCaller.phone.answer(callId),
			back
		);
		await expectCallState(page, back, 'active');
		await browserHearsOnly(page, back, serviceTone);
		await hangUp(page, back);
		await expectCallState(page, back, 'ended');
	} finally {
		await restoreDevice();
	}
});

test('an emergency call goes on when the session ends, and the page leaves after it', async ({ page }) => {
	await openWebCaller(page);
	const operator = phone('operator');
	const operatorTone = await operator.tone();
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const incoming = await operator.waitCall();
	const id = await newestCallId(page);
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	// Signed out from elsewhere, and another tab of the browser says so
	await signOut(page);
	await page.evaluate(() =>
		new BroadcastChannel('neopbx-console-session').postMessage({
			type: 'expired',
			code: 'session_signed_out'
		})
	);
	await page.waitForTimeout(3000);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, operatorTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await incoming.do('hangup');
	await expect(page).toHaveURL(/\/login/, { timeout: 20_000 });
});
