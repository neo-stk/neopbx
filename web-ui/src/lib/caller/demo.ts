/**
 * The caller's demo line, only in builds with the component kit
 * (NEOPBX_KIT=1): /phone?demo=<scenario> starts the real softphone on a
 * stand-in SIP library, so the screens, the screenshots and the browser
 * tests see every call state without Asterisk. The softphone, the caller
 * and the pages are the real ones; only the far end is played from here.
 * The page exposes it as window.neopbxDemo: the sessions and what the
 * softphone asked of each (answer, hold, refer, keys).
 *
 * Scenarios: idle, incoming, active, hold, waiting, two, weak,
 * reconnecting. Any other name is idle.
 */

import type { Media, ToneKind } from '#lib/softphone/media.ts';
import type { OwnerState, TabOwner } from '#lib/softphone/owner.ts';
import type { SessionEvents, SipConfig, SipSession, SipUA, UAEvents } from '#lib/softphone/sip.ts';
import type { Softphone, SoftphoneDeps } from '#lib/softphone/softphone.ts';
import type { CallSnapshot, Party } from '#lib/softphone/types.ts';

type Listeners<E> = { [K in keyof E]?: E[K] };

class DemoTrack {
	kind = 'audio';
	enabled = true;
	readyState: 'live' | 'ended' = 'live';
	label = 'Demo microphone';
	stop() {
		this.readyState = 'ended';
	}
	clone() {
		return new DemoTrack();
	}
}

class DemoStream {
	readonly tracks = [new DemoTrack()];
	getAudioTracks() {
		return this.tracks;
	}
	getTracks() {
		return this.tracks;
	}
}

let nextId = 0;

/** A call of the demo line; `did` lists what the softphone asked of it */
export class DemoSession implements SipSession {
	readonly id = `demo${++nextId}`;
	readonly takeId: string | null = null;
	readonly callBack = false;
	readonly did: string[] = [];
	referred: string | null = null;
	dtmf = '';
	/** What getStats answers: loss in percent and round trip in seconds */
	stats = { lost: 0, rtt: 0.04 };
	private rx = 0;
	private lost = 0;
	private bytes = 0;
	private responses = 0;
	private on_: Listeners<SessionEvents> = {};

	constructor(
		readonly direction: 'incoming' | 'outgoing',
		readonly remote: Party
	) {}

	answer() {
		this.did.push('answer');
		setTimeout(() => {
			this.emit('accepted');
			this.emit('confirmed');
		}, 50);
	}
	setMuted() {
		// The demo sends no audio
	}
	hangup() {
		this.did.push('hangup');
	}
	decline() {
		this.did.push('decline');
	}
	hold() {
		this.did.push('hold');
	}
	unhold() {
		this.did.push('unhold');
	}
	sendDTMF(tones: string) {
		this.dtmf += tones;
	}
	refer(target: string) {
		this.referred = target;
		this.did.push('refer');
	}
	renegotiate(): boolean {
		this.did.push('renegotiate');
		return true;
	}
	setRelayOnly() {
		this.did.push('relay-only');
	}
	async replaceTrack() {
		this.did.push('replace-track');
	}
	/** The stand-in call takes the camera like a real one between two web devices */
	async setVideo(track: MediaStreamTrack | null) {
		this.did.push(track ? 'video-on' : 'video-off');
		return true;
	}
	peerConnection() {
		return {
			iceConnectionState: 'connected',
			getStats: async () => {
				const step = 100;
				const stepLost = Math.min(step, Math.max(0, this.stats.lost));
				const stepRx = step - stepLost;
				this.rx += stepRx;
				this.lost += stepLost;
				this.bytes += stepRx * 160;
				this.responses += 1;
				return new Map<string, Record<string, unknown>>([
					[
						'in',
						{
							id: 'in',
							type: 'inbound-rtp',
							kind: 'audio',
							packetsLost: this.lost,
							packetsReceived: this.rx,
							bytesReceived: this.bytes,
							jitter: 0.004
						}
					],
					[
						'pair',
						{
							id: 'pair',
							type: 'candidate-pair',
							state: 'succeeded',
							nominated: true,
							currentRoundTripTime: this.stats.rtt,
							responsesReceived: this.responses,
							bytesReceived: this.bytes
						}
					]
				]);
			}
		} as unknown as RTCPeerConnection;
	}
	on<K extends keyof SessionEvents>(event: K, fn: SessionEvents[K]) {
		this.on_[event] = fn;
	}
	emit<K extends keyof SessionEvents>(event: K, ...args: Parameters<SessionEvents[K]>) {
		(this.on_[event] as ((...a: unknown[]) => void) | undefined)?.(...args);
	}
	/** The far end answers our call */
	pickUp() {
		this.emit('progress', false);
		this.emit('accepted');
		this.emit('confirmed');
	}
}

export class DemoUA implements SipUA {
	sessions: DemoSession[] = [];
	private on_: Listeners<UAEvents> = {};

