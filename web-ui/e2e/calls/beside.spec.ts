import { expect, test, type Page } from '@playwright/test';
import {
	asterisk,
	BROWSER_TONE,
	deviceState,
	expectCallState,
	logConsole,
	newestCallId,
	phone,
	serveAdasProfile,
	signIn,
	TONES,
	waitIdle,
	type PhoneCall
} from './harness.ts';

/**
 * Another call beside an emergency call, with real sound (#3546): after the
 * person's yes both far ends hear the browser's microphone, the emergency
 * service without a break whatever happens to the other call, and never the
 * other caller. In Chromium and Firefox, through the app's buttons.
 */

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await waitIdle();
});

/** The longest the emergency service may miss the person: a word is longer */
const LONGEST_GAP_MS = 400;

interface Heard {
	seconds: number;
	tone: number;
	longest: number;
	/** Each from 200 ms, in ms from the start */
	gaps: { at: number; ms: number }[];
	start: number;
	lost: number;
	silent: number;
	mixed: number;
	others: Record<string, number>;
}

/**
 * The browser plays this call and gets this tone in it, the loudest of the
 * table. It records half a second of what comes in: the checks of harness.ts
 * need an interface only Chromium has, and an AudioContext a sound card.
 */
async function plays(page: Page, callId: string, hz: number): Promise<void> {
	await expect
		.poll(() => page.evaluate(playing, [callId, TONES] as const), {
			timeout: 20_000,
			message: `the browser plays ${hz} Hz`
		})
		.toBe(hz);
}

/** Runs in the page: the tone a call plays, or why there is none */
async function playing([callId, tones]: readonly [string, readonly number[]]): Promise<number | string> {
	const w = window as unknown as {
		neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
		__played: HTMLMediaElement[];
	};
	const receivers = w.neopbxWebCaller.phone.connection(callId)?.getReceivers() ?? [];
	const track = receivers.find((r) => r.track.kind === 'audio')?.track;
	if (!track) return 'no track';
	const element = w.__played.find((e) =>
		(e.srcObject as MediaStream | null)?.getAudioTracks().some((t) => t.id === track.id)
	);
	if (!element || element.paused || element.muted || element.volume === 0) return 'not played';
	const recorder = new MediaRecorder(new MediaStream([track]));
	const parts: Blob[] = [];
	recorder.ondataavailable = (e) => parts.push(e.data);
	const stopped = new Promise((r) => (recorder.onstop = r));
	recorder.start();
	await new Promise((r) => setTimeout(r, 500));
	recorder.stop();
	await stopped;
	const audio = await new OfflineAudioContext(1, 1, 48_000)
		.decodeAudioData(await new Blob(parts, { type: recorder.mimeType }).arrayBuffer())
		.catch(() => null);
	const d = audio?.getChannelData(0).slice(-9600);
	if (!audio || !d?.length) return 'nothing recorded';
	const energy = d.reduce((sum, v) => sum + v * v, 0);
	const share = (f: number) => {
		const k = 2 * Math.cos((2 * Math.PI * f) / audio.sampleRate);
		let [a, b] = [0, 0];
		for (const v of d) [a, b] = [v + k * a - b, a];
		return (2 * (a * a + b * b - k * a * b)) / (d.length * energy);
	};
	if (energy / d.length < 1e-6) return 'silence';
	const best = tones.reduce((x, y) => (share(y) > share(x) ? y : x));
	return share(best) >= 0.5 ? best : 'no tone';
}

/** What a side of the emergency call's path had counted at a time */
interface Count {
	t: number;
	what: string;
	/** What the browser's microphone had delivered by then, and when it was counted, in ms */
	microphone?: { ms: number; at: number };
}

/**
 * Notes ten times a second what the browser sends to the emergency service, and
 * twice a second what Asterisk gets of it and sends on: a gap at the far end is
 * the browser's, Asterisk's or the network's.
 */
