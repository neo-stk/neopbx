/**
 * The SIP port on JsSIP (docs/web-caller.md says why JsSIP). Everything
 * library-specific stays in this file: the softphone and its tests see
 * only the interfaces of sip.ts.
 */

import { UA } from 'jssip';
import type { RTCSession } from 'jssip/lib/RTCSession';
import type { CreateUA, SessionEnd, SessionEvents, SipConfig, SipSession, SipUA, UAEvents } from './sip.ts';
import type { Party } from './types.ts';
import { CLOSE_COMING_BACK, CLOSE_MOVED, KeptSocket } from './keptsocket.ts';

/**
 * The STUN and TURN servers of every call, from GET /api/media/ice-servers.
 * None by default: Asterisk is reachable and does full ICE. A browser
 * behind a strict NAT needs the server's TURN relay.
 */
let iceServers: RTCIceServer[] = [];

/** Sets the ICE servers the next calls use. */
export function setICEServers(servers: RTCIceServer[]) {
	iceServers = servers.map((s) => ({ ...s }));
}

/** Whether a TURN relay is among the ICE servers. */
export function hasRelay(): boolean {
	return iceServers.some((s) => (Array.isArray(s.urls) ? s.urls : [s.urls]).some((u) => /^turns?:/i.test(u)));
}

/**
 * Relay only for every call, for a network where nothing but the relay
 * gets through; the browser call tests use it. Off by default: the
 * softphone turns it on for one call after direct candidates failed.
 */
let relayOnly = false;

export function setRelayOnly(on: boolean) {
	relayOnly = on;
}

/** An IPv4 address a candidate line names, when it names one and not an mDNS host name */
const CANDIDATE_IPV4 = /^a=candidate:\S+ \d+ \S+ \d+ (\d{1,3}(?:\.\d{1,3}){3}) \d+ typ /;

/**
 * Our SDP with a real connection address. A Firefox that hides its host
 * addresses behind mDNS names (only .local candidates) writes
 * c=IN IP4 0.0.0.0, which Asterisk reads as an old-style hold: it answers
 * recvonly and no audio reaches the page (#930). The call does not need
 * that address, since ICE finds the path, so it becomes the first IPv4
 * candidate's or, without one, the loopback address. Holding is the
 * direction attribute (a=sendonly), which stays as it is.
 */
export function withConnectionAddress(sdp: string): string {
	if (!/^c=IN IP4 0\.0\.0\.0\s*$/m.test(sdp)) return sdp;
	let address = '127.0.0.1';
	for (const line of sdp.split(/\r?\n/)) {
		const ip = CANDIDATE_IPV4.exec(line)?.[1];
		if (ip && ip !== '0.0.0.0') {
			address = ip;
			break;
		}
	}
	return sdp.replace(/^c=IN IP4 0\.0\.0\.0(?=\s*$)/gm, `c=IN IP4 ${address}`);
}

/**
 * Our offer, naming the browser as the side that opens the encrypted
 * connection (DTLS). A browser offers either role (actpass), and Asterisk then
 * takes the opening one: it sends its first packet right behind its answer,
 * Firefox drops what comes before it has read that answer, and Asterisk
 * repeats the packet only a second later (#3583). The browser starts once both
 * sides are ready and repeats its own packets.
 *
 * Only the text the server gets says so. The browser's own description keeps
 * actpass, as the standard asks of an offer. Every later offer of the call
 * says the same, so the roles never change.
 */
export function withOpeningRole(sdp: string): string {
	return sdp.replace(/^a=setup:actpass(?=\s*$)/gm, 'a=setup:active');
}

/**
 * Our SDP with a port on every line that shares the audio's connection.
 * Firefox writes the picture line of a first offer with port 0 and
 * a=bundle-only, which RFC 8843 allows. Asterisk reads port 0 as a refused
 * line, and the call could never carry a camera (#3584). The first line's port
 * is the one they share. A line with port 0 and no a=bundle-only is refused
 * for real and stays so.
 */
