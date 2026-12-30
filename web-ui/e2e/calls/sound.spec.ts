import { expect, test, type Page } from '@playwright/test';
import {
	BROWSER_TONE,
	browserHearsOnly,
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
 * The microphone and the speaker of a real call, in Chromium and in Firefox:
 * chosen, unplugged and plugged in again, and the browser's own question
 * about the microphone.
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
	// What the browser hears is read with a part of Chromium's own
	if (page.context().browser()?.browserType().name() === 'chromium')
		await browserHearsOnly(page, id, farTone);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	return { id, far: incoming, farTone };
}

// Chromium's fake devices: the default and "Fake Audio Input 1" and "2". One
// that is unplugged is one the browser no longer lists.
test('another microphone and speaker during a call, unplugged and plugged in again: the other side hears the person all the time', async ({
	page,
	browserName
}) => {
	test.skip(browserName !== 'chromium', 'Firefox has one fake device');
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

/**
 * A second microphone, the one chosen before. It opens after so many
 * milliseconds, 0 for never; with `alone` no other one opens either.
 */
async function withHeadset(page: Page, ms: number, alone = false): Promise<void> {
	await page.addInitScript(
		([ms, alone]) => {
			const media = navigator.mediaDevices;
			const list = media.enumerateDevices.bind(media);
			const open = media.getUserMedia.bind(media);
			const headset = {
				kind: 'audioinput',
				deviceId: 'headset',
				groupId: '',
				label: 'Headset'
			} as MediaDeviceInfo;
			const w = window as unknown as { asked: string[] };
			w.asked = [];
			media.enumerateDevices = async () => [...(await list()), headset];
			media.getUserMedia = async (wants) => {
				const audio = wants?.audio as MediaTrackConstraints;
				const id = (audio?.deviceId as ConstrainDOMStringParameters | undefined)?.exact;
				w.asked.push(String(id ?? 'default'));
				if (id !== 'headset' && !alone) return open(wants);
				await new Promise((r) => ms && setTimeout(r, ms));
				return open({ audio: { ...audio, deviceId: undefined } });
			};
		},
		[ms, alone] as const
	);
}

async function chooseHeadset(page: Page): Promise<void> {
	await page.evaluate(() =>
		(
			window as unknown as { neopbxWebCaller: { phone: { setChosenDevices(c: unknown): void } } }
		).neopbxWebCaller.phone.setChosenDevices({
			microphone: { id: 'headset', label: 'Headset' },
			speaker: null,
			ringer: null
		})
	);
}

// Firefox asks for each microphone and says "prompt" for the permission, also
// while it records: this one opens once the person has answered.
test('the chosen microphone is the one the call gets, however long the question of the browser takes', async ({
	page,
	browserName
}) => {
	test.skip(browserName !== 'firefox', 'Chromium says that the permission is granted');
	await withHeadset(page, 3000);
	await openWebCaller(page);
	const state = () =>
		page.evaluate(async () => {
			const { phone, snapshot } = (
				window as unknown as {
					neopbxWebCaller: {
						phone: { setChosenDevices(c: unknown): void };
						snapshot: { microphone_id: string; device_gone: string; can_choose_speaker: boolean };
					};
				}
			).neopbxWebCaller;
			return {
				asked: (window as unknown as { asked: string[] }).asked,
				permission: (await navigator.permissions.query({ name: 'microphone' as PermissionName })).state,
				microphone: snapshot.microphone_id,
				gone: snapshot.device_gone,
				speakers: snapshot.can_choose_speaker,
				listed: (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'audiooutput')
					.length,
				phone: !!phone
			};
		});
	await chooseHeadset(page);
	const { id, far } = await browserCalls(page, '202', 'b1');
	const now = await state();
	console.warn('firefox', JSON.stringify(now));
	expect(now).toMatchObject({ asked: ['headset'], permission: 'prompt', microphone: 'headset', gone: '' });
	// No list of speakers where the browser names none
	expect(now.speakers).toBe(now.listed > 0);
	await far.do('hears-only', { hz: BROWSER_TONE });
	await far.do('hangup');
	await expectCallState(page, id, 'ended');
});

// In this stack 112 is a simulated operator's phone, on a network without a way out.
test('an emergency call is out within its second when the chosen microphone hangs, and the operator hears another one', async ({
	page
}) => {
	await withHeadset(page, 0);
	await openWebCaller(page);
	await chooseHeadset(page);
	const operator = phone('operator');
	await page.evaluate(() => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { subscribe(fn: (s: { calls: unknown[] }) => void): void } };
			outAfter?: number;
		};
		document.querySelector('[data-testid="place-call"]')?.addEventListener('click', () => {
			const at = performance.now();
			w.neopbxWebCaller.phone.subscribe((s) => {
				if (s.calls.length) w.outAfter ??= performance.now() - at;
			});
		});
	});
	await page.getByTestId('number').fill('112');
	await page.getByTestId('place-call').click();
	const incoming = await operator.waitCall();
	const id = await newestCallId(page);
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	const after = await page.evaluate(() => (window as unknown as { outAfter: number }).outAfter);
	console.warn(`the emergency call was out after ${Math.round(after)} ms`);
	expect(after).toBeLessThan(1500);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	expect(await page.evaluate(() => (window as unknown as { asked: string[] }).asked)).toEqual([
		'headset',
		'default'
	]);
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});

test('a call goes out when no microphone opens, and says that there is none', async ({ page }) => {
	await withHeadset(page, 0, true);
	await openWebCaller(page);
	await chooseHeadset(page);
	const far = phone('b1');
	await page.getByTestId('number').fill('202');
	await page.getByTestId('place-call').click();
	const incoming = await far.waitCall();
	const id = await newestCallId(page);
	await incoming.do('answer');
	await expectCallState(page, id, 'active');
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(
						window as unknown as {
							neopbxWebCaller: { snapshot: { calls: { microphone_missing: boolean }[] } };
						}
					).neopbxWebCaller.snapshot.calls[0]?.microphone_missing
			)
		)
		.toBe(true);
	await incoming.do('hears-silence');
	await incoming.do('hangup');
	await expectCallState(page, id, 'ended');
});
