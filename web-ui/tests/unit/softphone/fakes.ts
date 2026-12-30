/**
 * Fakes of the softphone's ports: the SIP library, the browser's media and
 * the tab lock. Each records what the softphone asked for and lets the
 * test play the other side's events.
 */

import type { AudioOutput, Media, ToneKind } from '#lib/softphone/media.ts';
import type { OwnerState, TabOwner } from '#lib/softphone/owner.ts';
import type { SessionEvents, SipConfig, SipSession, SipUA, UAEvents } from '#lib/softphone/sip.ts';
import type { Credentials, SoftphoneDeps } from '#lib/softphone/softphone.ts';
import type { AudioDevice, MicrophoneState, Party } from '#lib/softphone/types.ts';

type Listeners<E> = { [K in keyof E]?: E[K] };

let nextSession = 0;

export class FakeTrack {
	kind = 'audio';
	enabled = true;
	readyState: 'live' | 'ended' = 'live';
	readonly label: string;
	private endedListeners: (() => void)[] = [];
	constructor(label = 'mic') {
		this.label = label;
	}
	getSettings() {
		return { deviceId: this.label === 'default' ? '' : this.label };
	}
	stop() {
		this.readyState = 'ended';
	}
	/** Simulates the hardware disappearing: ends the track and fires the browser's ended event. */
	unplug() {
		if (this.readyState === 'ended') return;
		this.readyState = 'ended';
		for (const fn of [...this.endedListeners]) fn();
	}
	addEventListener(type: string, fn: () => void) {
		if (type === 'ended') this.endedListeners.push(fn);
	}
	removeEventListener(type: string, fn: () => void) {
		if (type === 'ended') this.endedListeners = this.endedListeners.filter((f) => f !== fn);
	}
	clones: FakeTrack[] = [];
	clone() {
		const t = new FakeTrack(`${this.label}+`);
		t.enabled = this.enabled;
		this.clones.push(t);
		return t;
	}
}

export class FakeStream {
	readonly tracks: FakeTrack[];
	constructor(label = 'mic', track?: FakeTrack) {
		this.tracks = [track ?? new FakeTrack(label)];
	}
	getAudioTracks() {
		return this.tracks;
	}
	getTracks() {
		return this.tracks;
	}
}

/** A peer connection whose statistics the test sets. */
export class FakePC {
	iceConnectionState = 'connected';
	connectionState = 'connected';
	signalingState = 'stable';
	/** The inbound audio counters the next getStats() reports. */
	inbound: Record<string, unknown> = { packetsReceived: 0, packetsLost: 0 };
	pair: Record<string, unknown> = { currentRoundTripTime: 0.02, responsesReceived: 0, bytesReceived: 0 };
	async getStats() {
		return new Map<string, Record<string, unknown>>([
			['in', { id: 'in', type: 'inbound-rtp', kind: 'audio', codecId: 'c', ...this.inbound }],
			['c', { id: 'c', type: 'codec', mimeType: 'audio/opus' }],
			['p', { id: 'p', type: 'candidate-pair', nominated: true, state: 'succeeded', ...this.pair }]
		]);
	}
	/** Audio arrives: n more packets (and their bytes and samples, also counted on the selected pair). */
	receive(n: number, lost = 0, concealedSamples = 0) {
		const add = (k: string, v: number) =>
			(this.inbound[k] = ((this.inbound[k] as number | undefined) ?? 0) + v);
		add('packetsReceived', n);
		add('packetsLost', lost);
		add('bytesReceived', n * 80);
		add('totalSamplesReceived', (n + lost) * 960);
		add('concealedSamples', concealedSamples);
		this.receiveTransport(n * 80);
	}
	/** A STUN consent response arrives on the selected candidate pair (no audio packet needed). */
	consent(n = 1) {
		this.pair.responsesReceived = ((this.pair.responsesReceived as number | undefined) ?? 0) + n;
	}
	/** Transport bytes arrive on the selected candidate pair (such as RTCP without audio). */
	receiveTransport(bytes: number) {
		this.pair.bytesReceived = ((this.pair.bytesReceived as number | undefined) ?? 0) + bytes;
	}
}

export class FakeSession implements SipSession {
	readonly id: string;
	readonly direction: 'incoming' | 'outgoing';
	readonly remote: Party;
	readonly takeId: string | null;
	callBack = false;
	readonly did: string[] = [];
	answeredWith: unknown = null;
	referred: { target: string; replaces?: SipSession } | null = null;
	dtmf: string[] = [];
	tracks: unknown[] = [];
	pc: FakePC | null = null;
	/** What the next renegotiate() answers: false while another re-INVITE is under way. */
	canRenegotiate = true;
	relayOnly = false;
	private on_: Listeners<SessionEvents> = {};