export function withSharedPort(sdp: string): string {
	const [session = '', ...lines] = sdp.split(/^(?=m=)/m);
	const port = /^m=\w+ (\d+) /.exec(lines[0] ?? '')?.[1];
	if (!port || port === '0') return sdp;
	return (
		session +
		lines
			.map((m) =>
				/^m=\w+ 0 /.test(m) && /^a=bundle-only\s*$/m.test(m)
					? m.replace(/^(m=\w+) 0 /, `$1 ${port} `).replace(/^a=bundle-only\r?\n/m, '')
					: m
			)
			.join('')
	);
}

/** RTCConfiguration of a call. */
export function pcConfig(relay = relayOnly): RTCConfiguration {
	return {
		iceServers: iceServers.map((s) => ({ ...s })),
		iceTransportPolicy: relay ? 'relay' : 'all',
		rtcpMuxPolicy: 'require',
		bundlePolicy: 'max-bundle'
	};
}

/** How long a connect attempt may take before connectNow() drops it. */
const CONNECT_ATTEMPT_MS = 4000;
/**
 * The same after HELD_BACK_AFTER failed ones in a row: Chromium holds every new
 * WebSocket back for one to five seconds once about 15 to a server failed, those of
 * the live events among them, and an attempt dropped in that time starts the wait
 * again (#3042).
 */
const CONNECT_ATTEMPT_HELD_MS = 8000;
const HELD_BACK_AFTER = 8;

/** JsSIP's transaction states that still wait for a final answer (Transactions.Status). */
const TX_TRYING = 1;
const TX_PROCEEDING = 2;
const TX_CALLING = 3;
/** How often settled() looks at JsSIP's transactions. */
const SETTLED_CHECK_MS = 100;

/** A JsSIP request or response, as far as the adapter reads one. */
interface Message {
	status_code?: number;
	getHeader?(name: string): string | undefined;
}

class Listeners<E> {
	private fns: Partial<E> = {};
	set<K extends keyof E>(event: K, fn: E[K]) {
		this.fns[event] = fn;
	}
	get<K extends keyof E>(event: K): E[K] | undefined {
		return this.fns[event];
	}
}

/** "Busy" -> "busy", "Request Timeout" -> "request_timeout". */
function causeWord(cause: unknown): string {
	return String(cause ?? '')
		.trim()
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '_');
}

/** A CANCEL with Reason cause=200 means another device of the user answered. */
function answeredElsewhere(message: Message | undefined): boolean {
	const reason = message?.getHeader?.('Reason') ?? '';
	return /cause=200\b/i.test(reason);
}

/** The engine's call id in the take mark of an INVITE, or null. */
export function takeIdOf(request: Message | undefined): string | null {
	const v = request?.getHeader?.('X-NeoPBX-Take') ?? '';
	return /^[a-z0-9-]{1,64}$/.test(v) ? v : null;
}

/** The engine's call id an INVITE carries, or null. */
export function engineIdOf(request: Message | undefined): string | null {
	const v = request?.getHeader?.('X-NeoPBX-Call') ?? '';
	return /^[a-z0-9-]{1,64}$/.test(v) ? v : null;
}

/** Whether an INVITE is marked as a possible call back of the emergency service that outlives the session. */
function callBackOf(request: Message | undefined): boolean {
	return (request?.getHeader?.('X-NeoPBX-Callback') ?? '').trim() === 'stays';
}

/**
 * What a session knows of its UA's connection: a hang-up while JsSIP knows
 * the socket is gone waits for the next one, since JsSIP would send its
 * BYE nowhere (#2356).
 */
interface Link {
	connected(): boolean;
	/** Runs fn once the UA is connected and registered again. */
	whenBack(fn: () => void): void;
}

const ALWAYS: Link = { connected: () => true, whenBack: (fn) => fn() };

