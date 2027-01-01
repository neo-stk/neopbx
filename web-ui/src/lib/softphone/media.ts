/**
 * The port between the softphone and the browser's media: the microphone,
 * the list of audio devices, the speaker that plays a call, and the tones
 * the softphone plays itself (ring tone, ringback). `browserMedia()` is
 * the real one; the unit tests use a fake.
 */

import type { AudioDevice, MicrophoneProblem, MicrophoneState } from './types.ts';

export interface AudioOutput {
	/** Plays a call's audio from the far end. */
	play(stream: MediaStream): void;
	/** Moves the output to another speaker ('' for the default). */
	setSink(deviceId: string): Promise<void>;
	stop(): void;
}

export type ToneKind = 'ring' | 'ringback' | 'test';

/** What the browser does with the microphone's sound. */
export interface Processing {
	noiseSuppression: boolean;
	echoCancellation: boolean;
}

export interface Media {
	/** What the browser says about the microphone before anyone asks. */
	permission(): Promise<MicrophoneState>;
	/**
	 * Opens the microphone, with the browser's noise suppression (#671) and
	 * echo cancellation (#785) as the person has them. Rejects with a DOMException: NotAllowedError
	 * (denied), NotFoundError or NotReadableError (unavailable). again
	 * says a call still sends the microphone opened before: Chromium
	 * then gives a new capture the processing of the running one, unless
	 * it is asked for exactly (#2580).
	 */
	microphone(deviceId: string, processing?: Processing, again?: boolean): Promise<MediaStream>;
	devices(): Promise<{ microphones: AudioDevice[]; speakers: AudioDevice[] }>;
	/** Calls fn when devices come or go. Returns the unsubscribe. */
	onDeviceChange(fn: () => void): () => void;
	/** Whether audio elements take setSinkId here. */
	canChooseSpeaker(): boolean;
	output(): AudioOutput;
	/** Plays a tone on a speaker until stop() is called. */
	tone(kind: ToneKind, deviceId: string): { stop(): void };
	/**
	 * A stream with one silent audio track that sends packets, which an
	 * emergency call sends while the microphone is off (P84, P84a): the
	 * call goes out as any call, and the microphone's track takes its
	 * place once it is allowed. stop() ends the track and its audio.
	 */
	silence(): { stream: MediaStream; stop(): void };
	/** A stream of one track: each call sends its own clone of the microphone. */
	streamOf(track: MediaStreamTrack): MediaStream;
	/**
	 * Opens the camera, only on the person's click (#396). Rejects with a
	 * DOMException like microphone().
	 */
	camera(): Promise<MediaStream>;
}

/** A microphone error as the softphone's state. */
export function microphoneState(err: unknown): MicrophoneState {
	const name = (err as { name?: string } | null)?.name ?? '';
	if (name === 'NotAllowedError' || name === 'SecurityError') return 'denied';
	return 'unavailable';
}

/**
 * Why a microphone the browser does not block failed to open: none there
 * (NotFoundError, or a chosen one that is gone) or held by another program
 * (NotReadableError, AbortError); null when it is not known.
 */
export function microphoneProblem(err: unknown): MicrophoneProblem | null {
	const name = (err as { name?: string } | null)?.name ?? '';
	if (name === 'NotFoundError' || name === 'OverconstrainedError') return 'missing';
	if (name === 'NotReadableError' || name === 'AbortError') return 'busy';
	return null;
}

/**
 * The tones, as on-off cadences of one or two frequencies. Ringback is the
 * German one (425 Hz, 1 s on, 4 s off); the ring tone is two short bursts
 * of a two-tone chord, clearly not a phone's own ringback.
 */
export const TONES: Record<ToneKind, { hz: number[]; cadence_ms: number[] }> = {
	ringback: { hz: [425], cadence_ms: [1000, 4000] },
	ring: { hz: [784, 1047], cadence_ms: [400, 200, 400, 2000] },
	test: { hz: [1000], cadence_ms: [600, 400] }
};

/**
 * The ring tones a person can choose (web caller settings). Each is one or
 * two frequencies with a cadence, made with Web Audio like the others.
 */
export const RING_TONES = {
	chord: { hz: [784, 1047], cadence_ms: [400, 200, 400, 2000] },
	classic: { hz: [440, 480], cadence_ms: [2000, 4000] },
	bright: { hz: [1318], cadence_ms: [120, 80, 120, 80, 120, 1500] },
	soft: { hz: [523], cadence_ms: [800, 1600] }
} as const;
export type RingToneId = keyof typeof RING_TONES;
export const RING_TONE_IDS = Object.keys(RING_TONES) as RingToneId[];

/** Chooses the ring tone the softphone plays for incoming calls. */
export function setRingTone(id: string): void {
	const tone = RING_TONES[id as RingToneId] ?? RING_TONES.chord;
	TONES.ring = { hz: [...tone.hz], cadence_ms: [...tone.cadence_ms] };
}

type SinkElement = HTMLAudioElement & { setSinkId?(id: string): Promise<void> };

/** The browser's media. */
/**
 * The devices of one kind that a person can choose, each id once. The
 * browser's own "default" entries are left out: the caller offers the
 * system's default itself. Firefox lists devices with an empty id until the
 * microphone is allowed, and a browser can name one id twice; neither can
 * be chosen, and lists are keyed by id.
 */
