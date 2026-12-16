import { expect, test, type Page } from '@playwright/test';
import {
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	signIn,
	waitIdle
} from './harness.ts';

/**
 * Chromium's own autoplay policy (the autoplay project leaves it on): an
 * emergency call without a microphone sends its silence from the call's
 * own click, and a call placed without a click on the page (the desktop
 * app's tray, a tel: link) starts sending at the next click (P84b (1)).
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
	// The browser blocks the microphone
	await page.addInitScript(() => {
		navigator.mediaDevices.getUserMedia = () =>
			Promise.reject(new DOMException('blocked', 'NotAllowedError'));
	});
});

test.afterEach(async () => {
	await waitIdle();
});

type W = {
	neopbxWebCaller: {
		phone: {
			call(n: string): Promise<string>;
			connection(id: string): RTCPeerConnection | null;
			sendDTMF(id: string, keys: string): void;
		};
	};
};

/** The RTP packets the call has sent so far. */
function packetsSent(page: Page, id: string): Promise<number> {
	return page.evaluate(async (callId) => {
		const pc = (window as unknown as W).neopbxWebCaller.phone.connection(callId);
		let n = 0;
		(await pc?.getStats())?.forEach((s: { type: string; kind?: string; packetsSent?: number }) => {
			if (s.type === 'outbound-rtp' && s.kind === 'audio') n += s.packetsSent ?? 0;
		});
		return n;
	}, id);
}

async function expectSending(page: Page, id: string) {
	const first = await packetsSent(page, id);
	await expect
		.poll(() => packetsSent(page, id), { message: 'the silent call sends packets' })
		.toBeGreaterThan(first + 20);
}

test('an emergency call dialled by a click sends its silence under the browser own autoplay policy', async ({
	page
}) => {
	await openWebCaller(page);
	const operator = phone('operator');
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const incoming = await operator.waitCall();
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await expectSending(page, id);
	await page.evaluate((callId) => (window as unknown as W).neopbxWebCaller.phone.sendDTMF(callId, '5'), id);
	await incoming.do('wait-dtmf', { keys: '5' });
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

// Playwright's evaluate counts as a click for the browser, so the page
// dials by itself, as the desktop app's tray does, and the spec waits on
// the operator's phone, not on the page.
test('an emergency call placed without a click on the page starts sending at the next click', async ({
	page
}) => {
	await page.addInitScript(() => {
		const w = window as unknown as W & { autoDial?: { id: string; hadClick: boolean } };
		const tick = setInterval(() => {
			const wc = w.neopbxWebCaller as
				(W['neopbxWebCaller'] & { snapshot: { registration: string } }) | undefined;
			if (!wc || wc.snapshot.registration !== 'registered') return;
			clearInterval(tick);
			const hadClick = navigator.userActivation.hasBeenActive;
			void wc.phone.call('112').then((id) => (w.autoDial = { id, hadClick }));
		}, 200);
	});
	await page.goto('/dev/web-caller');
	const incoming = await phone('operator').waitCall();
	await incoming.do('answer');
	const dialled = await page.evaluate(
		() => (window as unknown as { autoDial: { id: string; hadClick: boolean } }).autoDial
	);
	expect(dialled.hadClick).toBe(false);
	const id = dialled.id;
	await expectCallState(page, id, 'active');
	// No click yet: the browser holds the silence's audio, nothing is sent
	const before = await packetsSent(page, id);
	await page.waitForTimeout(2_000);
	expect(await packetsSent(page, id)).toBeLessThan(before + 10);
	// The person clicks on the page: the silence runs from then on
	await page.mouse.click(5, 5);
	await expectSending(page, id);
	await page.evaluate((callId) => (window as unknown as W).neopbxWebCaller.phone.sendDTMF(callId, '5'), id);
	await incoming.do('wait-dtmf', { keys: '5' });
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});