class JsSIPSession implements SipSession {
	readonly id: string;
	readonly direction: 'incoming' | 'outgoing';
	readonly remote: Party;
	readonly takeId: string | null;
	readonly engineId: string | null;
	readonly callBack: boolean;
	readonly rtc: RTCSession;
	private on_ = new Listeners<SessionEvents>();
	private trackSeen = false;
	private link: Link;

	constructor(rtc: RTCSession, request?: Message, link: Link = ALWAYS) {
		this.rtc = rtc;
		this.link = link;
		this.takeId = takeIdOf(request);
		this.engineId = engineIdOf(request);
		this.callBack = callBackOf(request);
		this.id = rtc.id;
		this.direction = rtc.direction === 'incoming' ? 'incoming' : 'outgoing';
		const r = rtc.remote_identity;
		this.remote = { number: r?.uri?.user ?? '', name: r?.display_name ?? '' };
		rtc.on('progress', (e: { response?: { status_code?: number; body?: string } }) =>
			this.on_.get('progress')?.(e.response?.status_code === 183 && !!e.response.body)
		);
		rtc.on('sdp', (e: { originator: string; type: string; sdp: string }) => {
			if (e.originator !== 'local') return;
			e.sdp = withSharedPort(withConnectionAddress(e.sdp));
			if (e.type === 'offer') e.sdp = withOpeningRole(e.sdp);
		});
		rtc.on('accepted', () => this.on_.get('accepted')?.());
		rtc.on('confirmed', () => this.on_.get('confirmed')?.());
		const end = (e: { originator: string; cause: string; message?: unknown }) => {
			const message = e.message as Message | undefined;
			const out: SessionEnd = {
				by: e.originator === 'local' ? 'local' : e.originator === 'remote' ? 'remote' : 'system',
				status: message?.status_code ?? 0,
				cause: answeredElsewhere(message) ? 'answered_elsewhere' : causeWord(e.cause)
			};
			this.on_.get('ended')?.(out);
		};
		rtc.on('ended', end);
		rtc.on('failed', end);
		rtc.on('hold', (e: { originator: string }) => {
			this.syncTrack();
			if (e.originator === 'remote') this.on_.get('remoteHold')?.(true);
		});
		rtc.on('unhold', (e: { originator: string }) => {
			this.syncTrack();
			if (e.originator === 'remote') this.on_.get('remoteHold')?.(false);
		});
		// Asterisk may ask to change the call (a REFER that moved us,
		// a re-INVITE): JsSIP answers re-INVITEs by itself.
		const watch = (pc: RTCPeerConnection) => {
			pc.addEventListener('track', (ev) => {
				if (ev.track.kind === 'video') {
					this.followVideo(ev.track);
					return;
				}
				// Only the audio goes to the speaker: a stream with the far
				// video would take the audio element's place
				const stream = new MediaStream([ev.track]);
				this.trackSeen = true;
				this.on_.get('track')?.(stream);
			});
			const state = () =>
				this.on_.get('connectionState')?.({ ice: pc.iceConnectionState, connection: pc.connectionState });
			pc.addEventListener('iceconnectionstatechange', state);
			pc.addEventListener('connectionstatechange', state);
		};
		if (rtc.connection) watch(rtc.connection);
		rtc.on('peerconnection', (e: { peerconnection: RTCPeerConnection }) => {
			watch(e.peerconnection);
			this.applyMute();
		});
	}

	/**
	 * The far side's video track: a stream while pictures arrive, null
	 * while they don't (the far camera is off, or the line only receives).
	 */
	private farVideo: MediaStream | null = null;

	private followVideo(track: MediaStreamTrack) {
		const say = () => {
			this.farVideo = track.readyState === 'live' && !track.muted ? new MediaStream([track]) : null;
			this.on_.get('video')?.(this.farVideo);
		};
		track.addEventListener('mute', say);
		track.addEventListener('unmute', say);
		track.addEventListener('ended', say);
		say();
	}