export function audioDevices(
	all: readonly Pick<MediaDeviceInfo, 'kind' | 'deviceId' | 'label'>[],
	kind: MediaDeviceKind
): { id: string; label: string }[] {
	const seen = new Set<string>();
	const out: { id: string; label: string }[] = [];
	for (const d of all) {
		if (d.kind !== kind || !d.deviceId || d.deviceId === 'default' || d.deviceId === 'communications')
			continue;
		if (seen.has(d.deviceId)) continue;
		seen.add(d.deviceId);
		out.push({ id: d.deviceId, label: d.label });
	}
	return out;
}

export function browserMedia(): Media {
	let context: AudioContext | null = null;
	const audioContext = () => (context ??= new AudioContext());

	return {
		async permission() {
			try {
				const status = await navigator.permissions?.query({ name: 'microphone' as PermissionName });
				if (status?.state === 'granted') return 'granted';
				if (status?.state === 'denied') return 'denied';
			} catch {
				// Firefox and Safari do not know "microphone" in every version
			}
			return 'unknown';
		},
		async microphone(
			deviceId,
			{ noiseSuppression, echoCancellation } = { noiseSuppression: true, echoCancellation: true },
			again = false
		) {
			const open = (as: (on: boolean) => ConstrainBoolean) =>
				navigator.mediaDevices.getUserMedia({
					audio: {
						...(deviceId ? { deviceId: { exact: deviceId } } : {}),
						echoCancellation: as(echoCancellation),
						noiseSuppression: as(noiseSuppression),
						autoGainControl: true
					},
					video: false
				});
			if (!again) return open((on) => on);
			try {
				return await open((on) => ({ exact: on }));
			} catch (err) {
				// This microphone or browser cannot do it: as close as it can.
				// A chosen microphone that is gone fails here the same way.
				if ((err as { name?: string } | null)?.name !== 'OverconstrainedError') throw err;
				return open((on) => on);
			}
		},
		silence() {
			// Chromium sends no packets from a destination without a
			// source: a constant source at 0 feeds it, so silence is sent
			// from the first moment and a key reaches the far end (P84a).
			// The call's own context, closed with the call.
			const ctx = new AudioContext();
			const source = ctx.createConstantSource();
			source.offset.value = 0;
			const dest = ctx.createMediaStreamDestination();
			source.connect(dest);
			source.start();
			// The call's own click lets the context run. A browser that
			// still holds it suspended (no click on the page yet, as a call
			// from the desktop app's tray) gets it resumed at the next
			// click or key press on the page, until it runs (P84b (1)).
			const resume = () => void ctx.resume().catch(() => undefined);
			const gestures = ['pointerdown', 'keydown', 'touchend'] as const;
			const unlisten = () => {
				for (const g of gestures) window.removeEventListener(g, resume, true);
				ctx.removeEventListener('statechange', onState);
			};
			const onState = () => {
				if (ctx.state !== 'suspended') unlisten();
			};
			resume();
			if (ctx.state === 'suspended') {
				for (const g of gestures) window.addEventListener(g, resume, true);
				ctx.addEventListener('statechange', onState);
			}
			return {
				stream: dest.stream,
				stop() {
					unlisten();
					try {
						source.stop();
					} catch {
						// already stopped
					}
					for (const t of dest.stream.getTracks()) t.stop();
					void ctx.close().catch(() => undefined);
				}
			};
		},
		streamOf(track) {
			return new MediaStream([track]);
		},
		camera() {
			return navigator.mediaDevices.getUserMedia({
				audio: false,
				video: { width: { ideal: 1280 }, height: { ideal: 720 }, facingMode: 'user' }
			});
		},
		async devices() {
			const all = await navigator.mediaDevices.enumerateDevices();
			return { microphones: audioDevices(all, 'audioinput'), speakers: audioDevices(all, 'audiooutput') };
		},
		onDeviceChange(fn) {
			navigator.mediaDevices?.addEventListener('devicechange', fn);
			return () => navigator.mediaDevices?.removeEventListener('devicechange', fn);
		},
		canChooseSpeaker() {
			return typeof HTMLMediaElement !== 'undefined' && 'setSinkId' in HTMLMediaElement.prototype;
		},
		output() {
			const el = new Audio() as SinkElement;
			el.autoplay = true;
			return {
				play(stream) {
					el.srcObject = stream;
					void el.play().catch(() => undefined);
				},
				async setSink(id) {
					if (el.setSinkId) await el.setSinkId(id);
				},
				stop() {
					el.pause();
					el.srcObject = null;
				}
			};
		},
		tone(kind, deviceId) {
			const ctx = audioContext();
			void ctx.resume().catch(() => undefined);
			const spec = TONES[kind];
			const gain = ctx.createGain();
			gain.gain.value = 0;
			const dest = ctx.createMediaStreamDestination();
			gain.connect(dest);
			const oscillators = spec.hz.map((hz) => {
				const o = ctx.createOscillator();
				o.frequency.value = hz;
				o.connect(gain);
				o.start();
				return o;
			});
			const el = new Audio() as SinkElement;
			el.srcObject = dest.stream;
			if (deviceId && el.setSinkId) void el.setSinkId(deviceId).catch(() => undefined);
			void el.play().catch(() => undefined);
			const level = 0.2 / spec.hz.length;
			let step = 0;
			let timer: ReturnType<typeof setTimeout> | null = null;
			const next = () => {
				const on = step % 2 === 0;
				gain.gain.setValueAtTime(on ? level : 0, ctx.currentTime);
				const ms = spec.cadence_ms[step % spec.cadence_ms.length];
				step++;
				timer = setTimeout(next, ms);
			};
			next();
			return {
				stop() {
					if (timer) clearTimeout(timer);
					oscillators.forEach((o) => o.stop());
					gain.disconnect();
					el.pause();
					el.srcObject = null;
				}
			};
		}
	};
}
