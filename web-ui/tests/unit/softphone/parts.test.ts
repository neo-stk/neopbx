import { describe, expect, test } from 'vitest';
import { flushSync } from 'svelte';
import { TONES, microphoneState } from '#lib/softphone/media.ts';
import { CHANNEL_NAME, LOCK_NAME, tabOwner, type OwnerEnv, type OwnerState } from '#lib/softphone/owner.ts';
import { dialTarget } from '#lib/softphone/sip.ts';
import { SoftphoneState } from '#lib/softphone/softphone.svelte.ts';
import { whenPageMayLeave } from '#lib/state/keep-page.ts';
import { rig } from './fakes.ts';

async function settle() {
	for (let i = 0; i < 20; i++) await Promise.resolve();
}

/** Web Locks and BroadcastChannel as one browser with several tabs shares them. */
function browser() {
	let holder: number | null = null;
	const queue: { tab: number; grant: () => void }[] = [];
	const channels: { tab: number; ch: { onmessage: ((e: MessageEvent) => void) | null } }[] = [];
	let nextTab = 0;
	const release = () => {
		holder = null;
		const next = queue.shift();
		next?.grant();
	};
	const env = (): OwnerEnv & { tab: number } => {
		const tab = ++nextTab;
		return {
			tab,
			locks: {
				request(name, opts, cb) {
					expect(name).toBe(LOCK_NAME);
					const run = () => {
						holder = tab;
						return cb({}).finally(release);
					};
					if (holder === null) return run();
					if (opts.ifAvailable) return cb(null);
					return new Promise<void>((resolve, reject) => {
						const entry = { tab, grant: () => void run().then(resolve, reject) };
						queue.push(entry);
						opts.signal?.addEventListener('abort', () => {
							const i = queue.indexOf(entry);
							if (i >= 0) queue.splice(i, 1);
							reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
						});
					});
				}
			},
			channel(name) {
				expect(name).toBe(CHANNEL_NAME);
				const ch = {
					onmessage: null as ((e: MessageEvent) => void) | null,
					postMessage(m: unknown) {
						for (const o of channels) if (o.tab !== tab) o.ch.onmessage?.({ data: m } as MessageEvent);
					},
					close() {}
				};
				channels.push({ tab, ch });
				return ch;
			}
		};
	};
	return { env };
}

describe('one owner across tabs', () => {
	test('the first tab owns it, the second waits and gets it when the first lets go', async () => {
		const b = browser();
		const one = tabOwner(b.env());
		const two = tabOwner(b.env());
		const seen: OwnerState[] = [];
		two.onChange((s) => seen.push(s));
		await one.claim();
		expect(one.state).toBe('owner');
		let got = false;
		void two.claim().then(() => (got = true));
		await settle();
		expect(two.state).toBe('elsewhere');
		expect(got).toBe(false);
		one.release();
		await settle();
		expect(two.state).toBe('owner');
		expect(got).toBe(true);
		expect(seen).toEqual(['elsewhere', 'owner']);
	});

	test('a take-over request moves the phone only when the owner agrees', async () => {
		const b = browser();
		const one = tabOwner(b.env());
		const two = tabOwner(b.env());
		await one.claim();
		void two.claim();
		await settle();
		let agree = false;
		one.onTakeOverRequest = () => agree;
		two.takeOver();
		await settle();
		expect(one.state).toBe('owner');
		agree = true;
		two.takeOver();
		await settle();
		expect(two.state).toBe('owner');
		expect(one.state).toBe('elsewhere');
	});

	test.each([
		['free', {}],
		['held by another tab', null]
	])('a claim given up before the browser answered takes no lock (%s)', async (_, lock) => {
		const asks: (() => Promise<void>)[] = [];
		const owner = tabOwner({
			locks: { request: (_name, _opts, cb) => new Promise((done) => asks.push(() => cb(lock).then(done))) },
			channel: () => null
		});
		void owner.claim();
		owner.release();
		let free = false;
		void asks[0]!().then(() => (free = true));
		await settle();
		expect([owner.state, free, asks.length]).toEqual(['none', true, 1]);
	});

	test('without Web Locks every tab owns its phone', async () => {
		const owner = tabOwner({ locks: null, channel: () => null });
		await owner.claim();
		expect(owner.state).toBe('owner');
	});
});

describe('dial targets', () => {
	test.each([
		['202', '202'],
		['+49 30 23125 100', '+493023125100'],
		['(030) 23125-100', '03023125100'],
		['*21#', '*21#']
	])('%s dials %s', (input, out) => expect(dialTarget(input)).toBe(out));

	test.each(['', 'sip:evil@example.com', '20a', '1+2', '+'.repeat(2), '1'.repeat(33)])(
		'%s is no number',
		(input) => expect(dialTarget(input)).toBeNull()
	);
});

describe('media', () => {
	test('a microphone error is denied or unavailable', () => {
		expect(microphoneState({ name: 'NotAllowedError' })).toBe('denied');
		expect(microphoneState({ name: 'SecurityError' })).toBe('denied');
		expect(microphoneState({ name: 'NotFoundError' })).toBe('unavailable');
		expect(microphoneState({ name: 'NotReadableError' })).toBe('unavailable');
		expect(microphoneState(null)).toBe('unavailable');
	});

	test('ringback is the German one and the ring tone is no phone farm tone', () => {
		expect(TONES.ringback).toEqual({ hz: [425], cadence_ms: [1000, 4000] });
		for (const hz of TONES.ring.hz)
			expect([1550, 1700, 1900, 2000, 2200, 2500, 2700, 2800]).not.toContain(hz);
	});
});

describe('the Svelte state', () => {
	test('follows the softphone and stops it', async () => {
		const r = rig();
		const st = new SoftphoneState(r.deps);
		expect(st.snapshot.registration).toBe('off');
		st.start();
		await settle();
		r.ua().up();
		flushSync();
		expect(st.snapshot.registration).toBe('registered');
		const s = r.ua().ring('203', 'Cleo');
		flushSync();
		expect(st.ringing.map((c) => c.id)).toEqual([s.id]);
		expect(st.currentCall).toBeNull();
		await st.phone.answer(s.id);
		flushSync();
		expect(st.currentCall?.id).toBe(s.id);
		st.destroy();
		expect(r.ua().stopped).toBe(true);
		expect(st.snapshot.calls[0]?.state).toBe('ended');
	});

	test('the browser asks before the page goes with an emergency call, and lets it go after it (#2840)', async () => {
		const asks = () => !dispatchEvent(new Event('beforeunload', { cancelable: true }));
		const r = rig();
		const st = new SoftphoneState(r.deps);
		st.start();
		await settle();
		r.ua().up();
		await st.phone.call('202');
		expect(asks()).toBe(false);
		const emergency = await st.phone.call('112');
		expect(asks()).toBe(true);
		let asked: boolean | null = null;
		whenPageMayLeave(() => (asked = asks()));
		expect(asked).toBeNull();
		st.phone.hangup(emergency);
		expect(asked).toBe(false);
		st.destroy();
	});
});