	answer(stream: MediaStream) {
		this.rtc.answer({ mediaStream: stream, pcConfig: pcConfig() });
		this.applyMute();
	}

	/**
	 * Whether the person muted this call. JsSIP turns the sender's track
	 * on again after a hold ends or a re-INVITE unless it knows the call
	 * is muted, so the mute goes through its own mute().
	 */
	private muted = false;

	setMuted(muted: boolean) {
		this.muted = muted;
		this.applyMute();
	}

	private applyMute() {
		// Before the peer connection exists JsSIP has no sender to mute;
		// the mute is applied once it does.
		if (!this.rtc.connection) return;
		const { audio } = this.rtc.isMuted();
		if (this.muted && !audio) this.rtc.mute({ audio: true, video: false });
		else if (!this.muted && audio) this.rtc.unmute({ audio: true, video: false });
		this.syncTrack();
	}

	/**
	 * The call's own microphone track is on only while the call is neither
	 * muted nor held, either side: a call on hold sends no microphone
	 * audio. JsSIP's unmute ignores a hold by the far end.
	 */
	private syncTrack() {
		const pc = this.rtc.connection;
		if (!pc) return;
		const hold = this.rtc.isOnHold();
		const on = !this.muted && !hold.local && !hold.remote;
		for (const s of pc.getSenders()) if (s.track?.kind === 'audio') s.track.enabled = on;
	}

	hangup() {
		if (this.rtc.isEnded()) return;
		if (!this.link.connected()) {
			this.link.whenBack(() => {
				if (!this.rtc.isEnded()) this.rtc.terminate();
			});
			return;
		}
		this.rtc.terminate();
	}

	decline() {
		if (!this.rtc.isEnded()) this.rtc.terminate({ status_code: 603, reason_phrase: 'Decline' });
	}

	hold() {
		this.rtc.hold({ useUpdate: false });
	}

	unhold() {
		this.rtc.unhold({ useUpdate: false });
	}

	sendDTMF(tones: string) {
		this.rtc.sendDTMF(tones, { transportType: 'RFC2833' as never, duration: 100, interToneGap: 70 });
	}

	refer(target: string, replaces?: SipSession) {
		const other = replaces instanceof JsSIPSession ? replaces.rtc : undefined;
		this.rtc.refer(target, {
			replaces: other,
			eventHandlers: {
				requestSucceeded: () => this.on_.get('transferAccepted')?.(),
				accepted: () => this.on_.get('transferResult')?.(true),
				failed: () => this.on_.get('transferResult')?.(false),
				requestFailed: () => this.on_.get('transferResult')?.(false)
			}
		});
	}

	renegotiate(): boolean {
		// A re-INVITE that fails ends the session in JsSIP itself
		// ("Media Renegotiation Failed"), so failure arrives as "ended".
		return this.rtc.renegotiate({ useUpdate: false, rtcOfferConstraints: { iceRestart: true } }, () =>
			this.on_.get('renegotiated')?.(true)
		);
	}

	setRelayOnly() {
		const pc = this.rtc.connection;
		if (!pc) return;
		pc.setConfiguration({ ...pc.getConfiguration(), iceTransportPolicy: 'relay' });
	}

	async replaceTrack(track: MediaStreamTrack) {
		const pc = this.rtc.connection;
		const sender = pc?.getSenders().find((s) => s.track?.kind === 'audio' || s.track === null);
		if (!sender) return;
		await sender.replaceTrack(track);
		// The new track follows the call: off while muted or held
		this.syncTrack();
	}

	async setVideo(track: MediaStreamTrack | null): Promise<boolean> {
		const pc = this.rtc.connection;
		const line = pc
			?.getTransceivers()
			.find((t) => t.receiver.track.kind === 'video' && t.currentDirection !== 'stopped' && t.mid !== null);
		if (!pc || !line || line.currentDirection === 'inactive') return false;
		await line.sender.replaceTrack(track);
		line.direction = track ? 'sendrecv' : 'recvonly';
		return this.rtc.renegotiate({ useUpdate: false }, () => undefined);
	}