	constructor(readonly config: SipConfig) {}
	start() {
		setTimeout(() => {
			this.emit('connected');
			this.emit('registered');
		}, 10);
	}
	detach() {}
	stop() {}
	register() {}
	setPassword() {}
	reconnect() {}
	connectNow() {}
	leave() {}
	waitingHangups() {
		return 0;
	}
	async settled() {}
	call(target: string): SipSession {
		const s = new DemoSession('outgoing', { number: target, name: '' });
		this.sessions.push(s);
		// The far end rings, then answers
		setTimeout(() => s.emit('progress', false), 100);
		setTimeout(() => s.pickUp(), 600);
		return s;
	}
	on<K extends keyof UAEvents>(event: K, fn: UAEvents[K]) {
		this.on_[event] = fn;
	}
	emit<K extends keyof UAEvents>(event: K, ...args: Parameters<UAEvents[K]>) {
		(this.on_[event] as ((...a: unknown[]) => void) | undefined)?.(...args);
	}
	/** A call comes in */
	ring(number: string, name: string): DemoSession {
		const s = new DemoSession('incoming', { number, name });
		this.sessions.push(s);
		this.emit('incoming', s);
		return s;
	}
}

class DemoMedia implements Media {
	async permission() {
		return 'granted' as const;
	}
	async microphone() {
		return new DemoStream() as unknown as MediaStream;
	}
	silence() {
		return { stream: new DemoStream() as unknown as MediaStream, stop: () => undefined };
	}
	streamOf() {
		return new DemoStream() as unknown as MediaStream;
	}
	/** The stand-in camera: the real one where the browser lets the page have it */
	camera() {
		return navigator.mediaDevices.getUserMedia({ audio: false, video: true });
	}
	async devices() {
		return {
			microphones: [
				{ id: 'demo-mic-1', label: 'Jabra Evolve2 65' },
				{ id: 'demo-mic-2', label: 'Built-in microphone' }
			],
			speakers: [
				{ id: 'demo-spk-1', label: 'Jabra Evolve2 65' },
				{ id: 'demo-spk-2', label: 'Built-in speakers' }
			]
		};
	}
	onDeviceChange() {
		return () => undefined;
	}
	canChooseSpeaker() {
		return true;
	}
	output() {
		return { play() {}, async setSink() {}, mute() {}, stop() {} };
	}
	tone(_kind: ToneKind) {
		return { stop() {} };
	}
}

class DemoOwner implements TabOwner {
	state: OwnerState = 'none';
	onTakeOverRequest: (() => boolean) | null = null;
	private fns = new Set<(s: OwnerState) => void>();
	claim() {
		this.state = 'owner';
		for (const f of this.fns) f('owner');
		return Promise.resolve();
	}
	release() {
		this.state = 'none';
	}
	takeOver() {}
	onChange(fn: (s: OwnerState) => void) {
		this.fns.add(fn);
		return () => this.fns.delete(fn);
	}
}

export interface Demo {
	deps: SoftphoneDeps;
	ua(): DemoUA;
	/** Plays a scenario on the softphone started with `deps` */
	play(scenario: string, phone: Softphone): Promise<void>;
	/** Stand-in for Send to voicemail on a ringing demo call */
	voicemail(call: CallSnapshot): Promise<void>;
	/** Stand-in for Reply with a message on a ringing demo call */
	reply(call: CallSnapshot, body: string): Promise<void>;
}

/** An invented caller from the reserved Berlin range */
export const DEMO_CALLER = { number: '+493023125417', name: 'Nordlicht Bäckerei' };
export const DEMO_SECOND = { number: '+493023125234', name: 'Praxis Dr. Albrecht' };

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** The demo line, with the extension and name of the signed-in person */
export function demoLine(extension: string, displayName: string): Demo {
	let ua: DemoUA | null = null;
	const deps: SoftphoneDeps = {
		credentials: async () => ({
			device_id: 'demo',
			device_name: 'Demo browser',
			client_kind: 'web',
			username: 'dev-demo',
			password: 'demo',
			extension,
			display_name: displayName,
			domain: 'demo.invalid',
			socket_path: '/ws/sip',
			expires_at: new Date(Date.now() + 12 * 3600_000).toISOString()
		}),
		createUA: (config) => (ua = new DemoUA(config)),
		media: new DemoMedia(),
		owner: new DemoOwner(),
		socketBase: 'wss://demo.invalid',
		onNetworkChange: () => () => undefined,
		supported: () => true,
		recoverMs: 3_600_000,
		qualityEveryMs: 1000
	};
	const line = (): DemoUA => {
		if (!ua) throw new Error('demo: not started');
		return ua;
	};
	return {
		deps,
		ua: line,
		async voicemail(call) {
			const s = line().sessions.find((x) => x.id === call.id);
			if (!s) return;
			s.did.push('voicemail');
			s.emit('ended', { by: 'local', status: 0, cause: 'rejected' });
		},
		async reply(call, body) {
			const s = line().sessions.find((x) => x.id === call.id);
			if (!s) return;
			s.did.push(`reply:${body}`);
			s.emit('ended', { by: 'local', status: 0, cause: 'rejected' });
		},
		async play(scenario, phone) {
			for (let i = 0; i < 500 && phone.snapshot().registration !== 'registered'; i++) await wait(20);
			const u = line();
			if (!scenario || scenario === 'idle') return;
			const first = u.ring(DEMO_CALLER.number, DEMO_CALLER.name);
			if (scenario === 'incoming') return;
			await phone.answer(first.id);
			await wait(150);
			if (scenario === 'hold') phone.hold(first.id);
			if (scenario === 'weak') first.stats = { lost: 9, rtt: 0.05 };
			if (scenario === 'reconnecting') u.emit('disconnected', 1006);
			if (scenario === 'waiting' || scenario === 'two') {
				const second = u.ring(DEMO_SECOND.number, DEMO_SECOND.name);
				if (scenario === 'two') {
					await wait(100);
					await phone.answer(second.id);
				}
			}
		}
	};
}
