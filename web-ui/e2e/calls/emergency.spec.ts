import { test } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	signIn,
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
	// The browser hears the operator; the operator hears silence
	await browserHearsOnly(page, id, operatorTone);
	await incoming.do('hears-silence');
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