	constructor(direction: 'incoming' | 'outgoing', remote: Party, takeId: string | null = null) {
		this.id = `s${++nextSession}`;
		this.direction = direction;
		this.remote = remote;
		this.takeId = takeId;
	}

	answer(stream: MediaStream) {
		this.did.push('answer');
		this.answeredWith = stream;
	}
	/** Called with each thing the session is told to do, as it happens. */
	onDid: ((what: string) => void) | null = null;
	/** Whether hangup() and decline() report the end at once, as JsSIP does: a local end. */
	reportsEnd = true;
	private ended = false;
	hangup() {
		this.did.push('hangup');
		this.onDid?.('hangup');
		this.endHere('terminated');
	}
	decline() {
		this.did.push('decline');
		this.onDid?.('decline');
		this.endHere('rejected');
	}
	private endHere(cause: string) {
		if (!this.reportsEnd || this.ended) return;
		this.ended = true;
		this.emit('ended', { by: 'local', status: 0, cause });
	}
	hold() {
		this.did.push('hold');
	}
	unhold() {
		this.did.push('unhold');
	}
	sendDTMF(tones: string) {
		this.dtmf.push(tones);
	}
	refer(target: string, replaces?: SipSession) {
		this.referred = { target, replaces };
	}
	renegotiate() {
		if (!this.canRenegotiate) return false;
		this.did.push('renegotiate');
		return true;
	}
	setRelayOnly() {
		this.relayOnly = true;
	}
	async replaceTrack(track: MediaStreamTrack) {
		this.tracks.push(track);
	}
	/** The camera tracks setVideo was given, null for off */
	video: (MediaStreamTrack | null)[] = [];
	/** What setVideo answers: false for a call without a video line */
	videoLine = true;
	async setVideo(track: MediaStreamTrack | null) {
		if (!this.videoLine) return false;
		this.video.push(track);
		return true;
	}
	/** What setMuted was told, in order */
	mutes: boolean[] = [];
	setMuted(muted: boolean) {
		this.mutes.push(muted);
	}
	peerConnection() {
		return this.pc as unknown as RTCPeerConnection | null;
	}
	on<K extends keyof SessionEvents>(event: K, fn: SessionEvents[K]) {
		this.on_[event] = fn;
	}
	/** Plays an event of the far side or the library. */
	emit<K extends keyof SessionEvents>(event: K, ...args: Parameters<SessionEvents[K]>) {
		(this.on_[event] as ((...a: unknown[]) => void) | undefined)?.(...args);
	}
}

export class FakeUA implements SipUA {
	readonly config: SipConfig;
	started = false;
	stopped = false;
	registers = 0;
	reconnects = 0;
	connectNows = 0;
	passwords: string[] = [];
	sessions: FakeSession[] = [];
	private on_: Listeners<UAEvents> = {};

	constructor(config: SipConfig) {
		this.config = config;
	}
	start() {
		this.started = true;
	}
	stop() {
		this.stopped = true;
	}
	detached = false;
	detach() {
		this.detached = true;
	}
	register() {
		this.registers++;
	}
	setPassword(password: string) {
		this.passwords.push(password);
	}
	reconnect() {
		this.reconnects++;
	}
	connectNow() {
		this.connectNows++;
	}
	/** How often the page said it leaves. */
	leaves = 0;
	leave() {
		this.leaves++;
	}
	/** What waitingHangups() answers: hang-ups the socket holds. */
	hangupsWaiting = 0;
	waitingHangups() {
		return this.hangupsWaiting;
	}
	/** Whether settled() waits: a CANCEL or BYE is still without its answer. */
	unsettled = false;
	private settledWaiters: (() => void)[] = [];
	settled() {
		if (!this.unsettled) return Promise.resolve();
		return new Promise<void>((resolve) => this.settledWaiters.push(resolve));
	}
	/** The answers to what the UA sent came. */
	settle() {
		this.unsettled = false;
		for (const fn of this.settledWaiters.splice(0)) fn();
	}
	/** The stream each call went out with */
	streams: MediaStream[] = [];
	/** The INVITE headers each call went out with */
	headers: (string[] | undefined)[] = [];
	call(target: string, stream: MediaStream, headers?: string[]): SipSession {
		const s = new FakeSession('outgoing', { number: target, name: '' });
		this.sessions.push(s);
		this.streams.push(stream);
		this.headers.push(headers);
		return s;
	}
	on<K extends keyof UAEvents>(event: K, fn: UAEvents[K]) {
		this.on_[event] = fn;
	}
	emit<K extends keyof UAEvents>(event: K, ...args: Parameters<UAEvents[K]>) {
		(this.on_[event] as ((...a: unknown[]) => void) | undefined)?.(...args);
	}
	/** Connected and registered at once. */
	up() {
		this.emit('connected');
		this.emit('registered');
	}
	/** A call comes in that the engine marked as a take of call `take`. */
	ringWith(take: string): FakeSession {
		const s = new FakeSession('incoming', { number: '202', name: 'Ben Kohl' }, take);
		this.sessions.push(s);
		this.emit('incoming', s);
		return s;
	}
	/** A call comes in. */
	ring(number = '202', name = 'Ben Kohl', callBack = false): FakeSession {
		const s = new FakeSession('incoming', { number, name });
		s.callBack = callBack;
		this.sessions.push(s);
		this.emit('incoming', s);
		return s;
	}
}