async function watchPath(page: Page, callId: string): Promise<() => Promise<Count[]>> {
	await page.evaluate((id) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
			__sent: Count[];
		};
		w.__sent = [];
		const pc = w.neopbxWebCaller.phone.connection(id);
		setInterval(() => {
			void pc?.getStats().then((all) => {
				let what = '';
				let microphone: Count['microphone'];
				all.forEach((s: Record<string, unknown>) => {
					if (s.type === 'outbound-rtp' && s.kind === 'audio') what += `sent ${String(s.packetsSent)} `;
					if (s.type !== 'media-source' || s.kind !== 'audio') return;
					what += `microphone ${String(s.totalSamplesDuration)} s, energy ${String(s.totalAudioEnergy)}`;
					if (typeof s.totalSamplesDuration === 'number')
						microphone = { ms: s.totalSamplesDuration * 1000, at: Number(s.timestamp) };
				});
				w.__sent.push({ t: Date.now(), what: `browser: ${what}`, ...(microphone && { microphone }) });
			});
		}, 100);
	}, callId);
	const counts: Count[] = [];
	let on = true;
	const poll = (async () => {
		while (on) {
			const out = await asterisk('pjsip show channelstats').catch(() => '');
			const rows = out.split('\n').filter((l) => /\d\d:\d\d:\d\d/.test(l));
			counts.push({
				t: Date.now(),
				what: `Asterisk: ${rows.map((l) => l.trim().replace(/\s+/g, ' ')).join(' | ')}`
			});
			await new Promise((r) => setTimeout(r, 500));
		}
	})();
	return async () => {
		on = false;
		await poll;
		const sent = await page.evaluate(() => (window as unknown as { __sent: Count[] }).__sent);
		return [...counts, ...sent].sort((a, b) => a.t - b.t);
	};
}

/**
 * How much the browser's own microphone fell behind in a gap: on a
 * machine without CPU for it, it delivers nothing, whatever the app does. On
 * hold, muted or without its track, the call sends nothing though the
 * microphone goes on. Firefox does not count it, so nothing is let through there.
 */
function microphoneBehind(from: number, ms: number, counts: Count[]): number {
	const to = from + ms + 300;
	const deliveries = counts.flatMap((c) => c.microphone ?? []);
	const before = deliveries.filter((m) => m.at <= from).at(-1);
	if (!before) return 0;
	const behind = deliveries
		.filter((m) => m.at > from && m.at <= to)
		.map((m) => m.at - before.at - (m.ms - before.ms));
	return Math.max(0, ...behind);
}

async function heard(call: PhoneCall): Promise<Heard> {
	return (await call.do('heard', { hz: BROWSER_TONE })) as unknown as Heard;
}

/** Opens the app and waits for its device; notes the elements that play the calls */
async function openApp(page: Page): Promise<void> {
	await serveAdasProfile(page);
	await page.addInitScript(() => {
		localStorage.setItem('neopbx_caller_first_run', 'done');
		// The elements that play the calls stand in no document
		const w = window as unknown as { __played: HTMLMediaElement[] };
		w.__played = [];
		const play = HTMLMediaElement.prototype.play;
		HTMLMediaElement.prototype.play = function () {
			if (!w.__played.includes(this)) w.__played.push(this);
			return play.call(this);
		};
	});
	await page.goto('/phone');
	await expect
		.poll(() => deviceState('7001'), { timeout: 30_000, message: 'the web device is online' })
		.toBe('online');
}

/** Whether a call shows itself as muted */
async function showsMuted(page: Page, callId: string): Promise<boolean> {
	return page.evaluate((id) => {
		const w = window as unknown as {
			neopbxWebCaller: { snapshot: { calls: { id: string; muted: boolean }[] } };
		};
		return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === id)!.muted;
	}, callId);
}

test('muted before the emergency call: each far end hears the person exactly when the screen says so', async ({
	page
}) => {
	await openApp(page);
	const [operator, ben, cleo] = [phone('operator'), phone('b1'), phone('c1')];
	const dial = async (number: string) => {
		await page.getByRole('combobox', { name: 'Name or number' }).fill(number);
		await page.locator('.np-call-button').click();
	};
	// By name when the call says it, else by number
	const row = (who: RegExp) => page.getByRole('group', { name: who });
	const [withBen, withCleo] = [/^Call with (Ben Kohl|202)$/, /^Call with (Cleo Brandt|203)$/];
	const take = page
		.getByRole('alertdialog', { name: 'Emergency call' })
		.getByRole('button', { name: 'Take the other call' });
	await dial('202');
	const first = await ben.waitCall();
	const benCall = await newestCallId(page);
	await first.do('answer');
	await expectCallState(page, benCall, 'active');
	await first.do('hears-only', { hz: BROWSER_TONE });
	await page.getByRole('group', { name: 'Call controls' }).getByRole('button', { name: 'Mute' }).click();
	await first.do('hears-silence');

	await dial('112');
	const service = await operator.waitCall();
	await service.do('answer');
	await service.do('hears-only', { hz: BROWSER_TONE });

	// A new call hears the person, whether they answer it or dial it
	const incoming = await cleo.dial('201');
	const ring = page.getByRole('group', { name: 'Second call' });
	await ring.getByRole('button', { name: 'Answer', exact: true }).click();
	await take.click();
	await incoming.do('wait-answered');
	const cleoCall = await newestCallId(page);
	await expectCallState(page, cleoCall, 'active');
	expect(await showsMuted(page, cleoCall)).toBe(false);
	await incoming.do('hears-only', { hz: BROWSER_TONE });
	await row(withCleo).getByRole('button', { name: 'Hang up' }).click();
	await incoming.do('wait-ended');
	await dial('203');
	await take.click();
	const dialled = await cleo.waitCall();
	const again = await newestCallId(page);
	await dialled.do('answer');
	await expectCallState(page, again, 'active');
	expect(await showsMuted(page, again)).toBe(false);
	await dialled.do('hears-only', { hz: BROWSER_TONE });

	// The first call comes back as it was, and says so
	await row(withBen).getByRole('button', { name: 'Resume' }).click();
	await take.click();
	await expectCallState(page, benCall, 'active');
	const mute = row(withBen).getByRole('button', { name: 'Mute' });
	await expect(mute).toHaveAttribute('aria-pressed', 'true');
	await first.do('hears-silence');
	await mute.click();
	await first.do('hears-only', { hz: BROWSER_TONE });
	await service.do('hears-only', { hz: BROWSER_TONE });
});