	peerConnection(): RTCPeerConnection | null {
		return this.rtc.connection ?? null;
	}

	on<K extends keyof SessionEvents>(event: K, fn: SessionEvents[K]) {
		this.on_.set(event, fn);
		// A track that arrived before the listener came is handed over now.
		if (event === 'track' && this.trackSeen) {
			const pc = this.rtc.connection;
			const tracks =
				pc
					?.getReceivers()
					.map((r) => r.track)
					.filter((t) => t.kind === 'audio') ?? [];
			if (tracks.length) (fn as SessionEvents['track'])(new MediaStream(tracks));
		}
		if (event === 'video' && this.farVideo) (fn as SessionEvents['video'])(this.farVideo);
	}
}

/** The parts of JsSIP's Transport the adapter uses (UA.transport). */
interface Transport {
	connect(): void;
	disconnect(): void;
	isConnected(): boolean;
	isConnecting(): boolean;
}

class JsSIPUA implements SipUA {
	private ua: UA;
	private socket: KeptSocket;
	private on_ = new Listeners<UAEvents>();
	/** Set while the adapter drops the socket itself. */
	private quiet = false;
	private attemptAt = 0;
	/** Hang-ups made while JsSIP knew the socket gone, sent once registered again. */
	private afterRegister: (() => void)[] = [];
	/** A new socket opened without JsSIP's knowledge and has not registered yet. */
	private reopened = false;
	/** stop() was called: the UA never connects or registers again. */
	private stopped = false;
	private readonly link: Link = {
		connected: () => this.socket.isConnected(),
		whenBack: (fn) => this.afterRegister.push(fn)
	};

	constructor(config: SipConfig) {
		this.socket = new KeptSocket(config.socketUrl);
		// A restart (4012) JsSIP does not see: the softphone says it
		// reconnects; a renewal the softphone asked for says nothing, and
		// nor does a move to another keeper (4013, #2319), which takes a
		// moment and has no call to keep
		this.socket.on('givingUp', () => this.on_.get('restartOver')?.());
		this.socket.on('hiddenClose', (code) => {
			if (code !== CLOSE_COMING_BACK && code !== CLOSE_MOVED) this.on_.get('disconnected')?.(code);
		});
		// The new socket registers before anything that waited goes out.
		// JsSIP still counts itself registered, so the answer comes as a
		// refresh, which says registered again here.
		this.socket.on('reopened', () => {
			// A stopped UA registers nothing: the tab was told to stop
			if (this.stopped) return;
			this.reopened = true;
			this.on_.get('connected')?.();
			this.ua.register();
		});
		this.ua = new UA({
			sockets: [this.socket],
			uri: config.uri,
			authorization_user: config.username,
			password: config.password,
			display_name: config.displayName,
			register: true,
			register_expires: 300,
			session_timers: false,
			connection_recovery_min_interval: config.reconnectMinSeconds,
			connection_recovery_max_interval: config.reconnectMaxSeconds,
			user_agent: 'NeoPBX web caller'
		});
		this.ua.on('connected', () => this.on_.get('connected')?.());
		this.ua.on('connecting', () => (this.attemptAt = Date.now()));
		this.ua.on('disconnected', (e: { code?: number }) => {
			if (!this.quiet) this.on_.get('disconnected')?.(e.code ?? 1006);
		});
		this.ua.on('registered', () => {
			this.reopened = false;
			this.socket.release();
			this.sendWaitingHangups();
			this.on_.get('registered')?.();
		});
		this.ua.on('registrationRefreshed', () => {
			this.socket.release();
			this.sendWaitingHangups();
			if (!this.reopened) return;
			this.reopened = false;
			this.on_.get('registered')?.();
		});
		this.ua.on('unregistered', () => this.on_.get('unregistered')?.());
		this.ua.on('registrationFailed', (e: { response?: Message }) => {
			// Hang-ups do not wait on a refused or unanswered REGISTER
			this.socket.release();
			if (this.socket.isConnected()) this.sendWaitingHangups();
			this.on_.get('registrationFailed')?.(e.response?.status_code ?? 0);
		});
		this.ua.on('newRTCSession', (e: { originator: string; session: RTCSession; request?: Message }) => {
			if (e.originator === 'remote')
				this.on_.get('incoming')?.(new JsSIPSession(e.session, e.request, this.link));
		});
	}