export class FakeOutput implements AudioOutput {
	played: unknown[] = [];
	sinks: string[] = [];
	stopped = false;
	play(stream: MediaStream) {
		this.played.push(stream);
	}
	async setSink(id: string) {
		this.sinks.push(id);
	}
	muted = false;
	mute(on: boolean) {
		this.muted = on;
	}
	stop() {
		this.stopped = true;
	}
}

export class FakeMedia implements Media {
	permissionState: MicrophoneState | 'some' = 'unknown';
	/** What the next microphone() does: a stream, or an error name. */
	next: 'ok' | 'NotAllowedError' | 'NotFoundError' | 'pending' = 'ok';
	/** The microphone() calls left pending (next 'pending'): settle them with allow() or deny() */
	private waiting: { resolve: (s: MediaStream) => void; reject: (e: unknown) => void; deviceId: string }[] =
		[];
	/** The browser allows the pending microphone requests now. */
	allow() {
		for (const w of this.waiting.splice(0)) {
			const stream = new FakeStream(w.deviceId || 'default');
			this.opened.push({ deviceId: w.deviceId, stream });
			w.resolve(stream as unknown as MediaStream);
		}
	}
	/** The browser refuses the pending microphone requests now. */
	deny() {
		for (const w of this.waiting.splice(0))
			w.reject(Object.assign(new Error('NotAllowedError'), { name: 'NotAllowedError' }));
	}
	opened: { deviceId: string; stream: FakeStream; noiseSuppression?: boolean; again?: boolean }[] = [];
	outputs: FakeOutput[] = [];
	tones: { kind: ToneKind; deviceId: string; stopped: boolean; volume?: number }[] = [];
	deviceListeners: (() => void)[] = [];
	speakerChoice = true;

	async permission() {
		return this.permissionState;
	}
	streamOf(track: MediaStreamTrack) {
		return new FakeStream('own', track as unknown as FakeTrack) as unknown as MediaStream;
	}
	/** What the next camera() does: open it, or fail with that DOMException name */
	nextCamera: 'ok' | 'NotAllowedError' | 'NotFoundError' = 'ok';
	cameras: FakeTrack[] = [];
	async camera() {
		if (this.nextCamera !== 'ok') throw Object.assign(new Error(this.nextCamera), { name: this.nextCamera });
		const t = new FakeTrack('camera');
		t.kind = 'video';
		this.cameras.push(t);
		return { getVideoTracks: () => [t], getTracks: () => [t] } as unknown as MediaStream;
	}
	/** Microphones that fail to open, and ones that never answer */
	broken = new Set<string>();
	/** Microphones the person refuses */
	refused = new Set<string>();
	hanging = new Set<string>();
	/** Microphones that take this many milliseconds */
	slow = new Map<string, number>();
	/** Every microphone asked for, whatever came of it */
	asked: string[] = [];
	async microphone(deviceId: string, noiseSuppression?: boolean, again?: boolean) {
		this.asked.push(deviceId);
		const ms = this.slow.get(deviceId);
		if (ms) await new Promise((r) => setTimeout(r, ms));
		if (this.refused.has(deviceId))
			throw Object.assign(new Error('NotAllowedError'), { name: 'NotAllowedError' });
		if (this.hanging.has(deviceId)) return new Promise<MediaStream>(() => undefined);
		if (this.broken.has(deviceId)) throw Object.assign(new Error('gone'), { name: 'NotReadableError' });
		if (this.next === 'pending')
			return new Promise<MediaStream>((resolve, reject) => this.waiting.push({ resolve, reject, deviceId }));
		if (this.next !== 'ok') throw Object.assign(new Error(this.next), { name: this.next });
		const stream = new FakeStream(deviceId || 'default');
		this.opened.push({ deviceId, stream, noiseSuppression, again });
		return stream as unknown as MediaStream;
	}
	silences: { stream: FakeStream; stopped: boolean }[] = [];
	silence() {
		const entry = { stream: new FakeStream('silence'), stopped: false };
		this.silences.push(entry);
		return {
			stream: entry.stream as unknown as MediaStream,
			stop: () => {
				entry.stopped = true;
			}
		};
	}
	/** What is plugged in now; plug() changes it and tells the phone */
	list: { microphones: AudioDevice[]; speakers: AudioDevice[]; defaults?: string } = {
		microphones: [{ id: 'mic-2', label: 'Headset' }],
		speakers: [{ id: 'spk-2', label: 'Headset' }]
	};
	async devices() {
		return this.list;
	}
	plug(list: Partial<FakeMedia['list']>) {
		this.list = { ...this.list, ...list };
		for (const fn of this.deviceListeners) fn();
	}
	onDeviceChange(fn: () => void) {
		this.deviceListeners.push(fn);
		return () => (this.deviceListeners = this.deviceListeners.filter((f) => f !== fn));
	}
	canChooseSpeaker() {
		return this.speakerChoice;
	}
	output() {
		const o = new FakeOutput();
		this.outputs.push(o);
		return o;
	}
	tone(kind: ToneKind, deviceId: string, volume?: number) {
		const t = { kind, deviceId, stopped: false, volume };
		this.tones.push(t);
		return { stop: () => (t.stopped = true), setSink: (id: string) => (t.deviceId = id) };
	}
	playing(kind: ToneKind) {
		return this.tones.filter((t) => t.kind === kind && !t.stopped).length;
	}
}

