import { describe, expect, it, vi } from 'vitest';
import { audioDevices, browserMedia } from '#lib/softphone/media.ts';

const d = (kind: MediaDeviceKind, deviceId: string, label = '') => ({ kind, deviceId, label });

describe('audioDevices', () => {
	it('leaves out devices without an id, as Firefox lists them before the microphone is allowed', () => {
		const all = [d('audioinput', ''), d('audioinput', ''), d('audiooutput', '')];
		expect(audioDevices(all, 'audioinput')).toEqual([]);
		expect(audioDevices(all, 'audiooutput')).toEqual([]);
	});

	it('names each id once, so a list keyed by id never holds a key twice', () => {
		const all = [
			d('audioinput', 'a', 'Headset'),
			d('audioinput', 'a', 'Headset'),
			d('audioinput', 'b', 'Webcam')
		];
		const got = audioDevices(all, 'audioinput');
		expect(got).toEqual([
			{ id: 'a', label: 'Headset' },
			{ id: 'b', label: 'Webcam' }
		]);
		expect(new Set(got.map((x) => x.id)).size).toBe(got.length);
	});

	it("keeps the kinds apart and drops the browser's own default entries", () => {
		const all = [
			d('audioinput', 'default', 'Default'),
			d('audioinput', 'communications', 'Communications'),
			d('audioinput', 'mic', 'Microphone'),
			d('audiooutput', 'out', 'Speakers'),
			d('videoinput', 'cam', 'Camera')
		];
		expect(audioDevices(all, 'audioinput')).toEqual([{ id: 'mic', label: 'Microphone' }]);
		expect(audioDevices(all, 'audiooutput')).toEqual([{ id: 'out', label: 'Speakers' }]);
	});
});

describe('whether every microphone opens without a question', () => {
	it.each([
		[
			'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36',
			'granted'
		],
		// It says so from the first answer on and asks for the next microphone
		['Mozilla/5.0 (X11; Linux x86_64; rv:162.0) Gecko/20100101 Firefox/162.0', 'some']
	])('%s: %s', async (userAgent, says) => {
		vi.stubGlobal('navigator', { userAgent, permissions: { query: async () => ({ state: 'granted' }) } });
		expect(await browserMedia().permission()).toBe(says);
		vi.unstubAllGlobals();
	});
});

describe('the silent track of an emergency call', () => {
	/** An AudioContext held suspended until a click lets it run, as Chromium's autoplay policy does. */
	class HeldContext extends EventTarget {
		static made: HeldContext[] = [];
		state: AudioContextState = 'suspended';
		allowed = false;
		resumes = 0;
		constructor() {
			super();
			HeldContext.made.push(this);
		}
		createConstantSource() {
			return { offset: { value: 1 }, connect() {}, start() {}, stop() {} };
		}
		createMediaStreamDestination() {
			return { stream: { getTracks: () => [] } };
		}
		async resume() {
			this.resumes++;
			if (this.allowed && this.state === 'suspended') {
				this.state = 'running';
				this.dispatchEvent(new Event('statechange'));
			}
		}
		async close() {
			this.state = 'closed';
		}
	}

	it('runs at the next click on the page when the browser held it suspended (P84b (1))', async () => {
		const real = globalThis.AudioContext;
		globalThis.AudioContext = HeldContext as unknown as typeof AudioContext;
		try {
			const s = browserMedia().silence();
			const ctx = HeldContext.made.at(-1)!;
			expect(ctx.state).toBe('suspended');
			// A key pressed before the browser allows it: still held, still listening
			window.dispatchEvent(new KeyboardEvent('keydown'));
			expect(ctx.state).toBe('suspended');
			ctx.allowed = true;
			window.dispatchEvent(new Event('pointerdown'));
			await Promise.resolve();
			expect(ctx.state).toBe('running');
			// Running: later clicks leave it alone
			const n = ctx.resumes;
			window.dispatchEvent(new Event('pointerdown'));
			expect(ctx.resumes).toBe(n);
			s.stop();
			expect(ctx.state).toBe('closed');
		} finally {
			globalThis.AudioContext = real;
		}
	});

	it('stops listening when the call ends while it is held', () => {
		const real = globalThis.AudioContext;
		globalThis.AudioContext = HeldContext as unknown as typeof AudioContext;
		try {
			const s = browserMedia().silence();
			const ctx = HeldContext.made.at(-1)!;
			s.stop();
			const n = ctx.resumes;
			window.dispatchEvent(new Event('pointerdown'));
			expect(ctx.resumes).toBe(n);
		} finally {
			globalThis.AudioContext = real;
		}
	});
});

describe('the microphone opened again during a call (#2580)', () => {
	const asked: unknown[] = [];
	const open = async (refuse: string | null, again: boolean) => {
		asked.length = 0;
		const real = Object.getOwnPropertyDescriptor(navigator, 'mediaDevices');
		Object.defineProperty(navigator, 'mediaDevices', {
			configurable: true,
			value: {
				getUserMedia: async (c: { audio: { noiseSuppression: unknown } }) => {
					asked.push(c.audio.noiseSuppression);
					if (refuse && asked.length === 1) throw Object.assign(new Error(refuse), { name: refuse });
					return {};
				}
			}
		});
		try {
			await browserMedia().microphone('', false, again);
		} finally {
			if (real) Object.defineProperty(navigator, 'mediaDevices', real);
			else delete (navigator as { mediaDevices?: unknown }).mediaDevices;
		}
	};

	it('asks for the processing exactly, and plainly when the browser cannot', async () => {
		await open(null, false);
		expect(asked).toEqual([false]);
		await open(null, true);
		expect(asked).toEqual([{ exact: false }]);
		await open('OverconstrainedError', true);
		expect(asked).toEqual([{ exact: false }, false]);
	});

	it('does not ask twice for a microphone the browser denies', async () => {
		await expect(open('NotAllowedError', true)).rejects.toMatchObject({ name: 'NotAllowedError' });
		expect(asked).toHaveLength(1);
	});
});
