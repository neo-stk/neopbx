import { expect, test, type Page } from '@playwright/test';
import { expectNoAxeViolations } from '../fixtures.ts';
import {
	BROWSER_TONE,
	browserHeardKeys,
	browserHearsOnly,
	browserHearsOther,
	browserHearsSilence,
	expectCallState,
	logConsole,
	newestCallId,
	openWebCaller,
	phone,
	signIn,
	waitIdle,
	type PhoneCall
} from './harness.ts';

/**
 * Calls between the web caller in Chromium (Ada, 201) and phones of the
 * phone farm (Ben 202 on b1, Cleo 203 on c1), through NeoPBX's Asterisk
 * and call engine. Every check of audio is by frequency, on both ends.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

/** The browser calls a number and the phone of the farm answers; both hear each other. */
async function browserCalls(
	page: Page,
	number: string,
	device: string
): Promise<{ id: string; far: PhoneCall; farTone: number }> {
	const far = phone(device);
	const farTone = await far.tone();
	await page.getByTestId('number').fill(number);
	await page.getByTestId('place-call').click();
	const id = await newestCallId(page);
	const incoming = await far.waitCall();
	expect(incoming.from).toBe('201');
	await incoming.do('ring');
	await expectCallState(page, id, 'ringing_out');
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	return { id, far: incoming, farTone };
}

test('the browser calls a phone and both hear each other', async ({ page }) => {
	await openWebCaller(page);
	const { id, far } = await browserCalls(page, '202', 'b1');
	// The test page with a call on it passes axe's checks
	await expectNoAxeViolations(page);
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect(page.getByTestId('call-end')).toHaveAttribute('data-end', 'remote');
});

test('a phone calls the browser and both hear each other', async ({ page }) => {
	await openWebCaller(page);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'ringing_in');
	await out.do('wait-ringing');
	await page.getByTestId('answer').click();
	await out.do('wait-answered');
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);
	await out.do('hears-only', { hz: BROWSER_TONE });
	await page.getByTestId('hangup').click();
	await out.do('wait-ended');
	await expect(page.getByTestId('call-end')).toHaveAttribute('data-end', 'local');
});