export class FakeOwner implements TabOwner {
	state: OwnerState = 'none';
	onTakeOverRequest: (() => boolean) | null = null;
	takeOvers = 0;
	/** When set, claim waits: another tab owns it. */
	held = false;
	private listeners = new Set<(s: OwnerState) => void>();
	private waiting: (() => void) | null = null;

	claim() {
		if (this.state === 'owner') return Promise.resolve();
		if (!this.held) {
			this.set('owner');
			return Promise.resolve();
		}
		this.set('elsewhere');
		return new Promise<void>((resolve) => {
			this.waiting = () => {
				this.set('owner');
				resolve();
			};
		});
	}
	release() {
		this.set('none');
	}
	takeOver() {
		this.takeOvers++;
	}
	onChange(fn: (s: OwnerState) => void) {
		this.listeners.add(fn);
		return () => this.listeners.delete(fn);
	}
	/** The other tab let go. */
	grant() {
		this.held = false;
		this.waiting?.();
		this.waiting = null;
	}
	/** Another tab took over. */
	lose() {
		this.set('elsewhere');
	}
	private set(s: OwnerState) {
		if (s === this.state) return;
		this.state = s;
		for (const fn of this.listeners) fn(s);
	}
}

export const CREDS: Credentials = {
	device_id: 'web1',
	username: 'dev-web1',
	password: 'pw-1',
	extension: '201',
	display_name: 'Ada Lang',
	domain: 'pbx.example.com',
	socket_path: '/ws/sip',
	expires_at: '2026-12-05T21:00:00.000Z'
};

export interface Rig {
	deps: SoftphoneDeps;
	media: FakeMedia;
	owner: FakeOwner;
	uas: FakeUA[];
	ua(): FakeUA;
	/** What credentials() answers next: credentials, or a failure. */
	credentials: (Credentials | { status: number; code: string | null })[];
	network: (() => void)[];
	credentialCalls: number;
}

export function rig(): Rig {
	const r: Rig = {
		media: new FakeMedia(),
		owner: new FakeOwner(),
		uas: [],
		ua() {
			const u = r.uas[r.uas.length - 1];
			if (!u) throw new Error('no UA');
			return u;
		},
		credentials: [],
		network: [],
		credentialCalls: 0,
		deps: undefined as unknown as SoftphoneDeps
	};
	r.deps = {
		credentials: async () => {
			r.credentialCalls++;
			const next = r.credentials.length > 1 ? r.credentials.shift()! : (r.credentials[0] ?? CREDS);
			if ('status' in next) throw next;
			return next;
		},
		createUA: (config) => {
			const u = new FakeUA(config);
			r.uas.push(u);
			return u;
		},
		media: r.media,
		owner: r.owner,
		socketBase: 'wss://pbx.example.com',
		onNetworkChange: (fn) => {
			r.network.push(fn);
			return () => (r.network = r.network.filter((f) => f !== fn));
		},
		supported: () => true,
		now: () => Date.parse('2026-12-05T09:00:00.000Z'),
		recoverMs: 30_000
	};
	return r;
}
