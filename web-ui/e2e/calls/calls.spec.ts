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
	recordStates,
	seenStates,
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
	// The page is busy while the keys come: the check loses none (#2797)
	await Promise.all([
		page.evaluate(() => {
			for (const end = performance.now() + 1500; performance.now() < end;);
		}),
		far.do('dtmf-inband', { keys: '58#' })
	]);
	await browserHeardKeys(page, id, '47*58#');
	// A block lost in the middle of a tone is no second key; a key pressed
	// twice with the phone's gap is two (#479)
	const count = (blocks: string[]) =>
		page.evaluate(
			(b) => (window as unknown as { __countKeys: (keys: string[]) => string }).__countKeys(b),
			blocks
		);
	expect(
		await count(['4', '4', '', '4', '4', '', '', '', '7', '7', '7', '', '7', '7', '', '', '', '*', '*'])
	).toBe('47*');
	expect(await count(['7', '7', '7', '7', '7', '', '', '7', '7', '7', '7', '7'])).toBe('77');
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

// A call answered while muted is muted from its first packet, and no
// microphone track stays open after it.
test('a call answered while muted sends silence until unmuted', async ({ page }) => {
	await page.addInitScript(() => {
		const all: MediaStreamTrack[] = [];
		(window as unknown as { micTracks: MediaStreamTrack[] }).micTracks = all;
		const md = navigator.mediaDevices;
		const open = md.getUserMedia.bind(md);
		md.getUserMedia = async (c) => {
			const st = await open(c);
			all.push(...st.getAudioTracks());
			return st;
		};
		const clone = MediaStreamTrack.prototype.clone;
		MediaStreamTrack.prototype.clone = function () {
			const t = clone.call(this);
			all.push(t);
			return t;
		};
	});
	await openWebCaller(page);
	await page.getByTestId('mute').check();
	const out = await phone('b1').dial('201');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'ringing_in');
	await page.getByTestId('answer').click();
	await out.do('wait-answered');
	await expectCallState(page, id, 'active');
	expect((await source(page, id)).on).toBe(false);
	await out.do('hears-silence');
	await page.getByTestId('mute').uncheck();
	await out.do('hears-only', { hz: BROWSER_TONE });
	await out.do('hangup');
	await expectCallState(page, id, 'ended');
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(window as unknown as { micTracks: MediaStreamTrack[] }).micTracks.filter(
						(t) => t.readyState === 'live'
					).length
			)
		)
		.toBe(0);
});

test('a blind transfer hands the phone to another one', async ({ page }) => {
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
 * What a call's sender reads from its microphone track now: the energy
 * counter, the level and whether the track is on.
 */
async function source(
	page: Page,
	callId: string
): Promise<{ energy: number; level: number; on: boolean | null }> {
	return page.evaluate(async (cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
		};
		const pc = w.neopbxWebCaller.phone.connection(cid)!;
		let energy = 0;
		let level = 0;
		(await pc.getStats()).forEach(
			(s: { type: string; kind?: string; totalAudioEnergy?: number; audioLevel?: number }) => {
				if (s.type !== 'media-source' || s.kind !== 'audio') return;
				energy += s.totalAudioEnergy ?? 0;
				level += s.audioLevel ?? 0;
			}
		);
		const track = pc.getSenders().find((x) => x.track?.kind === 'audio')?.track;
		return { energy, level, on: track ? track.enabled : null };
	}, callId);
}

/**
 * The held call sends no microphone audio: its track is off, and once
 * Chromium's level meter has fallen to 0 (it decays for about half a
 * second after the track goes off) its energy counter stands still. The
 * talking call's counter rises meanwhile.
 */
async function expectHeldSendsNothing(page: Page, held: string, talking: string): Promise<void> {
	await expect
		.poll(async () => {
			const h = await source(page, held);
			return h.on === false && h.level === 0;
		})
		.toBe(true);
	const [h0, t0] = await Promise.all([source(page, held), source(page, talking)]);
	await page.waitForTimeout(1500);
	const [h1, t1] = await Promise.all([source(page, held), source(page, talking)]);
	expect(h1.on).toBe(false);
	expect(h1.energy - h0.energy).toBe(0);
	expect(t1.on).toBe(true);
	expect(t1.energy - t0.energy).toBeGreaterThan(0);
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

// Chromium's fake devices: the default and "Fake Audio Input 1" and "2". One
// that is unplugged is one the browser no longer lists.
test('another microphone and speaker during a call, unplugged and plugged in again: the other side hears the person all the time', async ({
	page
}) => {
	await openWebCaller(page);
	const call = await browserCalls(page, '202', 'b1');
	await recordStates(page, call.id);
	const plugged = (on: boolean) =>
		page.evaluate((there) => {
			const media = navigator.mediaDevices as MediaDevices & { all?: MediaDevices['enumerateDevices'] };
			const all = (media.all ??= media.enumerateDevices.bind(media));
			media.enumerateDevices = async () =>
				(await all()).filter((d) => there || !/^Fake Audio (In|Out)put 2$/.test(d.label));
			media.dispatchEvent(new Event('devicechange'));
		}, on);
	const inUse = () =>
		page.evaluate(() => {
			const s = (
				window as unknown as {
					neopbxWebCaller: {
						snapshot: Record<'microphones' | 'speakers', { id: string; label: string }[]> &
							Record<'microphone_id' | 'speaker_id', string>;
					};
				}
			).neopbxWebCaller.snapshot;
			const name = (list: { id: string; label: string }[], id: string) =>
				list.find((d) => d.id === id)?.label ?? 'default';
			return [name(s.microphones, s.microphone_id), name(s.speakers, s.speaker_id)];
		});
	expect(await inUse()).toEqual(['default', 'default']);
	await page.evaluate(async () => {
		const w = window as unknown as {
			neopbxWebCaller: {
				snapshot: Record<'microphones' | 'speakers', { id: string; label: string }[]>;
				phone: Record<'selectMicrophone' | 'selectSpeaker', (id: string) => Promise<void>>;
			};
		};
		const { snapshot, phone } = w.neopbxWebCaller;
		await phone.selectMicrophone(snapshot.microphones.find((d) => d.label.endsWith('Input 2'))!.id);
		await phone.selectSpeaker(snapshot.speakers.find((d) => d.label.endsWith('Output 2'))!.id);
	});
	const second = ['Fake Audio Input 2', 'Fake Audio Output 2'];
	expect(await inUse()).toEqual(second);
	await call.far.do('hears-only', { hz: BROWSER_TONE });
	await browserHearsOnly(page, call.id, call.farTone);
	await plugged(false);
	await expect.poll(inUse).toEqual(['default', 'default']);
	await call.far.do('hears-only', { hz: BROWSER_TONE });
	await browserHearsOnly(page, call.id, call.farTone);
	await plugged(true);
	await expect.poll(inUse).toEqual(second);
	await call.far.do('hears-only', { hz: BROWSER_TONE });
	expect(await seenStates(page)).toEqual(['active']);
	await call.far.do('hangup');
	await expectCallState(page, call.id, 'ended');
});
