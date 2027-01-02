import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	expectCallState,
	newestCallId,
	openWebCaller,
	phone,
	phoneDo,
	signIn,
	waitIdle,
	type PhoneCall
} from './harness.ts';

/**
 * How soon a call has sound after the answer, and that its encrypted
 * connection outlives every later offer, in Chromium and in Firefox (#3582,
 * #3583). Ada (201) is in the browser, Ben (202) on a phone of the farm that
 * plays its tone from the answer on.
 */

/** From the answer to the first sound, at most. Both browsers need a tenth of it. */
const FIRST_SOUND_MS = 600;

test.beforeEach(async ({ page }) => {
	await waitIdle();
	await signIn(page);
	await openWebCaller(page);
});

test.afterEach(async () => {
	await waitIdle();
});

interface Watched {
	/** ms from the browser's knowledge of the answer to Ben's first sound, and to its own first packet; -1 not yet */
	heard: number;
	sent: number;
	/** Every state the encrypted connection had */
	dtls: string[];
	/** The role the browser has in it */
	role: string;
}

/** Watches the call's connection from now on. */
async function watch(page: Page, id: string): Promise<void> {
	await page.evaluate((cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
			__watched: Watched;
		};
		const seen: Watched = { heard: -1, sent: -1, dtls: [], role: '' };
		w.__watched = seen;
		let answered = 0;
		const look = async () => {
			const pc = w.neopbxWebCaller.phone.connection(cid);
			if (pc?.connectionState === 'closed') return;
			if (pc?.signalingState === 'stable' && pc.remoteDescription) {
				answered ||= performance.now();
				const state = pc.getSenders()[0]?.transport?.state ?? 'none';
				if (seen.dtls.at(-1) !== state) seen.dtls.push(state);
				const stats = await pc.getStats();
				const after = Math.round(performance.now() - answered);
				stats.forEach(
					(s: { type: string; kind?: string; totalAudioEnergy?: number; packetsSent?: number }) => {
						if (s.kind !== 'audio') return;
						if (seen.heard < 0 && s.type === 'inbound-rtp' && (s.totalAudioEnergy ?? 0) > 0)
							seen.heard = after;
						if (seen.sent < 0 && s.type === 'outbound-rtp' && (s.packetsSent ?? 0) > 0) seen.sent = after;
					}
				);
				seen.role = /^a=setup:(\w+)/m.exec(pc.remoteDescription.sdp)?.[1] ?? '';
			}
			setTimeout(() => void look(), 10);
		};
		void look();
	}, id);
}

const watched = (page: Page) => page.evaluate(() => (window as unknown as { __watched: Watched }).__watched);

/** The browser rings Ben; what the connection does is watched from before the answer. */
async function ringsBen(page: Page): Promise<{ id: string; far: PhoneCall }> {
	const ben = phone('b1');
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const far = await ben.waitCall();
	await watch(page, id);
	return { id, far };
}

async function soonHeard(page: Page, far: PhoneCall): Promise<void> {
	await far.do('hears-only', { hz: BROWSER_TONE });
	await expect
		.poll(async () => (await watched(page)).heard, { message: 'Ben is heard' })
		.toBeGreaterThanOrEqual(0);
	const { heard, sent } = await watched(page);
	console.warn(`${test.info().project.name}: Ben heard after ${heard} ms, first packet out after ${sent} ms`);
	expect(heard, 'ms until Ben is heard').toBeLessThan(FIRST_SOUND_MS);
	expect(sent, 'ms until the browser sends').toBeLessThan(FIRST_SOUND_MS);
}

test('a dialled call has sound both ways right after the answer', async ({ page }) => {
	const { id, far } = await ringsBen(page);
	await far.do('answer');
	await expectCallState(page, id, 'active');
	await soonHeard(page, far);
	await far.do('hangup');
});

test('an answered call has sound both ways right after the answer', async ({ page }) => {
	const far = await phone('b1').dial('201');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'ringing_in');
	await watch(page, id);
	await page.getByTestId('answer').click();
	await far.do('wait-answered');
	await soonHeard(page, far);
	await far.do('hangup');
});

test('a call held right at the answer has sound after Resume, and its connection outlives every later offer', async ({
	page
}) => {
	const { id, far } = await ringsBen(page);
	await far.do('answer');
	await expectCallState(page, id, 'active');
	await phoneDo(page, 'hold', id);
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await phoneDo(page, 'resume', id);
	await expectCallState(page, id, 'active');
	await far.do('hears-only', { hz: BROWSER_TONE });

	// The socket comes back, and the call sends an offer with an ICE restart
	const { dtls } = await watched(page);
	await phoneDo(page, 'recoverConnection');
	await expectCallState(page, id, 'recovering');
	await expectCallState(page, id, 'active');
	await far.do('hears-only', { hz: BROWSER_TONE });
	const after = await watched(page);
	expect(after.dtls, 'the encrypted connection stays the same one').toEqual(dtls);
	expect(after.role, "Asterisk's role").toBe('passive');
	expect(after.dtls.at(-1)).toBe('connected');
	await far.do('hangup');
});