	start() {
		this.ua.start();
	}

	stop() {
		this.stopped = true;
		this.afterRegister = [];
		// No new socket for this UA: it could take the device's connection
		// from the tab that took over
		this.socket.halt();
		this.ua.stop();
	}

	detach() {
		this.socket.halt();
	}

	leave() {
		this.socket.leave();
	}

	waitingHangups(): number {
		return this.socket.waitingHangups + this.afterRegister.length;
	}

	settled(): Promise<void> {
		// JsSIP's open transactions: an INVITE without a final answer (its
		// CANCEL goes on it), a BYE or another request without one
		const tx = (this.ua as unknown as { _transactions?: Record<string, Record<string, { state?: number }>> })
			._transactions;
		const open = () =>
			[...Object.values(tx?.ict ?? {}), ...Object.values(tx?.nict ?? {})].some(
				(t) => t.state === TX_TRYING || t.state === TX_PROCEEDING || t.state === TX_CALLING
			);
		return new Promise((resolve) => {
			const check = () => {
				if (open()) return;
				clearInterval(timer);
				resolve();
			};
			const timer = setInterval(check, SETTLED_CHECK_MS);
			check();
		});
	}

	private sendWaitingHangups() {
		const fns = this.afterRegister;
		this.afterRegister = [];
		for (const fn of fns) fn();
	}

	register() {
		this.ua.register();
	}

	setPassword(password: string) {
		this.ua.set('password', password);
	}

	private get transport(): Transport | null {
		return ((this.ua as unknown as { transport?: Transport }).transport ?? null) as Transport | null;
	}

	reconnect() {
		// While JsSIP believes the socket up, the socket renews itself with
		// 4010 and JsSIP keeps its sessions and transactions
		if (this.socket.renew()) return;
		const t = this.transport;
		if (!t) return;
		// Transport.disconnect() stops JsSIP's own retry timer and tells
		// the UA, which fails what was waiting on the old socket; connect()
		// starts the new one right away.
		this.quiet = true;
		try {
			t.disconnect();
		} finally {
			this.quiet = false;
		}
		t.connect();
	}

	connectNow() {
		if (this.socket.connectNow()) return;
		const t = this.transport;
		if (!t || t.isConnected()) return;
		const limit = this.socket.failedTries < HELD_BACK_AFTER ? CONNECT_ATTEMPT_MS : CONNECT_ATTEMPT_HELD_MS;
		if (t.isConnecting() && Date.now() - this.attemptAt < limit) return;
		this.reconnect();
	}

	call(target: string, stream: MediaStream, headers?: string[]): SipSession {
		const rtc = this.ua.call(target, {
			mediaStream: stream,
			pcConfig: pcConfig(),
			// A video line that only receives: no camera is asked for until
			// the person turns theirs on (#396)
			rtcOfferConstraints: { offerToReceiveAudio: true, offerToReceiveVideo: true },
			...(headers?.length ? { extraHeaders: headers } : {})
		});
		return new JsSIPSession(rtc, undefined, this.link);
	}

	on<K extends keyof UAEvents>(event: K, fn: UAEvents[K]) {
		this.on_.set(event, fn);
	}
}

export const createJsSIPUA: CreateUA = (config) => new JsSIPUA(config);