test('beside an emergency call another one has sound too, and the emergency service hears the person all the time and nobody else', async ({
	page
}, info) => {
	await openApp(page);
	const operator = phone('operator');
	const ben = phone('b1');
	const [operatorTone, benTone] = [await operator.tone(), await ben.tone()];
	expect(new Set([operatorTone, benTone, BROWSER_TONE]).size).toBe(3);

	await page.getByRole('combobox', { name: 'Name or number' }).fill('112');
	await page.locator('.np-call-button').click();
	const service = await operator.waitCall();
	const emergency = await newestCallId(page);
	await service.do('answer');
	await expectCallState(page, emergency, 'active');
	await service.do('hears-only', { hz: BROWSER_TONE });
	await plays(page, emergency, operatorTone);

	const path = await watchPath(page, emergency);
	await service.do('listen');
	const from = Date.now();
	const at: string[] = [];
	/** Notes when a step begins; each lasts, so that a fault in it shows */
	const mark = (what: string) => at.push(`${((Date.now() - from) / 1000).toFixed(1)} s ${what}`);
	const lasts = () => page.waitForTimeout(2000);

	const call = await ben.dial('201');
	const ring = page.getByRole('group', { name: 'Second call' });
	await ring.waitFor();
	mark('the other one rings');
	await lasts();
	await ring.getByRole('button', { name: 'Answer', exact: true }).click();
	mark('the question');
	await lasts();
	await page
		.getByRole('alertdialog', { name: 'Emergency call' })
		.getByRole('button', { name: 'Take the other call' })
		.click();
	await call.do('wait-answered');
	const other = await newestCallId(page);
	await expectCallState(page, other, 'active');
	mark('both calls');
	await call.do('hears-only', { hz: BROWSER_TONE });
	await call.do('listen');
	await plays(page, emergency, operatorTone);
	await plays(page, other, benTone);
	await lasts();
	const beside = await heard(call);

	const row = page.getByRole('group', { name: /^Call with / }).filter({ hasNotText: '112' });
	await row.getByRole('button', { name: 'Mute' }).click();
	mark('the other one muted');
	await call.do('hears-silence');
	await lasts();
	await row.getByRole('button', { name: 'Mute' }).click();
	await call.do('hears-only', { hz: BROWSER_TONE });
	await row.getByRole('button', { name: 'Hold' }).click();
	mark('the other one on hold');
	await expectCallState(page, other, 'held');
	await call.do('hears-other');
	await lasts();
	await row.getByRole('button', { name: 'Resume' }).click();
	mark('the other one back');
	await call.do('hears-only', { hz: BROWSER_TONE });
	await row.getByRole('button', { name: 'Hang up' }).click();
	mark('the other one over');
	await call.do('wait-ended');
	await lasts();
	const all = await heard(service);
	const counts = await path();
	await plays(page, emergency, operatorTone);
	const gaps = all.gaps.map((g) => ({
		...g,
		behind: Math.round(microphoneBehind(all.start + g.at, g.ms, counts))
	}));
	console.warn(info.project.name, JSON.stringify({ service: { ...all, gaps }, other: beside, at }));
	for (const g of gaps)
		for (const c of counts)
			if (c.t - all.start >= g.at - 1000 && c.t - all.start <= g.at + g.ms + 1000)
				console.warn(`gap ${((c.t - all.start) / 1000).toFixed(2)} s ${c.what}`);

	expect(all.others, 'other tones at the emergency service').toEqual({});
	expect(
		gaps.filter((g) => g.ms - g.behind >= LONGEST_GAP_MS),
		`gaps at the emergency service that are not the machine's: ${at.join(', ')}`
	).toEqual([]);
	expect(beside.others, 'other tones at the other caller').toEqual({});
	expect(beside.tone).toBeGreaterThan(0.9);

	await service.do('hangup');
	await expectCallState(page, emergency, 'ended');
});