test('the browser holds and resumes, and so does the phone', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, farTone } = await browserCalls(page, '202', 'b1');

	// The browser holds: the phone hears music on hold, the browser nothing
	await page.getByTestId('hold').click();
	await expectCallState(page, id, 'held');
	await far.do('hears-other');
	await browserHearsSilence(page, id);
	await page.getByTestId('resume').click();
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, farTone);
	await far.do('hears-only', { hz: BROWSER_TONE });

	// The phone holds: the browser hears music on hold
	await far.do('hold');
	await browserHearsOther(page, id);
	await far.do('resume');
	await browserHearsOnly(page, id, farTone);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('keys go both ways: RFC 4733 from the browser, tones from the phone', async ({ page }) => {
	await openWebCaller(page);
	const { id, far } = await browserCalls(page, '202', 'b1');
	await page.getByTestId('keys').fill('159#');
	await page.getByTestId('send-keys').click();
	await far.do('wait-dtmf', { keys: '159#' });
	// A browser does not hand received RFC 4733 events to the page, so
	// the phone plays its keys in the audio and the browser hears them.
	await far.do('dtmf-inband', { keys: '47*' });
	await browserHeardKeys(page, id, '47*');
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('mute sends silence', async ({ page }) => {
	await openWebCaller(page);
	const { id, far } = await browserCalls(page, '202', 'b1');
	await page.getByTestId('mute').check();
	await far.do('hears-silence');
	// Still muted after a hold and a resume: the SIP library must not
	// turn the microphone on again behind the Mute key
	await page.getByTestId('hold').click();
	await expectCallState(page, id, 'held');
	await page.getByTestId('resume').click();
	await expectCallState(page, id, 'active');
	await far.do('hears-silence');
	await page.getByTestId('mute').uncheck();
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

// The engine ends a call a phone transfers until transfers are built (#76);
// this turns on with them (#233).
test.fixme('a blind transfer hands the phone to another one', async ({ page }) => {
	await openWebCaller(page);
	const { id, far, farTone } = await browserCalls(page, '202', 'b1');
	const cleo = phone('c1');
	const cleoTone = await cleo.tone();
	await page.getByTestId('transfer-to').fill('203');
	await page.getByTestId('transfer').click();
	const toCleo = await cleo.waitCall();
	await toCleo.do('answer');
	await expectCallState(page, id, 'ended');
	await expect(page.getByTestId('call-end')).toHaveAttribute('data-end', 'transferred');
	await far.do('hears-only', { hz: cleoTone });
	await toCleo.do('hears-only', { hz: farTone });
	await toCleo.do('hangup');
	await far.do('wait-ended');
});

/**
 * What a call's sender took from its microphone track over a while: the
 * energy (0 or nearly when it sends no microphone audio) and whether the
 * track is on.
 */
async function sent(page: Page, callId: string, ms = 1500): Promise<{ energy: number; on: boolean | null }> {
	const read = () =>
		page.evaluate(async (cid) => {
			const w = window as unknown as {
				neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
			};
			const pc = w.neopbxWebCaller.phone.connection(cid)!;
			let energy = 0;
			(await pc.getStats()).forEach((s: { type: string; kind?: string; totalAudioEnergy?: number }) => {
				if (s.type === 'media-source' && s.kind === 'audio') energy += s.totalAudioEnergy ?? 0;
			});
			const track = pc.getSenders().find((x) => x.track?.kind === 'audio')?.track;
			return { energy, on: track ? track.enabled : null };
		}, callId);
	const before = await read();
	await page.waitForTimeout(ms);
	const after = await read();
	return { energy: after.energy - before.energy, on: after.on };
}

/** The held call sends no microphone audio: its track is off, and it sends a fraction of the talking call's energy. */
async function expectHeldSendsNothing(page: Page, held: string, talking: string): Promise<void> {
	const [h, t] = await Promise.all([sent(page, held), sent(page, talking)]);
	expect(h.on).toBe(false);
	expect(t.on).toBe(true);
	expect(t.energy).toBeGreaterThan(0);
	// A held call that sent the microphone sent as much as the talking one
	expect(h.energy).toBeLessThan(t.energy / 10);
}

// Two calls, the newer one on hold and the older one talking again: the
// held call sends no microphone audio, and a change of microphone keeps
// the talking call heard (each call has its own track).
test('a call on hold sends no microphone audio, and a microphone change keeps the other call heard', async ({
	page
}) => {
	await openWebCaller(page);
	const first = await browserCalls(page, '202', 'b1');
	await page.getByTestId('number').fill('203');
	await page.getByTestId('place-call').click();
	const second = await newestCallId(page);
	const cleo = await phone('c1').waitCall();
	await cleo.do('answer');
	await expectCallState(page, second, 'active');
	await expectCallState(page, first.id, 'held');
	await cleo.do('hears-only', { hz: BROWSER_TONE });
	// Back to the first call: the second goes on hold
	await page.evaluate(
		(id) =>
			(
				window as unknown as { neopbxWebCaller: { phone: { resume(id: string): void } } }
			).neopbxWebCaller.phone.resume(id),
		first.id
	);
	await expectCallState(page, first.id, 'active');
	await expectCallState(page, second, 'held');
	await first.far.do('hears-only', { hz: BROWSER_TONE });
	await expectHeldSendsNothing(page, second, first.id);
	// Another microphone: the talking call is still heard, the held one sends nothing
	await page.evaluate(async () => {
		const w = window as unknown as {
			neopbxWebCaller: {
				snapshot: { microphones: { id: string }[] };
				phone: { selectMicrophone(id: string): Promise<void> };
			};
		};
		const mics = w.neopbxWebCaller.snapshot.microphones;
		await w.neopbxWebCaller.phone.selectMicrophone(mics[mics.length - 1]?.id ?? '');
	});
	await first.far.do('hears-only', { hz: BROWSER_TONE });
	await expectHeldSendsNothing(page, second, first.id);
	await first.far.do('hangup');
	await cleo.do('hangup');
	await expectCallState(page, second, 'ended');
});
