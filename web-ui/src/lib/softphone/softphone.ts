/**
 * The softphone: registration and calls as state machines, without a
 * framework. It talks to the SIP library through sip.ts, to the browser's
 * media through media.ts, to other tabs through owner.ts and to the server
 * through the credentials function. softphone.svelte.ts puts its snapshot
 * into Svelte state; tests drive it with fakes.
 *
 *   const phone = new Softphone({ credentials, createUA, media, owner, socketBase });
 *   phone.subscribe((s) => render(s));
 *   phone.start();
 *   const id = await phone.call('202');
 *
 * docs/web-caller.md describes the states and how a call recovers.
 */

import { emergencyNumber, type EmergencyList } from './emergency.ts';
import { dialTarget, type CreateUA, type SessionEnd, type SipSession, type SipUA } from './sip.ts';
import { findDevice, NO_CHOICE, type ChosenDevices } from './devices.ts';
import { microphoneProblem, microphoneState, type AudioOutput, type Media, type Tone } from './media.ts';
import type { OwnerState, TabOwner } from './owner.ts';
import { QualityTracker, sampleOf, transportOf } from './quality.ts';
import { connectionInfo } from './diagnostics.ts';
import { CLOSE_RESTART_HELD } from './keptsocket.ts';
import {
	SoftphoneError,
	StayedInCall,
	type AudioDevice,
	type CallSnapshot,
	type CallState,
	type EndReason,
	type ErrorCode,
	type EmergencyNoticeCode,
	type MicrophoneState,
	type NoticeCode,
	type QualitySummary,
	type RegistrationState,
	type Snapshot
} from './types.ts';

/** The device's SIP login, as POST /api/webcaller/credentials answers it. */
export interface Credentials {
	device_id: string;
	username: string;
	password: string;
	extension: string;
	display_name: string;
	domain: string;
	socket_path: string;
	expires_at: string;
	/** The device's name and its client's kind (docs/own-devices.md). */
	device_name?: string;
	client_kind?: string;
}

/** A failed credentials request: the HTTP status (0 for none) and the code. */
export interface CredentialsFailure {
	status: number;
	code: string | null;
}

export interface SoftphoneDeps {
	credentials(): Promise<Credentials>;
	createUA: CreateUA;
	media: Media;
	owner: TabOwner;
	/** wss://host or ws://host: where the console runs. */
	socketBase: string;
	/** Calls fn when the network changed (online again, another connection). */
	onNetworkChange?: (fn: () => void) => () => void;
	/** Whether the browser has WebRTC and WebSocket. */
	supported?: () => boolean;
	/** Pauses between reconnects, seconds. */
	reconnectMinSeconds?: number;
	reconnectMaxSeconds?: number;
	/** How long a call may take to recover before it ends as network. */
	recoverMs?: number;
	/** How often a call's statistics are read. */
	statsEveryMs?: number;
	/** How often a call's quality is worked out from them. */
	qualityEveryMs?: number;
	/** How long an answered call's selected pair may go with no STUN consent responses and no received bytes before it recovers. */
	stallMs?: number;
	/** How often a call that waits for the socket tries to connect. */
	retryEveryMs?: number;
	/** How long an answer, hold or resume waits for the socket before it is given up (#2356). */
	actionWaitMs?: number;
	/** How long an emergency call waits for the socket before the person is told it may not have gone out. */
	emergencyNoticeMs?: number;
	/** Whether a TURN relay is there to fall back on. */
	relayAvailable?: () => boolean;
	/** Diagnostics for the browser's console: recoveries, ICE and DTLS states. */
	log?: (event: string, detail: Record<string, unknown>) => void;
	/**
	 * Asks the server whether it places a dialled string from this device
	 * as an emergency call (POST /api/emergency/check). Its answer within
	 * MIC_WAIT_MS decides whether a call without a microphone goes out;
	 * without one the softphone's own reading does (P84a).
	 */
	checkEmergency?: (number: string, deviceId: string | null, signal: AbortSignal) => Promise<boolean>;
	/**
	 * Sends a call's quality summary when it ends (an answered call only).
	 * leaving: the page goes away with the call (#651), so the request has
	 * to outlive it.
	 */
	reportQuality?: (call: CallSnapshot, summary: QualitySummary, deviceId: string, leaving: boolean) => void;
	/** Calls fn when the page goes away (pagehide). Returns the unsubscribe. */
	onPageHide?: (fn: () => void) => () => void;
	now?: () => number;
}

/** Ended calls stay in the snapshot this long, so the UI can say how they ended. */
export const ENDED_KEEP_MS = 5000;

/** How many failed connects in a row make the softphone ask for credentials again. */
const REFETCH_AFTER_FAILURES = 2;

/** After this many rounds of recovery without a working transport, a call tries the TURN relay only. */
const RELAY_AFTER_STALLS = 2;

/**
 * Default limit for no STUN consent responses and no received bytes on the
 * selected candidate pair before starting recovery. Longer than Chromium's
 * 4 to 6 s RFC 7675 consent interval so healthy silent calls are left alone.
 */
const DEFAULT_STALL_MS = 10_000;

/**
 * Where a call's recovery is: waiting for the socket and the registration,
 * waiting for the answer to its re-INVITE, or waiting for audio after it.
 */
type RecoveryPhase = 'signalling' | 'renegotiating' | 'media';

interface Call {
	id: string;
	session: SipSession;
	direction: 'incoming' | 'outgoing';
	state: CallState;
	remote: { number: string; name: string };
	answeredAt: number | null;
	endedAt: number | null;
	end: EndReason | null;
	remoteHold: boolean;
	localHold: boolean;
	transferring: boolean;
	transferredOk: boolean;
	/** The consultation call of an attended transfer. */
	partner: string | null;
	/** Null while the call does not recover. */
	recovery: RecoveryPhase | null;
	recoveringSince: number | null;
	recoverTimer: ReturnType<typeof setTimeout> | null;
	/** Rounds of recovery because the transport stalled or ICE dropped, since it last showed life. */
	stalls: number;
	/** The recovery started because the transport stalled or ICE dropped: it ends only when the transport shows life again. */
	mediaLost: boolean;
	relayOnly: boolean;
	/** Selected candidate pair id and counters at the last reading, and when the transport last showed life. */
	pairId: string | null;
	pairResponses: number | null;
	pairBytes: number | null;
	transportAt: number;
	qualityAt: number | null;
	tracker: QualityTracker;
	/** The far end plays its own sound while it rings: no ringback from here. */
	early: boolean;
	/** It still rings out while the person is in another call: it gets no microphone. */
	aside: boolean;
	/** Its sound is off while the person is in another call. */
	quiet: boolean;
	/** The person muted themselves in this call. */
	muted: boolean;
	/** On hold because the person turned to another call, not by their own Hold. */
	putAside: boolean;
	/** The person took it beside their emergency call: both have microphone and sound. */
	beside: boolean;
	/** The emergency call beside which the person said that they take this one: that one doesn't ask again. */
	agreed: string;
	/** It rings beside an emergency call and gave its quiet sign. */
	waits: boolean;
	/** The person asked for this call here: it answers by itself and does not ring. */
	answers: boolean;
	/**
	 * The silent track an emergency call sends while it has no
	 * microphone (P84): stopped once the microphone joins or the call
	 * ends.
	 */
	silence: { stream: MediaStream; stop(): void } | null;
	/** The call went out without the microphone: its note stays until the far end can hear the person (P84a). */
	startedSilent: boolean;
	/** It began with silence and its microphone is about to open. */
	micComing: boolean;
	/**
	 * The call's own clone of the microphone track: hold and the SIP
	 * library's mute switch it, not the other calls' (a call on hold sends
	 * no microphone audio while the person talks on another).
	 */
	micTrack: MediaStreamTrack | null;
	/**
	 * The camera, only after the person's click in this call (#396): hold,
	 * a move, a transfer or the end of the call turns it off, and only a
	 * new click turns it on again.
	 */
	camTrack: MediaStreamTrack | null;
	/** The far side's pictures while they come. */
	farVideo: MediaStream | null;
	output: AudioOutput;
	tone: Tone | null;
	quality: CallSnapshot['quality'];
	/** The call moves to another device of the person (markMoving). */
	moving: boolean;
	/** An emergency number (#2356: told when its signalling waits). */
	emergency: boolean;
	/** The emergency service may be calling back, as the server says: on the INVITE, then in its list of calls (setCallBack) */
	callBack: boolean;
	/** The far end took the call's REFER (202): a hang-up from there now is the transfer's (#2492). */
	referAccepted: boolean;
	/**
	 * The call it was to be connected with ended before the transfer's
	 * result came: until then a hang-up from the far end is the
	 * transfer's (the server hangs this call up itself once it connected
	 * the two); null otherwise.
	 */
	handedOverUntil: number | null;
	/** The quality summary went out already, as the page went away (#651). */
	summarySent: boolean;
}

/**
 * What the person did while the call's signalling could not go out: it
 * goes out once the socket is back and registered, or is given up after
 * actionWaitMs (#2356). The stream is the answer's.
 */
interface Pending {
	kind: 'hold' | 'resume' | 'answer' | 'transfer';
	timer: ReturnType<typeof setTimeout>;
	stream: MediaStream | null;
	/** A transfer's target: a number (blind), or the consultation call (attended) */
	target?: string;
	consult?: string;
}

const ERROR_OF_CLOSE: Record<number, ErrorCode> = {
	4000: 'replaced',
	4401: 'signed_out',
	4403: 'device_disabled',
	4404: 'device_removed',
	1008: 'server',
	// A message over the socket's size limit: the next try would send it again (#272)
	1009: 'server'
};

/**
 * Maps how a session ended to the reason the UI shows. A call that ends
 * while it waits for the socket or renegotiates was cut off: the server
 * restarted or the network went (#969), whatever the far side sent.
 */
export function endReason(
	e: SessionEnd,
	call: { transferredOk: boolean; recovery?: RecoveryPhase | null }
): EndReason {
	if (call.transferredOk) return 'transferred';
	if (e.cause === 'answered_elsewhere') return 'answered_elsewhere';
	if (e.cause === 'user_denied_media_access') return 'microphone';
	if (e.by === 'local') return 'local';
	if (call.recovery) return 'network';
	const s = e.status;
	if (s === 486 || s === 600 || e.cause === 'busy') return 'busy';
	if (s === 603 || e.cause === 'rejected') return 'declined';
	if (s === 404 || s === 484 || s === 604 || e.cause === 'not_found' || e.cause === 'address_incomplete')
		return 'not_found';
	if (s === 408 || s === 487 || e.cause === 'no_answer') return 'no_answer';
	if (s === 480 || s === 410 || s === 503 || e.cause === 'unavailable') return 'unavailable';
	if (['connection_error', 'request_timeout', 'rtp_timeout', 'dialog_error', 'no_ack'].includes(e.cause))
		return 'network';
	if (e.by === 'remote' && (e.cause === 'terminated' || e.cause === 'canceled' || e.cause === 'bye'))
		return 'remote';
	return 'failed';
}

/** How long a hang-up of the consultation call still counts as the transfer's (Call.handedOverUntil) */
const HANDED_OVER_MS = 5_000;

/** How long an emergency call waits for the microphone before it goes out silent (P84a) */
export const MIC_WAIT_MS = 1_000;

/**
 * How long one microphone may take to open before the next one is asked too:
 * three fit into the second an emergency call waits, and any call that has
 * none by then starts with silence.
 */
const DEVICE_WAIT_MS = 300;

/** The same for ordinary calls: a Bluetooth headset opens in this time, and no other microphone is asked. */
const HEADSET_WAIT_MS = 1_500;

/**
 * How long the browser's question to the person may take before an ordinary
 * call goes out without a microphone. A browser that says no more than "prompt"
 * does not tell a question from a microphone that hangs.
 */
const QUESTION_WAIT_MS = 10_000;

/** After this time an emergency call, which is out by then, asks for the next microphone beside the question. */
const URGENT_QUESTION_WAIT_MS = 3_000;

/**
 * Firefox opens a microphone without a question while the page records from it
 * and for an hour after (`privacy.webrtc.deviceGracePeriodTimeoutMs`).
 */
const OPENS_AGAIN_MS = 30 * 60_000;

/** When a call that began with silence says that it has no microphone, though one was sure to come. */
const NOTE_AFTER_MS = 3_000;

/** How long a microphone picked in the list may take before the choice is taken back. */
const CHOICE_WAIT_MS = 5_000;

const LATE = Symbol('late');
const PICKED = Symbol('picked');

/** What a promise gives, or LATE when it takes longer. */
function within<T>(opening: Promise<T>, ms: number): Promise<T | typeof LATE> {
	return new Promise((resolve, reject) => {
		const timer = setTimeout(() => resolve(LATE), ms);
		opening.then(resolve, reject).finally(() => clearTimeout(timer));
	});
}

const stopAll = (stream: MediaStream | null) => {
	for (const t of stream?.getTracks() ?? []) t.stop();
};

const deviceOf = (stream: MediaStream) => stream.getAudioTracks()[0]?.getSettings?.().deviceId;

/** How long the quiet sign for a call that rings beside an emergency call lasts. */
const WAITING_TONE_MS = 600;

/** How long what the person pressed still counts when the emergency call ends before their answer. */
const BESIDE_COUNTS_MS = 60_000;

/** Take the other call, stay in the emergency call, or the emergency call was over before the person said so. */
export type BesideAnswer = 'take' | 'stay' | 'over';

/** Whether a call goes on when the person's session ends (#2598). */
const outlives = (c: Call) => c.emergency || c.callBack;

/** Whether the person hears a call: also one that finds its way again after a network change */
const talks = (c: Call) =>
	c.state === 'active' || c.state === 'remote_held' || (c.state === 'recovering' && c.answeredAt !== null);

export class Softphone {
	private deps: SoftphoneDeps;
	private ua: SipUA | null = null;
	private creds: Credentials | null = null;
	private calls = new Map<string, Call>();
	private order: string[] = [];
	private current: string | null = null;
	private registration: RegistrationState = 'off';
	private error: ErrorCode | null = null;
	private microphone: MicrophoneState = 'unknown';
	private micStream: MediaStream | null = null;
	private emergencyList: EmergencyList | null = null;
	private muted = false;
	/** What the person chose, and the ids in use: the default's '' while a chosen device is away */
	private chosen: ChosenDevices = NO_CHOICE;
	private micId = '';
	private speakerId = '';
	private ringerId = '';
	private deviceGone = '';
	/**
	 * Microphones, '' for the default, that did not open or stopped by
	 * themselves: left alone until they were away, the person chooses them or
	 * the next call, or the phone would open them again and again.
	 */
	private broken = new Set<string>();
	/** Microphones asked for that have not answered yet. */
	private slow = new Set<string>();
	private ringVolume = 1;
	private defaults: string | null = null;
	private ringMuted = false;
	/** The browser's noise suppression on the microphone (#671). */
	private noise = true;
	private microphones: AudioDevice[] = [];
	private speakers: AudioDevice[] = [];
	private listeners = new Set<(s: Snapshot) => void>();
	private failures = 0;
	private refreshTimer: ReturnType<typeof setTimeout> | null = null;
	private statsTimer: ReturnType<typeof setInterval> | null = null;
	private retryTimer: ReturnType<typeof setInterval> | null = null;
	private reconnectingSince: number | null = null;
	private wanted = false;
	private everConnected = false;
	private refetching = false;
	private cleanups: (() => void)[] = [];
	private generation = 0;
	/** Calls this device asked to take, by the engine's id, until when. */
	private takes = new Map<string, number>();
	/** Since when the server restarts while the SIP keeper holds the connection (4012); null otherwise. */
	private restartSince: number | null = null;
	/** Actions that wait for the socket, by call (#2356). */
	private pending = new Map<string, Pending>();
	private notice: { seq: number; code: NoticeCode } | null = null;
	/** What the call screen says about an emergency call while its signalling waits; it stays until closed. */
	private emergencyNotice: { seq: number; code: EmergencyNoticeCode } | null = null;
	private emergencyTimer: ReturnType<typeof setTimeout> | null = null;
	/** The person was told a hang-up waits: once none waits, they are told it went out. */
	private toldHangupWaits = false;
	/** The person hung up while the socket was down: only then a waiting hang-up is theirs to be told of. */
	private hangupByPerson = false;
	/**
	 * The softphone is over but for an emergency call that goes on (endFor):
	 * why, and whether the person asked to start again after it.
	 */
	private parting: { again: boolean; error: ErrorCode } | null = null;
	/** The person signs out once the emergency call is over (endSession): nothing else happens here until then. */
	private closing = false;

	constructor(deps: SoftphoneDeps) {
		this.deps = deps;
		deps.owner.onTakeOverRequest = () => {
			if (this.liveCalls().length > 0) return false;
			this.teardown();
			return true;
		};
	}

	private now(): number {
		return this.deps.now?.() ?? Date.now();
	}

	// ---- Snapshot -------------------------------------------------------

	subscribe(fn: (s: Snapshot) => void): () => void {
		this.listeners.add(fn);
		fn(this.snapshot());
		return () => this.listeners.delete(fn);
	}

	snapshot(): Snapshot {
		const current = this.current ? this.calls.get(this.current) : undefined;
		return {
			registration: this.registration,
			reconnecting_since: this.reconnectingSince,
			error: this.error,
			microphone: this.microphone,
			muted: current ? current.muted : this.muted,
			extension: this.creds?.extension ?? null,
			display_name: this.creds?.display_name ?? null,
			device_id: this.creds?.device_id ?? null,
			device_name: this.creds?.device_name ?? null,
			calls: this.order.flatMap((id) => {
				const c = this.calls.get(id);
				return c ? [this.callSnapshot(c)] : [];
			}),
			current: this.current,
			microphones: this.microphones,
			speakers: this.speakers,
			microphone_id: this.micId,
			microphone_opening: this.pick?.id ?? null,
			speaker_id: this.speakerId,
			ringer_id: this.ringerId,
			device_gone: this.liveCalls().length > 0 ? this.deviceGone : '',
			ring_volume: this.ringVolume,
			noise_suppression: this.noise,
			can_choose_speaker: this.deps.media.canChooseSpeaker() && this.speakers.length > 0,
			notice: this.notice,
			emergency_notice: this.emergencyNotice,
			hangups_waiting: this.ua?.waitingHangups() ?? 0
		};
	}

	private callSnapshot(c: Call): CallSnapshot {
		return {
			id: c.id,
			direction: c.direction,
			state: c.state,
			remote: { ...c.remote },
			answered_at: c.answeredAt,
			ended_at: c.endedAt,
			end: c.end,
			muted: c.muted,
			emergency: c.emergency,
			remote_hold: c.remoteHold,
			transferring: c.transferring,
			quality: c.quality,
			recovering_since: c.recoveringSince,
			// Until the far end can hear the person: the microphone is on
			// the call, and the call is neither muted nor on hold
			microphone_off:
				(c.silence !== null && !c.micComing) || (c.startedSilent && (c.muted || c.localHold || c.remoteHold)),
			microphone_missing: c.silence !== null && !c.micComing,
			camera: c.camTrack !== null,
			far_video: c.farVideo !== null
		};
	}

	private emit() {
		this.onlyCurrentIsHeard();
		const s = this.snapshot();
		for (const fn of this.listeners) fn(s);
	}

	private setRegistration(state: RegistrationState, error: ErrorCode | null = this.error) {
		this.registration = state;
		this.error = error;
		if (state === 'reconnecting') this.reconnectingSince ??= this.now();
		else if (state !== 'connecting' && state !== 'registering' && state !== 'fetching_credentials')
			this.reconnectingSince = null;
		if (state !== 'reconnecting' && state !== 'connecting' && state !== 'registering') this.stopRetry();
		this.emit();
	}

	private log(event: string, detail: Record<string, unknown> = {}) {
		this.deps.log?.(event, detail);
	}

	/**
	 * An emergency call still dialling or ringing out while its signalling
	 * waits for the socket: after 5 seconds the person is told it may not
	 * have gone out (as the apps, #2350). The notice goes once the socket is
	 * back, "did not go out" replaces it if the call ends for the socket.
	 */
	private watchEmergency() {
		if (this.emergencyTimer) return;
		if (!this.liveCalls().some((c) => c.emergency && (c.state === 'dialing' || c.state === 'ringing_out')))
			return;
		this.emergencyTimer = setTimeout(() => {
			this.emergencyTimer = null;
			if (this.registration === 'registered') return;
			if (!this.liveCalls().some((c) => c.emergency && (c.state === 'dialing' || c.state === 'ringing_out')))
				return;
			this.log('emergency_may_not_be_out');
			this.sayEmergency('emergency_may_not_be_out');
		}, this.deps.emergencyNoticeMs ?? 5000);
	}

	private sayEmergency(code: EmergencyNoticeCode | null) {
		this.emergencyNotice = code ? { seq: (this.emergencyNotice?.seq ?? 0) + 1, code } : null;
		this.emit();
	}

	/** The person closed the emergency notice. */
	dismissEmergencyNotice(): void {
		if (this.emergencyNotice) this.sayEmergency(null);
	}

	/** Tells the person something the call screen shows for a moment. */
	private say(code: NoticeCode) {
		if (code === 'hangup_not_sent') this.toldHangupWaits = true;
		this.notice = { seq: (this.notice?.seq ?? 0) + 1, code };
		this.emit();
	}

	// ---- Registration ---------------------------------------------------

	/** Starts the softphone: waits for this tab to own it, then registers. */
	start(): void {
		if (this.wanted) {
			if (this.parting) this.parting.again = true;
			else if (this.registration === 'failed') {
				this.error = null;
				this.creds = null;
				if (this.deps.owner.state === 'owner') void this.connect();
				else this.deps.owner.claim().catch(() => this.setRegistration('failed', 'unsupported_browser'));
			}
			return;
		}
		this.wanted = true;
		this.error = null;
		if (this.deps.supported && !this.deps.supported()) {
			this.setRegistration('failed', 'unsupported_browser');
			return;
		}
		this.cleanups.push(this.deps.owner.onChange((s) => this.ownerChanged(s)));
		this.cleanups.push(this.deps.media.onDeviceChange(() => void this.loadDevices()));
		if (this.deps.onNetworkChange) this.cleanups.push(this.deps.onNetworkChange(() => this.networkChanged()));
		if (this.deps.onPageHide) this.cleanups.push(this.deps.onPageHide(() => this.pageHidden()));
		void this.loadDevices();
		void this.deps.media.permission().then((p) => {
			if (this.microphone === 'unknown' && p !== 'some') {
				this.microphone = p;
				this.emit();
			}
		});
		if (this.deps.owner.state === 'owner') {
			void this.connect();
			return;
		}
		this.deps.owner.claim().catch(() => this.setRegistration('failed', 'unsupported_browser'));
		if (this.deps.owner.state === 'elsewhere') this.setRegistration('other_tab', null);
	}

	/** Stops the softphone: ends every call, unregisters, lets another tab take over. */
	stop(): void {
		this.wanted = false;
		for (const fn of this.cleanups.splice(0)) fn();
		this.teardown();
		this.deps.owner.release();
		this.setRegistration('off', null);
	}

	/** Whether a call is up here that outlives the session: an emergency call the person placed, or one that may be the emergency service calling back. */
	emergencyCallUp(): boolean {
		return this.liveCalls().some(outlives);
	}

	/** Notes that a call is with the emergency service though its number did not say so here (#3167): the server knows. */
	setEmergency(id: string): void {
		const c = this.calls.get(id);
		if (!c || c.emergency || c.state === 'ended') return;
		c.emergency = true;
		c.muted = c.muted && c.id === this.current;
		c.session.setMuted(c.muted);
		// It went on hold for another call before anybody knew
		const current = this.current ? this.calls.get(this.current) : undefined;
		if (c.localHold && c.putAside) this.takeOffHold(c);
		this.syncMic(c);
		// It takes the first place, and the call the person is in goes on beside it
		if (!c.localHold && current && current !== c && !current.emergency) {
			current.beside = current.state !== 'ended' && !current.localHold;
			this.current = c.id;
		}
		this.emit();
	}

	/** Notes whether a call may be the emergency service calling back: the server knows. */
	setCallBack(id: string, on: boolean): void {
		const c = this.calls.get(id);
		if (!c || c.callBack === on) return;
		c.callBack = on;
		this.emit();
	}

	/** Stops calling after the person removed this browser's own device under Your devices. */
	markDeviceRemoved(): void {
		this.endFor('device_removed');
	}

	/**
	 * The person's session ended (#2598): every call ends but an emergency
	 * call, which keeps the socket the server leaves it, so its hang-up
	 * still goes out. signedIn says that the person signed out themselves:
	 * then the server takes the socket back until the call is over, and a
	 * lost connection comes back as ever.
	 */
	endSession(signedIn = false): void {
		if (!this.wanted || this.parting) return;
		if (signedIn && this.emergencyCallUp()) {
			this.closing = true;
			this.endOthers();
			this.emit();
		} else this.endFor('signed_out');
	}

	/** Ends every call but those that outlive the session; one that only rings here goes on ringing on the person's other devices. */
	private endOthers() {
		for (const c of this.liveCalls()) {
			if (outlives(c)) continue;
			if (c.state !== 'ringing_in') c.session.hangup();
			this.finish(c, 'local');
		}
	}

	/** Asks the tab that owns the web caller to let this one have it. */
	takeOver(): void {
		this.deps.owner.takeOver();
	}

	private ownerChanged(s: OwnerState) {
		if (!this.wanted) return;
		if (s === 'owner') {
			if (this.parting) this.parting.again = true;
			else void this.connect();
		} else if (s === 'elsewhere') {
			this.teardown();
			this.setRegistration('other_tab', null);
		}
	}

	/**
	 * Ends the softphone for an error it does not come back from by itself.
	 * An emergency call goes on until one of its parties ends it (#2840):
	 * its audio does not need the socket. The other calls end now, and the
	 * rest ends once the emergency call is over (parted). The server keeps
	 * such a device's socket open itself: after the end of the session the
	 * call uses it, for every other error it is given up.
	 */
	private endFor(error: ErrorCode, socketGone = false) {
		if (this.emergencyCallUp()) {
			this.log('emergency_call_goes_on', { error });
			this.parting ??= { again: false, error };
			this.endOthers();
			if (this.refreshTimer) clearTimeout(this.refreshTimer);
			this.refreshTimer = null;
			this.stopRetry();
			for (const c of this.liveCalls()) this.leaveAlone(c);
			if (error === 'signed_out' && !socketGone && this.registration === 'registered') return;
			this.ua?.detach();
		} else this.teardown();
		if (error === 'device_removed') this.creds = null;
		this.setRegistration('failed', error);
	}

	/**
	 * A call that waited for a socket that does not come back goes on as it
	 * is: its audio may be fine, and when it is not, the look at its media
	 * ends it (stalled).
	 */
	private leaveAlone(c: Call) {
		if (c.recovery === null || c.mediaLost) return;
		if (c.recoverTimer) clearTimeout(c.recoverTimer);
		c.recoverTimer = null;
		c.recovery = null;
		c.recoveringSince = null;
		c.state = this.talkingState(c);
	}

	/** The last emergency call of a softphone that is over ended. */
	private parted() {
		const parting = this.parting;
		this.teardown();
		if (!parting) return;
		this.setRegistration('failed', parting.error);
		if (parting.again && this.wanted) this.start();
	}

	/** Ends the UA and every call without leaving the wanted state. */
	private teardown() {
		this.parting = null;
		this.closing = false;
		this.generation++;
		for (const c of [...this.calls.values()]) {
			if (c.state !== 'ended') c.session.hangup();
			this.finish(c, 'local');
		}
		if (this.refreshTimer) clearTimeout(this.refreshTimer);
		this.refreshTimer = null;
		this.stopStats();
		this.stopRetry();
		const ua = this.ua;
		this.ua = null;
		ua?.stop();
		this.everConnected = false;
		this.failures = 0;
		this.releaseMicrophone();
	}

	private failFromCredentials(f: CredentialsFailure): ErrorCode {
		if (f.status === 401) return 'signed_out';
		if (f.code === 'not_while_impersonating') return 'viewing_as';
		if (f.code === 'no_extension') return 'no_extension';
		if (f.code === 'device_disabled') return 'device_disabled';
		if (f.code === 'device_limit') return 'device_limit';
		if (f.status === 0) return 'network';
		if (f.status === 403) return 'signed_out';
		return 'server';
	}

	private async fetchCredentials(): Promise<Credentials | ErrorCode> {
		try {
			return await this.deps.credentials();
		} catch (err) {
			const f = err as Partial<CredentialsFailure>;
			return this.failFromCredentials({ status: f.status ?? 0, code: f.code ?? null });
		}
	}

	private async connect() {
		const gen = ++this.generation;
		this.setRegistration('fetching_credentials', null);
		const creds = await this.fetchCredentials();
		if (gen !== this.generation || !this.wanted) return;
		if (typeof creds === 'string') {
			if (creds === 'network' || creds === 'server') {
				// The server is not there yet: try again, as a lost socket does.
				this.setRegistration('reconnecting', creds);
				const delay = Math.min(1000 * 2 ** this.failures++, (this.deps.reconnectMaxSeconds ?? 30) * 1000);
				setTimeout(() => {
					if (gen === this.generation && this.wanted) void this.connect();
				}, delay);
				return;
			}
			this.setRegistration('failed', creds);
			return;
		}
		this.failures = 0;
		this.creds = creds;
		this.scheduleRefresh(creds);
		const url =
			this.deps.socketBase.replace(/\/$/, '') +
			creds.socket_path +
			'?device=' +
			encodeURIComponent(creds.device_id);
		const ua = this.deps.createUA({
			socketUrl: url,
			uri: `sip:${creds.username}@${creds.domain}`,
			username: creds.username,
			password: creds.password,
			displayName: creds.display_name,
			reconnectMinSeconds: this.deps.reconnectMinSeconds ?? 1,
			reconnectMaxSeconds: this.deps.reconnectMaxSeconds ?? 30
		});
		this.ua = ua;
		const mine = () => this.ua === ua;
		ua.on('connected', () => {
			if (!mine()) return;
			this.failures = 0;
			this.everConnected = true;
			this.setRegistration('registering', null);
		});
		ua.on('disconnected', (code) => {
			if (!mine()) return;
			this.socketLost(code);
		});
		ua.on('registered', () => {
			if (!mine()) return;
			this.restartSince = null;
			if (this.emergencyTimer) clearTimeout(this.emergencyTimer);
			this.emergencyTimer = null;
			if (this.emergencyNotice?.code === 'emergency_may_not_be_out') this.emergencyNotice = null;
			this.setRegistration('registered', null);
			this.recoverCalls();
			this.runPending();
			// The SIP library sent what waited before it said registered
			if ((this.ua?.waitingHangups() ?? 0) === 0) this.hangupByPerson = false;
			if (this.toldHangupWaits && (this.ua?.waitingHangups() ?? 0) === 0) {
				this.toldHangupWaits = false;
				this.say('hangup_sent');
			}
		});
		ua.on('unregistered', () => {
			if (!mine() || !this.wanted) return;
			if (this.registration === 'registered') this.setRegistration('registering', null);
		});
		ua.on('registrationFailed', (status) => {
			if (!mine()) return;
			if (status === 401 || status === 403) {
				// The password is no longer the device's: ask for a new one once.
				void this.refreshCredentials(true);
				return;
			}
			this.setRegistration('reconnecting', 'network');
		});
		ua.on('incoming', (session) => {
			if (!mine()) return;
			this.incoming(session);
		});
		ua.on('restartOver', () => {
			if (!mine()) return;
			// A call ringing out ends as the apps' does: its CANCEL waits for
			// the next socket, since the library fails the call next
			for (const c of this.liveCalls()) {
				if (c.state !== 'dialing' && c.state !== 'ringing_out') continue;
				this.log('call_not_placed', { call: c.id });
				// Ended first: the library reports the cancel at once, as a local end
				this.finish(c, 'network');
				c.session.hangup();
				if (c.emergency) this.sayEmergency('emergency_not_placed');
			}
		});
		this.setRegistration('connecting', null);
		ua.start();
	}

	private socketLost(code: number) {
		if (this.parting) {
			// The server takes no new socket of a session that ended
			this.ua?.detach();
			this.setRegistration('failed', this.parting.error);
			return;
		}
		// "replaced": another socket of this device took over, in another tab
		// or browser
		const fatal = ERROR_OF_CLOSE[code];
		if (fatal) {
			this.endFor(fatal, true);
			return;
		}
		if (code === CLOSE_RESTART_HELD) {
			// The SIP keeper holds the connection and the SIP library keeps
			// every call, ringing ones too: the calls go on, and what the
			// person does waits for the new socket (#2356)
			this.log('socket_lost', { code });
			this.restartSince ??= this.now();
			this.setRegistration('reconnecting', 'network');
			this.watchEmergency();
			return;
		}
		// A lost connection, or a restart whose socket did not come back
		// in time: a hang-up that waits now waits for longer
		this.restartSince = null;
		if (this.hangupByPerson && (this.ua?.waitingHangups() ?? 0) > 0) this.say('hangup_not_sent');
		this.log('socket_lost', { code });
		this.markCallsRecovering();
		this.failures++;
		this.setRegistration('reconnecting', 'network');
		this.startRetry();
		// The library reconnects by itself. A socket that keeps failing may
		// mean the session or the password ended: the server refuses the
		// upgrade, which the browser only reports as a broken socket.
		if (this.failures >= REFETCH_AFTER_FAILURES) {
			this.failures = 0;
			void this.refreshCredentials(false);
		}
	}

	private scheduleRefresh(c: Credentials) {
		if (this.refreshTimer) clearTimeout(this.refreshTimer);
		const left = Date.parse(c.expires_at) - this.now();
		if (!Number.isFinite(left)) return;
		// Ask again when 40 % of the time is left: the server makes a new
		// password once less than half of it is left.
		const delay = Math.max(left * 0.6, 30_000);
		this.refreshTimer = setTimeout(() => void this.refreshCredentials(false), delay);
	}

	/** Asks for the credentials again; a new password goes to the UA. */
	private async refreshCredentials(afterRefusal: boolean) {
		if (this.refetching || !this.ua || this.parting) return;
		this.refetching = true;
		const gen = this.generation;
		try {
			const creds = await this.fetchCredentials();
			if (gen !== this.generation || !this.ua || this.parting) return;
			if (typeof creds === 'string') {
				if (creds === 'network' || creds === 'server') {
					if (afterRefusal) this.setRegistration('reconnecting', 'registration_refused');
					return;
				}
				this.endFor(creds);
				return;
			}
			// Another device than the one an emergency call was on: that one
			// stays with the server for the call and the call back (#2840)
			if (creds.device_id !== this.creds?.device_id && (this.emergencyCallUp() || !afterRefusal)) return;
			const changed = creds.password !== this.creds?.password;
			this.creds = creds;
			this.scheduleRefresh(creds);
			if (changed) {
				this.ua.setPassword(creds.password);
				this.ua.register();
			} else if (afterRefusal) {
				this.endFor('registration_refused');
			}
		} finally {
			this.refetching = false;
		}
	}

	/**
	 * Drops and re-establishes signalling after OS sleep/wake or a network
	 * change reported by the desktop app, even when idle so a dead half-open
	 * socket recovers at once.
	 */
	recoverConnection(): void {
		if (!this.wanted || this.parting) return;
		if (this.ua && this.everConnected) {
			this.log('network_changed');
			this.forceReconnect();
		} else if (!this.ua && this.registration === 'reconnecting') {
			if (this.refreshTimer) clearTimeout(this.refreshTimer);
			this.refreshTimer = null;
			void this.connect();
		}
	}

	/**
	 * Silences the local ringtone while OS Do Not Disturb / Focus is active;
	 * incoming calls still appear and can be answered.
	 */
	setRingMuted(muted: boolean): void {
		this.ringMuted = muted;
		for (const c of this.calls.values()) {
			if (c.state !== 'ringing_in') continue;
			if (muted) this.stopTone(c);
			else this.ringTone(c);
		}
	}

	private networkChanged() {
		if (!this.ua || !this.everConnected || this.parting) return;
		// A socket over the old network may look open for a long time, and
		// the audio's path is gone: start a new socket at once, and the
		// calls restart ICE over it.
		if (this.liveCalls().length === 0 && this.registration === 'registered') return;
		this.log('network_changed');
		this.forceReconnect();
	}

	/** Drops the socket and connects again now; answered calls recover over the new one. */
	private forceReconnect() {
		if (!this.ua) return;
		this.markCallsRecovering();
		this.setRegistration('reconnecting', 'network');
		this.ua.reconnect();
		this.startRetry();
	}

	/**
	 * While calls or hang-ups wait for the socket, a connect attempt every
	 * few seconds, so they go out soon after the network or the server is
	 * back: the far end of a waiting hang-up is still connected (#2356).
	 */
	private startRetry() {
		if (this.retryTimer || !this.waitsForSocket()) return;
		this.retryTimer = setInterval(() => {
			if (!this.ua || this.registration === 'registered' || !this.waitsForSocket()) {
				this.stopRetry();
				return;
			}
			this.ua.connectNow();
		}, this.deps.retryEveryMs ?? 2000);
	}

	private waitsForSocket(): boolean {
		return this.liveCalls().some((c) => c.recovery === 'signalling') || (this.ua?.waitingHangups() ?? 0) > 0;
	}

	private stopRetry() {
		if (this.retryTimer) clearInterval(this.retryTimer);
		this.retryTimer = null;
	}

	// ---- Microphone and devices -----------------------------------------

	/** Asks for the microphone now, before a call needs it. */
	async requestMicrophone(): Promise<MicrophoneState> {
		try {
			await this.openMicrophone();
			if (!this.needsMicrophone()) this.releaseMicrophone();
		} catch {
			// state set by openMicrophone
		}
		return this.microphone;
	}

	/**
	 * The microphone request under way. Every call, answer, turn-on and
	 * change that needs the microphone meanwhile shares it: a second
	 * request next to it would open a second stream that no call holds
	 * and nothing closes.
	 */
	private micOpening: Promise<MediaStream> | null = null;

	private openMicrophone(again = false, pick?: string): Promise<MediaStream> {
		if (this.micStream && this.micStream.getAudioTracks().some((t) => t.readyState === 'live'))
			return Promise.resolve(this.micStream);
		this.micOpening ??= this.openMicrophoneOnce(again, pick).finally(() => {
			this.micOpening = null;
			this.hurried = false;
			this.onUrgent = null;
			this.askInstead = null;
		});
		return this.micOpening;
	}

	private async openMicrophoneOnce(again: boolean, pick?: string): Promise<MediaStream> {
		this.microphone = 'asking';
		this.emit();
		try {
			const stream = await (pick === undefined ? this.anyMicrophone(again) : this.pickedMicrophone(pick));
			if (pick !== undefined) this.micId = pick;
			this.micStream = stream;
			this.watchMicrophone(stream);
			this.emit();
			void this.loadDevices();
			return stream;
		} catch (err) {
			this.microphone = microphoneState(err);
			this.emit();
			throw this.microphoneError(err);
		}
	}

	private microphoneError(err: unknown): SoftphoneError {
		if (err instanceof SoftphoneError) return err;
		return microphoneState(err) === 'denied'
			? new SoftphoneError('microphone_denied')
			: new SoftphoneError('microphone_unavailable', undefined, microphoneProblem(err));
	}

	/** Another microphone when this one stops by itself: unplugged, or taken by another program. */
	private watchMicrophone(stream: MediaStream) {
		this.microphone = 'granted';
		for (const t of stream.getAudioTracks()) {
			t.enabled = !this.muted;
			t.addEventListener?.('ended', () => {
				// Firefox ends it so too when the person takes the permission back
				this.openedAt.clear();
				if (this.micStream !== stream || this.liveCalls().length === 0) return;
				this.broken.add(this.micId);
				void this.reopenMicrophone()
					.catch(() => undefined)
					.then(() => this.loadDevices());
			});
		}
	}

	/** A clone of the microphone for one call, off while muted or while the call is on hold. */
	private ownTrack(stream: MediaStream, c?: Call): MediaStreamTrack | null {
		const t = stream.getAudioTracks()[0];
		if (!t) return null;
		const own = t.clone();
		own.enabled = !(c ? c.muted : this.muted) && !c?.localHold && !c?.remoteHold && !c?.aside;
		return own;
	}

	private releaseMicrophone() {
		const old = this.micStream;
		this.micStream = null;
		this.close(old);
	}

	private async loadDevices() {
		try {
			const d = await this.deps.media.devices();
			this.microphones = d.microphones;
			this.speakers = d.speakers;
			const changed = this.defaults !== null && d.defaults !== undefined && this.defaults !== d.defaults;
			this.defaults = d.defaults ?? null;
			if (changed) this.broken.delete('');
			for (const id of this.broken) if (id && !d.microphones.some((m) => m.id === id)) this.broken.delete(id);
			this.followDevices(changed);
			this.emit();
		} catch {
			// No device list: the defaults stay usable
		}
	}

	/**
	 * Brings what is in use in line with the devices there are: a chosen one
	 * that went away is replaced by the default and comes back by itself, and
	 * the default is opened again when the system has another one.
	 */
	private followDevices(defaultChanged = false) {
		// Without permission a browser lists no device or no name: nothing is known then
		const listed = (list: AudioDevice[]) => list.some((d) => d.label !== '');
		const mic = findDevice(this.microphones, this.chosen.microphone);
		const speaker = findDevice(this.speakers, this.chosen.speaker);
		if (listed(this.microphones) && !this.pick) {
			const works = [mic?.id, ''].find(
				(id) => id !== undefined && !this.broken.has(id) && !this.slow.has(id)
			);
			const id = works ?? this.micId;
			const other = id !== this.micId || (id === '' && defaultChanged);
			this.micId = id;
			if (other) void this.reopenMicrophone().catch(() => undefined);
		}
		if (listed(this.speakers)) {
			const id = speaker?.id ?? '';
			if (id !== this.speakerId) this.useSpeaker(id);
			const ring = findDevice(this.speakers, this.chosen.ringer)?.id ?? '';
			if (ring !== this.ringerId) this.useRinger(ring);
		}
		const gone =
			(listed(this.microphones) && (!mic || this.broken.has(mic.id)) && this.chosen.microphone) ||
			(listed(this.speakers) && !speaker && this.chosen.speaker);
		this.deviceGone = gone ? gone.label : '';
	}

	private useSpeaker(id: string) {
		this.speakerId = id;
		for (const c of this.calls.values()) {
			void c.output.setSink(id).catch(() => undefined);
			if (c.state !== 'ringing_in') c.tone?.setSink?.(id);
		}
	}

	private useRinger(id: string) {
		this.ringerId = id;
		for (const c of this.calls.values()) if (c.state === 'ringing_in') c.tone?.setSink?.(id);
	}

	/** The person's choice of an earlier visit. */
	setChosenDevices(chosen: ChosenDevices): void {
		this.chosen = chosen;
		this.micId = chosen.microphone?.id ?? '';
		this.speakerId = chosen.speaker?.id ?? '';
		this.ringerId = chosen.ringer?.id ?? '';
		this.emit();
	}

	/** What the person chose, to keep over a reload. */
	get chosenDevices(): ChosenDevices {
		return this.chosen;
	}

	private choose(use: keyof ChosenDevices, id: string) {
		const list = use === 'microphone' ? this.microphones : this.speakers;
		const label = list.find((d) => d.id === id)?.label ?? '';
		this.chosen = { ...this.chosen, [use]: id ? { id, label } : null };
	}

	/** Opens one microphone, '' for the default. */
	private oneMicrophone(id: string, again: boolean): Promise<MediaStream> {
		const opening = this.deps.media.microphone(id, this.noise, again);
		opening.then(
			(stream) => this.openedAt.set(deviceOf(stream) ?? id, Date.now()),
			() => undefined
		);
		return opening;
	}

	private close(stream: MediaStream | null) {
		const id = stream && deviceOf(stream);
		if (id && this.openedAt.has(id)) this.openedAt.set(id, Date.now());
		stopAll(stream);
	}

	/**
	 * The microphone, or null when it takes longer than a call should wait:
	 * `sure` to come where it opens without a question.
	 */
	private async microphoneSoon(
		opening: Promise<MediaStream>
	): Promise<{ stream: MediaStream | null; sure: boolean }> {
		const sure = (await this.isGranted()) || this.openedLately(this.micId);
		const stream = await within(opening, sure ? DEVICE_WAIT_MS : QUESTION_WAIT_MS);
		return { stream: stream === LATE ? null : stream, sure };
	}

	/**
	 * Puts the microphone on a call that began with silence. One that can't be
	 * put on the call leaves it silent, and the note with its action stays;
	 * while one is sure to come the note is not there yet.
	 */
	private sendLater(c: Call, opening: Promise<MediaStream>, coming: boolean) {
		c.micComing = coming;
		const says = () => {
			c.micComing = false;
			this.emit();
		};
		const timer = coming ? setTimeout(says, NOTE_AFTER_MS) : undefined;
		void opening
			.then((s) => this.putMicrophone(c, this.micStream ?? s))
			.catch(() => undefined)
			.finally(() => {
				clearTimeout(timer);
				says();
			});
	}

	/** The browser says when it may use the microphone: what it says counts from then on. */
	private saysGranted = false;
	private saysSome = false;

	/** Whether the browser says that a microphone opens without a question to the person. */
	private async isGranted(): Promise<boolean> {
		const says = await this.deps.media.permission().catch(() => 'unknown');
		const granted = says === 'granted';
		// It said so before: the person took the permission back
		if (this.saysSome && says !== 'some') this.openedAt.clear();
		this.saysSome = says === 'some';
		this.saysGranted ||= granted;
		return granted;
	}

	/** When each microphone was opened or closed last on this page, by its id. */
	private openedAt = new Map<string, number>();

	/**
	 * Whether a microphone opens without a question in a browser that does not
	 * say so (Firefox). It asks for each one, and for the default it takes one
	 * that was open.
	 */
	private openedLately(id: string): boolean {
		if (this.saysGranted) return false;
		const live = this.micStream && deviceOf(this.micStream);
		if (live && (id === live || id === '')) return true;
		const times = id === '' ? [...this.openedAt.values()] : [this.openedAt.get(id) ?? -Infinity];
		return times.some((at) => Date.now() - at < OPENS_AGAIN_MS);
	}

	/**
	 * An emergency call needs a microphone: the search under way asks the next
	 * one sooner, and so does one that starts while the call has none.
	 */
	private hurried = false;

	private get urgent(): boolean {
		return this.hurried || this.liveCalls().some((c) => c.emergency && c.silence !== null);
	}

	private onUrgent: (() => void) | null = null;

	private hurry() {
		this.hurried = true;
		this.onUrgent?.();
	}

	/**
	 * Resolves when the next microphone should be asked too. `sure`: this one
	 * opens without a question. Beside a question only an emergency call asks.
	 */
	private patience(sure: boolean): Promise<typeof LATE> {
		return new Promise((resolve) => {
			const soon = () => setTimeout(() => resolve(LATE), sure ? DEVICE_WAIT_MS : URGENT_QUESTION_WAIT_MS);
			if (this.urgent) return void soon();
			const timer = sure ? setTimeout(() => resolve(LATE), HEADSET_WAIT_MS) : undefined;
			this.onUrgent = () => {
				clearTimeout(timer);
				soon();
			};
		});
	}

	/**
	 * Opens the microphone in use, and whatever works when it does not: the
	 * default, then each other one there is. One that neither opens nor fails
	 * holds no call up: the next one is asked beside it, the first to open is
	 * taken, and when the one the person means comes after all, the calls take
	 * it. Beside one that may still open an ordinary call asks for none that
	 * brings up a question. What the browser or the person refuses is refused for every one. One
	 * picked in the list takes the place of a question still open.
	 */
	private async anyMicrophone(again: boolean): Promise<MediaStream> {
		if (!again) {
			// Another call: the chosen one may work by now
			this.broken.clear();
			const chosen = this.chosen.microphone;
			this.micId = (this.microphones.length ? findDevice(this.microphones, chosen) : chosen)?.id ?? '';
		}
		const granted = await this.isGranted();
		const all = [...new Set([this.micId, '', ...this.microphones.map((d) => d.id)])];
		const works = all.filter((id) => !this.broken.has(id) && !this.slow.has(id));
		const left = works.length ? works : all;
		const sure = (id: string) => granted || this.openedLately(id);
		const asked = new Map<string, Promise<{ id: string; stream?: MediaStream; err?: unknown }>>();
		const wait = (id: string, opening: Promise<MediaStream>) =>
			asked.set(
				id,
				opening.then(
					(stream) => ({ id, stream }),
					(err: unknown) => ({ id, err })
				)
			);
		const leave = () => {
			for (const [id, opening] of asked) {
				this.slow.add(id);
				void opening.then(({ stream }) => this.lateMicrophone(id, stream ?? null));
			}
			asked.clear();
		};
		const ask = (): Promise<typeof LATE> | null => {
			// A question holds back every other microphone in Firefox, so an
			// emergency call takes one without a question first
			let at = asked.size === 0 && !this.urgent ? 0 : left.findIndex(sure);
			if (at < 0 && this.urgent) at = 0;
			const id = left[at];
			this.askInstead = id !== undefined && sure(id) ? null : instead;
			if (id === undefined) return left.length ? this.patience(false) : null;
			left.splice(at, 1);
			wait(id, this.oneMicrophone(id, again));
			return this.patience(sure(id));
		};
		let picked: (() => void) | undefined;
		let pick: Promise<typeof PICKED>;
		const instead = (id: string) => {
			leave();
			const opening = this.pickedMicrophone(id);
			wait(id, opening);
			picked?.();
			return opening;
		};
		let late = ask();
		let first: unknown;
		while (asked.size > 0) {
			pick = new Promise((resolve) => (picked = () => resolve(PICKED)));
			const got = await Promise.race([...asked.values(), pick, ...(late ? [late] : [])]);
			if (got === PICKED) continue;
			if (got === LATE) {
				late = ask();
				continue;
			}
			asked.delete(got.id);
			if (got.stream) {
				leave();
				this.micId = got.id;
				return got.stream;
			}
			first ??= got.err;
			if (microphoneState(got.err) === 'denied') {
				for (const opening of asked.values()) void opening.then(({ stream }) => stopAll(stream ?? null));
				throw got.err;
			}
			this.broken.add(got.id);
			// The last one asked failed: the next one now
			if ([...asked.keys()].length === 0 || late === null) late = ask() ?? late;
		}
		throw first ?? new DOMException('no microphone opened', 'NotReadableError');
	}

	/** Asks for this microphone in place of the one that may never open: the browser asks the person, or no other is left. */
	private askInstead: ((id: string) => Promise<MediaStream>) | null = null;

	/**
	 * A microphone came after another one was taken: the calls, and one that
	 * is just being placed or answered, take the one the person means. Any
	 * other closes.
	 */
	private lateMicrophone(id: string, stream: MediaStream | null) {
		this.slow.delete(id);
		if (!stream) this.broken.add(id);
		const chosen = this.chosen.microphone;
		const meant = (findDevice(this.microphones, chosen) ?? chosen)?.id ?? '';
		if (stream && meant === id && id !== this.micId && this.needsMicrophone() && this.micStream) {
			this.micId = id;
			void this.useStream(stream).catch(() => undefined);
		} else stopAll(stream);
		this.followDevices();
		this.emit();
	}

	/** Calls that are being placed or answered and are not live yet */
	private starting = 0;

	private needsMicrophone(): boolean {
		return this.starting > 0 || this.liveCalls().length > 0;
	}

	/** Takes another microphone, also during calls, which keep the one they have until it is open. */
	async selectMicrophone(id: string): Promise<void> {
		const chosen = this.chosen;
		this.choose('microphone', id);
		const choice = this.chosen;
		this.broken.delete(id);
		this.slow.delete(id);
		if (!this.sendsMicrophone()) {
			this.micId = id;
			this.emit();
			return;
		}
		this.pick = { id };
		const mine = this.pick;
		this.emit();
		try {
			await this.reopenMicrophone(id);
		} catch (err) {
			// Another choice meanwhile stands
			if (this.chosen !== choice) return;
			this.chosen = chosen;
			throw err;
		} finally {
			if (this.pick === mine) {
				this.pick = null;
				this.followDevices();
				this.emit();
			}
		}
	}

	/** Whether a call sends the microphone, or silence until it has one */
	private sendsMicrophone(): boolean {
		return (
			this.micStream !== null || this.micOpening !== null || this.liveCalls().some((c) => c.silence !== null)
		);
	}

	/**
	 * Turns the browser's noise suppression on or off, also during calls
	 * (#671): the microphone opens again with it. On by default.
	 */
	async setNoiseSuppression(on: boolean): Promise<void> {
		if (on === this.noise) return;
		this.noise = on;
		this.emit();
		await this.reopenMicrophone();
	}

	/** The microphone picked in the list while it opens: the list of devices changes none meanwhile. */
	private pick: { id: string } | null = null;

	/** Counts the changes of microphone: one that opens after the next was asked for is closed. */
	private reopening = 0;

	/** Opens the microphone again in place of the one the calls send: the one the person picks now, or as chosen before. */
	private async reopenMicrophone(pick?: string): Promise<void> {
		if (pick !== undefined && this.askInstead) {
			const opening = this.askInstead(pick);
			try {
				await opening;
				await this.micOpening;
			} catch (err) {
				throw this.microphoneError(err);
			}
			return;
		}
		// A request under way opens the microphone chosen before: let it
		// settle, then open this one in place of it
		if (this.micOpening) await this.micOpening.catch(() => undefined);
		const live = this.micStream?.getAudioTracks().some((t) => t.readyState === 'live') ?? false;
		if (live) {
			// The calls, and one that starts meanwhile, have the old one until the new one is open
			const turn = ++this.reopening;
			let stream: MediaStream;
			try {
				stream = await (pick === undefined ? this.anyMicrophone(true) : this.pickedMicrophone(pick));
			} catch (err) {
				throw this.microphoneError(err);
			}
			if (turn !== this.reopening) return stopAll(stream);
			if (pick !== undefined) this.micId = pick;
			return this.useStream(stream);
		}
		// A silent emergency call takes the chosen microphone too (P84a)
		const silent = this.liveCalls().some((c) => c.silence !== null);
		if (!this.micStream && !silent) return;
		this.micStream = null;
		await this.useStream(await this.openMicrophone(true, pick));
	}

	/** The microphone the person picked and no other; one that opens too late is closed. */
	private async pickedMicrophone(id: string): Promise<MediaStream> {
		const sure = (await this.isGranted()) || this.openedLately(id);
		const opening = this.oneMicrophone(id, true);
		// Firefox asks for each microphone anew
		const stream = await (sure ? within(opening, CHOICE_WAIT_MS) : opening);
		if (stream !== LATE) return stream;
		opening.then(stopAll, () => undefined);
		throw new SoftphoneError('microphone_unavailable');
	}

	/** Sends this microphone on every call, in place of the one before. */
	private async useStream(stream: MediaStream): Promise<void> {
		const old = this.micStream;
		if (old !== stream) {
			this.micStream = stream;
			this.watchMicrophone(stream);
		}
		// Each call its own clone: the SIP library switches a call's track
		// off while that call is on hold, which must not reach the others.
		// A call that ended meanwhile, or whose track could not be
		// replaced, keeps no new clone.
		const results = await Promise.allSettled(this.liveCalls().map((c) => this.putMicrophone(c, stream)));
		// No call sends the old microphone's original track
		if (old !== stream) this.close(old);
		if (!this.needsMicrophone()) this.releaseMicrophone();
		const failed = results.find((r) => r.status === 'rejected');
		if (failed) throw failed.reason;
	}

	/**
	 * Sends the microphone on a call from now on, in place of its old
	 * track or its silence; the call's own track is off while the call is
	 * muted or held. A call that ended meanwhile takes nothing, and the
	 * microphone closes when no call is left (P84a). A track that can't be
	 * put on the call is stopped, and the call keeps what it sent.
	 */
	private async putMicrophone(c: Call, stream: MediaStream): Promise<void> {
		if (c.state === 'ended') {
			if (!this.needsMicrophone()) this.releaseMicrophone();
			return;
		}
		const own = this.ownTrack(stream, c);
		if (!own) return;
		try {
			await c.session.replaceTrack(own);
		} catch (err) {
			own.stop();
			throw err;
		}
		// The call may have ended while the track was replaced
		if ((c.state as CallState) === 'ended') {
			own.stop();
			if (!this.needsMicrophone()) this.releaseMicrophone();
			return;
		}
		c.micTrack?.stop();
		c.micTrack = own;
		c.silence?.stop();
		c.silence = null;
		this.emit();
	}

	/** Plays calls on another speaker, also during calls. */
	async selectSpeaker(id: string): Promise<void> {
		this.choose('speaker', id);
		this.useSpeaker(id);
		this.followDevices();
		this.emit();
	}

	/** Rings on another speaker from the next ring on. */
	selectRinger(id: string): void {
		this.choose('ringer', id);
		this.useRinger(id);
		this.emit();
	}

	/** Rings this loud from the next ring on, 0 to 1. */
	setRingVolume(volume: number): void {
		this.ringVolume = Math.min(1, Math.max(0, volume));
		this.emit();
	}

	/**
	 * Turns the microphone off or on in a call, the current one unless told
	 * otherwise. While an emergency call is up it counts for that call alone, and
	 * a mute of an emergency call always does. Else it counts for every call, so
	 * that the person stays muted when they turn to another one.
	 */
	setMuted(muted: boolean, id = this.current): void {
		const c = id ? this.calls.get(id) : undefined;
		const up = c && c.state !== 'ended' ? c : null;
		if (!up?.emergency) {
			this.muted = muted;
			for (const t of this.micStream?.getAudioTracks() ?? []) t.enabled = !muted;
		}
		const live = this.liveCalls();
		const alone = up && live.some((o) => o.emergency);
		for (const o of alone ? [up] : live) this.muteCall(o, muted);
		this.emit();
	}

	private muteCall(c: Call, muted: boolean) {
		c.muted = muted;
		// The SIP library too, or a resume turns the microphone on again
		c.session.setMuted(muted);
		this.syncMic(c);
	}

	// ---- Calls ----------------------------------------------------------

	private liveCalls(): Call[] {
		return [...this.calls.values()].filter((c) => c.state !== 'ended');
	}

	private get(id: string): Call {
		const c = this.calls.get(id);
		if (!c || c.state === 'ended') throw new Error(`softphone: no call ${id}`);
		return c;
	}

	private add(session: SipSession, state: CallState): Call {
		const output = this.deps.media.output();
		if (this.speakerId) void output.setSink(this.speakerId).catch(() => undefined);
		const c: Call = {
			id: session.id,
			session,
			direction: session.direction,
			state,
			remote: { ...session.remote },
			answeredAt: null,
			endedAt: null,
			end: null,
			remoteHold: false,
			localHold: false,
			transferring: false,
			transferredOk: false,
			partner: null,
			recovery: null,
			recoveringSince: null,
			recoverTimer: null,
			stalls: 0,
			mediaLost: false,
			relayOnly: false,
			pairId: null,
			pairResponses: null,
			pairBytes: null,
			transportAt: 0,
			qualityAt: null,
			tracker: new QualityTracker(),
			early: false,
			aside: false,
			quiet: false,
			muted: this.muted,
			putAside: false,
			beside: false,
			agreed: '',
			waits: false,
			answers: false,
			silence: null,
			startedSilent: false,
			micComing: false,
			micTrack: null,
			camTrack: null,
			farVideo: null,
			output,
			tone: null,
			quality: null,
			moving: false,
			emergency: false,
			callBack: session.callBack,
			referAccepted: false,
			handedOverUntil: null,
			summarySent: false
		};
		this.calls.set(c.id, c);
		this.order.push(c.id);
		session.setMuted(c.muted);
		session.on('track', (stream) => c.output.play(stream));
		session.on('video', (stream) => {
			c.farVideo = c.state === 'ended' ? null : stream;
			this.emit();
		});
		session.on('progress', (early) => {
			if (c.state !== 'dialing' && c.state !== 'ringing_out') return;
			c.state = 'ringing_out';
			c.early ||= early;
			this.emit();
		});
		session.on('accepted', () => {
			this.stopTone(c);
			if (c.state !== 'ended') c.state = 'connecting';
			this.emit();
		});
		session.on('confirmed', () => {
			this.stopTone(c);
			if (c.state === 'ended') return;
			c.answeredAt ??= this.now();
			c.transportAt = this.now();
			c.pairId = null;
			c.pairResponses = null;
			c.pairBytes = null;
			// Meanwhile the person went back to another call, or dials one: only
			// one is heard. An emergency service never waits
			const other = (o: Call) => o.id !== c.id && !o.localHold && (talks(o) || o.id === this.current);
			const waits = !c.emergency && !c.beside && this.current !== c.id && this.liveCalls().some(other);
			if (waits && !c.localHold) this.putAside(c);
			else if (!c.recovery) c.state = this.talkingState(c);
			this.startStats();
			this.emit();
		});
		session.on('ended', (e) => {
			// Asterisk may hang up the transferred leg before its NOTIFY of
			// the transfer's success reaches the browser (#2492): a hang-up
			// from the far end once it took the REFER is the transfer's
			if (e.by === 'remote' && c.transferring && c.referAccepted) {
				this.log('transfer_ended_by_far_end', { call: c.id });
				this.transferEnded(c);
				return;
			}
			if (e.by === 'remote' && c.handedOverUntil !== null && this.now() < c.handedOverUntil) {
				this.finish(c, 'transferred');
				return;
			}
			this.finish(c, endReason(e, c));
		});
		session.on('remoteHold', (held) => {
			c.remoteHold = held;
			if (held) this.stopCamera(c);
			if (c.state !== 'ended' && c.state !== 'recovering') c.state = this.talkingState(c);
			this.emit();
		});
		session.on('renegotiated', (ok) => this.renegotiated(c, ok));
		session.on('connectionState', (st) => {
			this.log('connection_state', { call: c.id, ...st });
			if ((st.ice === 'failed' || st.ice === 'disconnected') && c.answeredAt !== null && c.state !== 'ended')
				void this.checkCall(c, st.ice);
		});
		session.on('transferAccepted', () => {
			if (c.transferring) c.referAccepted = true;
		});
		session.on('transferResult', (ok) => {
			c.referAccepted = false;
			if (!ok) {
				this.transferRefused(c);
				return;
			}
			this.transferred(c);
		});
		return c;
	}

	/** The far end now talks to the new party: our legs are done. */
	private transferred(c: Call) {
		c.transferring = false;
		c.referAccepted = false;
		c.transferredOk = true;
		const partner = c.partner ? this.calls.get(c.partner) : undefined;
		for (const leg of [c, partner]) {
			if (!leg || leg.state === 'ended') continue;
			leg.transferredOk = true;
			// Ended first: the SIP library reports its own hang-up at once, as a local end
			this.finish(leg, 'transferred');
			leg.session.hangup();
		}
		this.emit();
	}

	/**
	 * The far end hung up after it took the REFER, and the result is not
	 * here: the transfer connected the two, or the far side hung up just
	 * before a refusal (#2580). The consultation call stays with the
	 * person: the server hangs it up itself when the transfer went
	 * through (replacedLegGrace, 2 seconds).
	 */
	private transferEnded(c: Call) {
		const consult = c.partner ? this.calls.get(c.partner) : undefined;
		if (consult && consult.state !== 'ended') consult.handedOverUntil = this.now() + HANDED_OVER_MS;
		c.transferring = false;
		c.referAccepted = false;
		this.finish(c, 'transferred');
	}

	/** The far end refused the transfer: both calls stay with the person. */
	private transferRefused(c: Call) {
		const consult = c.partner ? this.calls.get(c.partner) : undefined;
		if (consult) consult.handedOverUntil = null;
		c.partner = null;
		c.transferring = false;
		c.transferredOk = false;
		// Shown as transferred when it ended before this answer
		if (c.state === 'ended' && c.end === 'transferred') c.end = 'remote';
		this.emit();
	}

	private talkingState(c: Call): CallState {
		if (c.localHold) return 'held';
		if (c.remoteHold) return 'remote_held';
		return 'active';
	}

	private stopTone(c: Call) {
		c.tone?.stop();
		c.tone = null;
	}

	private finish(c: Call, reason: EndReason) {
		if (c.state === 'ended') return;
		this.dropPending(c);
		this.stopTone(c);
		if (c.recoverTimer) clearTimeout(c.recoverTimer);
		c.recoverTimer = null;
		c.recovery = null;
		c.recoveringSince = null;
		c.state = 'ended';
		// The engine hangs up the old device once another one took the call.
		const moved = c.moving && reason !== 'local' && reason !== 'microphone';
		c.end = c.transferredOk ? 'transferred' : moved ? 'moved' : reason;
		c.endedAt = this.now();
		c.output.stop();
		c.micTrack?.stop();
		c.micTrack = null;
		this.stopCamera(c);
		c.farVideo = null;
		c.silence?.stop();
		c.silence = null;
		this.sendSummary(c);
		if (this.current === c.id) {
			const live = this.liveCalls();
			// The one the person talks in, before one on hold
			const next =
				live.find(talks) ??
				live.find((o) => o.state === 'held') ??
				live.find((o) => o.state !== 'ringing_in');
			this.current = next?.id ?? null;
		}
		if (this.liveCalls().length === 0) {
			this.releaseMicrophone();
			this.stopStats();
			this.stopRetry();
		}
		if (this.parting && !this.emergencyCallUp()) this.parted();
		this.emit();
		setTimeout(() => {
			this.calls.delete(c.id);
			this.order = this.order.filter((id) => id !== c.id);
			this.emit();
		}, ENDED_KEEP_MS);
	}

	/** Holds every other live call before one becomes the current, but never an emergency call. */
	private holdOthers(except: string | null) {
		// Back in an emergency call, a call taken beside it goes on
		const toEmergency = except !== null && !!this.calls.get(except)?.emergency;
		for (const o of this.liveCalls()) {
			if (o.id === except || o.localHold || o.emergency || (toEmergency && o.beside)) continue;
			if (talks(o)) this.putAside(o);
		}
	}

	private putAside(c: Call) {
		this.holdNow(c);
		c.putAside = true;
		c.beside = false;
	}

	/**
	 * The person turns to a call. Beside an emergency call that one stays the
	 * current, with its Mute and Hang up, and the other is heard beside it. A new
	 * one hears the person also when they had muted themselves in a call before;
	 * one they come back to stays muted when it was.
	 */
	private turnTo(c: Call) {
		const emergency = c.emergency ? null : this.emergencyBeside(c.id);
		if (!emergency) {
			// A new call starts as the person's other calls are
			if (!c.emergency && c.answeredAt === null && c.muted !== this.muted) this.muteCall(c, this.muted);
			c.beside = false;
			this.current = c.id;
			return;
		}
		c.beside = true;
		c.agreed = emergency.id;
		if (!c.muted || c.answeredAt !== null) return;
		this.muteCall(c, false);
	}

	/**
	 * Only the current call is heard and hears the person. An emergency call
	 * always is and does, and so does a call the person took beside it.
	 * Another one that is up is on hold; one that
	 * still rings out can't be, so its sound (an announcement, the far end's
	 * ringback) and its microphone go off here.
	 */
	private onlyCurrentIsHeard() {
		const live = this.liveCalls();
		const inCall = live.some((c) => c.id === this.current);
		const emergency = live.some((c) => c.emergency);
		for (const c of live) {
			if (!emergency) c.beside = false;
			const other = inCall && c.id !== this.current && !c.emergency;
			const aside = other && !c.beside && c.direction === 'outgoing' && c.answeredAt === null;
			const quiet = aside || (other && c.localHold);
			if (quiet !== c.quiet) c.output.mute((c.quiet = quiet));
			if (aside !== c.aside) {
				c.aside = aside;
				if (!aside) this.syncMic(c);
			}
			// Each time: turning the microphone on again turns it on in every call
			if (aside && c.micTrack) c.micTrack.enabled = false;
			if (c.state === 'ringing_in') this.ringTone(c);
			if (c.state !== 'ringing_out') continue;
			if (aside || c.early) this.stopTone(c);
			else if (c.id === this.current || c.emergency || c.beside)
				c.tone ??= this.deps.media.tone('ringback', this.speakerId);
		}
	}

	/** An incoming call rings, but beside an emergency call it gives one quiet sign and no more. */
	private ringTone(c: Call) {
		if (this.liveCalls().some((o) => o.emergency && o.id !== c.id)) {
			if (c.waits) return;
			this.stopTone(c);
			c.waits = true;
			if (this.ringMuted) return;
			const tone = this.deps.media.tone('waiting', this.speakerId);
			c.tone = tone;
			setTimeout(() => {
				if (c.tone === tone) this.stopTone(c);
			}, WAITING_TONE_MS);
			return;
		}
		if (c.waits) this.stopTone(c);
		c.waits = false;
		if (this.ringMuted || c.answers) this.stopTone(c);
		else c.tone ??= this.deps.media.tone('ring', this.ringerId, this.ringVolume);
	}

	/**
	 * Asks the person whether they take another call beside their emergency
	 * call: `other`, or one they dial (null). `emergencyNumber`: that one is
	 * an emergency number.
	 */
	askBeside:
		((emergency: string, other: string | null, emergencyNumber: boolean) => Promise<BesideAnswer>) | null =
		null;

	/**
	 * The desktop app, as the person's emergency call may be on another phone
	 * system, whose calls this page doesn't know. `ask`: whether they may turn
	 * to a call (null: one they dial). `emergencyDialled`: an emergency number
	 * goes out, which waits for nobody. Null in a browser.
	 */
	elsewhere: { ask: (other: string | null) => Promise<boolean>; emergencyDialled: () => void } | null = null;

	/**
	 * The emergency call that is up beside `other`. One that still rings
	 * counts too, as the service may play an announcement by then, but it
	 * never stands in the way of dialling an emergency number again.
	 */
	private emergencyBeside(other: string | null, dialsEmergency = false): Call | null {
		return (
			this.liveCalls().find(
				(c) => c.emergency && c.id !== other && !c.localHold && (c.answeredAt !== null || !dialsEmergency)
			) ?? null
		);
	}

	/** What the person says to another call beside their emergency call; without one there is nothing to ask. */
	private async beside(other: string | null, dialsEmergency = false): Promise<BesideAnswer> {
		const c = this.emergencyBeside(other, dialsEmergency);
		const agreed = other !== null && c !== null && this.calls.get(other)?.agreed === c.id;
		const answer = c && !agreed ? ((await this.askBeside?.(c.id, other, dialsEmergency)) ?? 'stay') : 'take';
		if (answer === 'stay' || !this.elsewhere) return answer;
		if (dialsEmergency) {
			this.elsewhere.emergencyDialled();
			return answer;
		}
		return (await this.elsewhere.ask(other)) ? answer : 'stay';
	}

	/**
	 * Whether a number the person dialled goes out, or a held call goes on:
	 * they said so, or the emergency call was over before they did, soon
	 * enough that they still expect it. An emergency number always goes out.
	 */
	private async goesOn(other: string | null, dialsEmergency = false): Promise<boolean> {
		const asked = this.now();
		const answer = await this.beside(other, dialsEmergency);
		return (
			answer === 'take' || (answer === 'over' && (dialsEmergency || this.now() - asked < BESIDE_COUNTS_MS))
		);
	}

	private incoming(session: SipSession) {
		// It rings on the person's other devices; an answer here, also a
		// refusal, would end that
		if (this.parting || this.closing) return;
		const c = this.add(session, 'ringing_in');
		const take = session.takeId;
		const until = take ? this.takes.get(take) : undefined;
		if (take && until !== undefined) {
			this.takes.delete(take);
			if (until >= this.now()) {
				// This device asked for the call: it answers by itself.
				c.answers = true;
				this.emit();
				void this.answer(c.id).then(
					() => {
						// The person stays in their emergency call: this one waits like any other
						c.answers = false;
						this.emit();
					},
					() => undefined
				);
				return;
			}
		}
		this.emit();
	}

	/**
	 * Takes the engine's call `callId` here when it rings with the take mark
	 * within `ms` (docs/own-devices.md): only a call this device asked for
	 * answers by itself.
	 */
	expectTake(callId: string, ms = 30_000): void {
		this.takes.set(callId, this.now() + ms);
	}

	/** Forgets a take that did not happen. */
	cancelTake(callId: string): void {
		this.takes.delete(callId);
	}

	/**
	 * Marks a call as moving to another device of the person: when the
	 * engine hangs it up here, it ended as moved, not as hung up.
	 */
	markMoving(id: string, moving: boolean): void {
		const c = this.calls.get(id);
		if (c && c.state !== 'ended') c.moving = moving;
		if (c && moving) this.stopCamera(c);
	}

	/**
	 * What a dialled string goes out as: the string as a SIP target, or,
	 * when it is none but the server reads it as an emergency number (a
	 * pause or tones after it, an extension written down, a plus after
	 * more than one code: 112p4, "112 ext 5", #31#*31#+49112), the bare
	 * emergency number (P158a (5)). Null for anything else.
	 */
	dialTargetOf(input: string): string | null {
		return dialTarget(input) ?? emergencyNumber(input, this.emergencyList);
	}

	/**
	 * The emergency number a dialled string is, by the server's list (or
	 * every country's without it), or null: what the dial pad needs to say
	 * that this phone cannot reach the emergency services while it is not
	 * registered (#1904). It reads the string as call() does, so 112p4 is
	 * one too.
	 */
	emergencyNumberOf(input: string): string | null {
		const target = this.dialTargetOf(input);
		return target ? emergencyNumber(target, this.emergencyList) : null;
	}

	/**
	 * The server's emergency numbers (GET /api/emergency/numbers); null
	 * while they are not known, and then every country's count (P90).
	 */
	setEmergencyList(list: EmergencyList | null): void {
		this.emergencyList = list;
	}

	/**
	 * Places a call. Resolves with its id once the INVITE is out. An
	 * emergency call is never refused for the microphone (P84): without
	 * it the call sends silence and says so until turnOnMicrophone.
	 * callerId, when set, asks the server to show that number on an
	 * outside call (X-NeoPBX-Caller-ID); the server shows it only when the
	 * extension may, and never on an emergency call (#402).
	 */
	async call(input: string, callerId = ''): Promise<string> {
		const target = this.dialTargetOf(input);
		if (!target) throw new Error('softphone: not a number');
		if (!this.ua || this.registration !== 'registered' || this.parting || this.closing) {
			// No call can leave without the registration: for an emergency
			// number the person is told to use another phone, and the web
			// caller tries to connect again at once (#1904)
			if (emergencyNumber(target, this.emergencyList) !== null) {
				this.recoverConnection();
				throw new SoftphoneError('emergency_unavailable');
			}
			throw new SoftphoneError(this.error === 'viewing_as' ? 'viewing_as' : 'network');
		}
		const dialsEmergency = emergencyNumber(target, this.emergencyList) !== null;
		if (!(await this.goesOn(null, dialsEmergency))) throw new StayedInCall();
		// The server says whether this is an emergency call while the
		// microphone opens; a call that gets its microphone needs no answer
		const asked = this.askEmergency(target);
		if (dialsEmergency) this.hurry();
		this.starting++;
		try {
			return await this.place(target, callerId, asked);
		} finally {
			this.starting--;
			if (this.starting === 0) this.hurried = false;
			if (!this.needsMicrophone() && !this.micOpening) this.releaseMicrophone();
		}
	}

	private async place(
		target: string,
		callerId: string,
		asked: ReturnType<Softphone['askEmergency']>
	): Promise<string> {
		const opening = this.openMicrophone();
		// A call waits at most a second for the microphone before it is
		// known whether it may go out without one (P84a). Where it opens
		// without a question it is sure to come, and the call goes out
		const dialsEmergency = emergencyNumber(target, this.emergencyList) !== null;
		const soon = this.microphoneSoon(opening);
		soon.catch(() => undefined);
		const first = await Promise.race([
			(dialsEmergency ? opening.then((stream) => ({ stream, sure: true })) : soon).then(
				({ stream: s }) => ({ s, coming: s === null }),
				() => ({ s: null, coming: false })
			),
			new Promise<null>((r) => setTimeout(() => r(null), MIC_WAIT_MS))
		]);
		let stream: MediaStream | null = null;
		let late: Promise<MediaStream> | null = null;
		let isEmergency = dialsEmergency;
		const coming = first?.coming === true;
		if (first?.s) {
			// One that came meanwhile and is the one the person means
			stream = this.micStream ?? first.s;
			asked.abort();
		} else if (coming) {
			late = opening;
		} else {
			// The server's answer within the second wins; without one the
			// softphone reads the number itself (P90)
			const server = await asked.answer;
			const emergency = server ?? emergencyNumber(target, this.emergencyList) !== null;
			isEmergency = emergency;
			if (!emergency) {
				const s = (await soon).stream;
				if (s) stream = this.micStream ?? s;
				else late = opening;
			} else if (first === null) late = opening;
			else void opening.catch(() => undefined);
		}
		// The socket may have gone while the microphone opened
		if (!this.ua) {
			void late?.catch(() => undefined);
			if (!this.needsMicrophone()) this.releaseMicrophone();
			throw new SoftphoneError('network');
		}
		this.holdOthers(null);
		const own = stream ? this.ownTrack(stream) : null;
		const silence = own ? null : this.deps.media.silence();
		const session = this.ua.call(
			target,
			silence ? silence.stream : this.deps.media.streamOf(own as MediaStreamTrack),
			callerId ? [`X-NeoPBX-Caller-ID: ${callerId}`] : undefined
		);
		const c = this.add(session, 'dialing');
		c.emergency = isEmergency;
		c.micTrack = own;
		// A mute from the call before does not count for the emergency service
		if (isEmergency && c.muted) this.muteCall(c, false);
		c.silence = silence;
		c.startedSilent = silence !== null && !coming;
		if (late) this.sendLater(c, late, coming);
		if (coming) {
			// The server knows an emergency number this phone does not
			void asked.answer.then((yes) => {
				if (!yes) return;
				this.hurry();
				this.setEmergency(c.id);
				c.micComing = false;
				this.emit();
			});
		}
		if (!c.remote.number) c.remote.number = target;
		this.turnTo(c);
		this.emit();
		return c.id;
	}

	/**
	 * The server's answer whether a dialled string is an emergency call
	 * from this device: true or false within MIC_WAIT_MS, else null (no
	 * check, no answer in time, an error). abort ends the question.
	 */
	private askEmergency(target: string): { answer: Promise<boolean | null>; abort(): void } {
		const check = this.deps.checkEmergency;
		const ctl = new AbortController();
		if (!check) return { answer: Promise.resolve(null), abort: () => undefined };
		const answer = new Promise<boolean | null>((resolve) => {
			const timer = setTimeout(() => {
				ctl.abort();
				resolve(null);
			}, MIC_WAIT_MS);
			check(target, this.creds?.device_id ?? null, ctl.signal).then(
				(yes) => {
					clearTimeout(timer);
					resolve(yes);
				},
				() => {
					clearTimeout(timer);
					resolve(null);
				}
			);
		});
		return { answer, abort: () => ctl.abort() };
	}

	/**
	 * Asks for the microphone during an emergency call that went out
	 * without it, and sends it on that call from then on.
	 */
	async turnOnMicrophone(id: string): Promise<void> {
		const c = this.get(id);
		const stream = await this.openMicrophone();
		await this.putMicrophone(c, stream);
	}

	/** Answers a ringing call; the current call goes on hold. Beside an emergency call, which stays up, it asks first. */
	async answer(id: string): Promise<void> {
		const c = this.get(id);
		if (c.state !== 'ringing_in') return;
		// It rings on meanwhile, and may be over by then. When the emergency
		// call is over first, nothing stands against the person's Answer
		if (
			(this.emergencyBeside(id) || this.elsewhere) &&
			((await this.beside(id)) === 'stay' || (c.state as CallState) !== 'ringing_in')
		)
			return;
		let stream: MediaStream | null;
		let opening: Promise<MediaStream>;
		let sure: boolean;
		this.starting++;
		try {
			opening = this.openMicrophone();
			const soon = await this.microphoneSoon(opening);
			stream = soon.stream && (this.micStream ?? soon.stream);
			sure = soon.sure;
		} catch (err) {
			this.stopTone(c);
			c.session.hangup();
			this.finish(c, 'microphone');
			throw err;
		} finally {
			this.starting--;
		}
		// The caller may have given up while the microphone opened
		if ((c.state as CallState) !== 'ringing_in') {
			void opening.catch(() => undefined);
			if (!this.needsMicrophone()) this.releaseMicrophone();
			return;
		}
		this.stopTone(c);
		this.holdOthers(c.id);
		c.state = 'connecting';
		this.turnTo(c);
		const own = stream ? this.ownTrack(stream, c) : null;
		c.micTrack = own;
		c.silence = stream ? null : this.deps.media.silence();
		const media = own ? this.deps.media.streamOf(own) : (c.silence?.stream ?? (stream as MediaStream));
		if (!stream) this.sendLater(c, opening, sure);
		// During a restart the answer waits for the new socket and the call
		// shows as connecting until then
		if (this.registration === 'registered') c.session.answer(media);
		else this.wait(c, 'answer', media);
		this.emit();
	}

	/**
	 * Declines a ringing call (603, which declines it on every device of
	 * the person), cancels a call that rings out, or hangs up.
	 */
	/**
	 * Turns the person's camera on in a talking call (#396), asking the
	 * browser for it now. The server says when a call may carry video; the
	 * call screen offers the camera only then.
	 */
	async turnOnCamera(id: string): Promise<void> {
		const c = this.get(id);
		if (c.camTrack || c.state !== 'active') return;
		let stream: MediaStream;
		try {
			stream = await this.deps.media.camera();
		} catch (err) {
			throw new SoftphoneError(microphoneState(err) === 'denied' ? 'camera_denied' : 'camera_unavailable');
		}
		const track = stream.getVideoTracks()[0];
		if (!track) throw new SoftphoneError('camera_unavailable');
		// Hung up, held or moved while the browser asked
		if (this.calls.get(id) !== c || c.state !== 'active') {
			track.stop();
			return;
		}
		c.camTrack = track;
		this.emit();
		if (!(await c.session.setVideo(track))) {
			if (c.camTrack === track) {
				track.stop();
				c.camTrack = null;
				this.emit();
			}
			throw new SoftphoneError('camera_unavailable');
		}
	}

	/** Turns the person's camera off; the call goes on with audio. */
	turnOffCamera(id: string): void {
		const c = this.get(id);
		if (!c.camTrack) return;
		this.stopCamera(c);
		this.emit();
		void c.session.setVideo(null).catch(() => undefined);
	}

	/** The pictures of a call: the person's own camera and the far side's. */
	videoOf(id: string): { own: MediaStream | null; far: MediaStream | null } {
		const c = this.calls.get(id);
		return {
			own: c?.camTrack ? this.deps.media.streamOf(c.camTrack) : null,
			far: c?.farVideo ?? null
		};
	}

	/** Stops the camera without a re-INVITE: hold, a move or the end send one of their own. */
	private stopCamera(c: Call) {
		c.camTrack?.stop();
		c.camTrack = null;
	}

	hangup(id: string): void {
		const c = this.get(id);
		const answering = this.pending.get(c.id)?.kind === 'answer';
		if (c.state === 'ringing_in') c.session.decline();
		// An answer that waited never went out: the call still rings there
		else if (answering) c.session.decline();
		else c.session.hangup();
		this.finish(c, 'local');
		const waiting = this.ua?.waitingHangups() ?? 0;
		if (this.registration !== 'registered') this.hangupByPerson = true;
		if (this.registration !== 'registered')
			this.log('hangup_waits', { call: c.id, waiting, restart: this.restartSince !== null });
		// With no socket the hang-up waits. During a restart the person is
		// told only if the socket does not come back in time (socketLost).
		if (this.registration !== 'registered' && this.restartSince === null && waiting > 0) {
			this.say('hangup_not_sent');
			this.startRetry();
		}
	}

	/**
	 * Ends this tab's calls before the person signs out (#1834): the
	 * server closes the SIP socket with the session, so a hang-up still on
	 * its way would leave the far end connected. Resolves once the
	 * hang-ups were answered, or after maxMs. A call that rings here is
	 * left alone: it goes on ringing on the person's other devices. So is
	 * an emergency call, which outlives the session (endSession).
	 */
	async endCalls(maxMs = 5000): Promise<void> {
		const ua = this.ua;
		const calls = this.liveCalls().filter((c) => c.state !== 'ringing_in' && !outlives(c));
		if (!ua || calls.length === 0) return;
		for (const c of calls) this.hangup(c.id);
		let timer: ReturnType<typeof setTimeout> | undefined;
		await Promise.race([ua.settled(), new Promise<void>((r) => (timer = setTimeout(r, maxMs)))]);
		clearTimeout(timer);
	}

	hold(id: string): void {
		const c = this.get(id);
		if (c.localHold || !['active', 'remote_held', 'recovering'].includes(c.state) || c.answeredAt === null)
			return;
		this.holdNow(c);
		this.emit();
	}

	/** Holds a call; with no socket the re-INVITE waits, and the microphone is off at once. */
	private holdNow(c: Call) {
		c.tracker.restart(null);
		this.stopCamera(c);
		c.localHold = true;
		if (this.canSignal(c)) c.session.hold();
		else this.wait(c, 'hold');
		if (c.state !== 'recovering') c.state = 'held';
	}

	/** Talks in a held call again; the others go on hold. `asked`: the person said already that they take it beside an emergency call. */
	resume(id: string, asked = false): void {
		const c = this.get(id);
		if (!c.localHold) return;
		if (!asked && this.asksFirst(c)) {
			this.turnToOnceAsked(id);
			return;
		}
		this.holdOthers(c.id);
		this.takeOffHold(c);
		this.turnTo(c);
		this.emit();
	}

	private takeOffHold(c: Call) {
		c.localHold = c.putAside = false;
		// Transport gets a fresh window after local hold ends.
		c.transportAt = this.now();
		if (this.canSignal(c)) c.session.unhold();
		else this.wait(c, 'resume');
		if (!c.recovery) c.state = this.talkingState(c);
	}

	// ---- Actions that wait for the socket (#2356) -------------------------

	/** Whether the call's signalling can go out now: registered, and the call does not recover. */
	private canSignal(c: Call): boolean {
		return this.registration === 'registered' && c.recovery === null;
	}

	/**
	 * Lets an action wait for the socket. A hold and a resume that wait
	 * cancel each other. A waiting hold turns the call's microphone off at
	 * once; the far end still hears music only once the re-INVITE is out.
	 */
	private wait(
		c: Call,
		kind: Pending['kind'],
		stream: MediaStream | null = null,
		transfer: Pick<Pending, 'target' | 'consult'> = {}
	) {
		const before = this.pending.get(c.id);
		if (before) {
			clearTimeout(before.timer);
			this.pending.delete(c.id);
			if ((before.kind === 'hold' && kind === 'resume') || (before.kind === 'resume' && kind === 'hold')) {
				this.syncMic(c);
				return;
			}
			if (before.kind === 'transfer' && kind !== 'transfer') {
				// The transfer is given up: the call stays with the person
				c.transferring = false;
				c.partner = null;
				this.say('action_not_sent');
			}
		}
		const timer = setTimeout(() => this.notSent(c), this.deps.actionWaitMs ?? 30_000);
		this.pending.set(c.id, { kind, timer, stream, ...transfer });
		this.log('action_waits', { call: c.id, action: kind });
		this.syncMic(c);
	}

	/**
	 * The microphone of a call whose hold or resume waits, or that is held,
	 * is off: a resume turns it on only once it went out (the SIP library
	 * does then). Otherwise it is on unless muted or held by the far end.
	 */
	private syncMic(c: Call) {
		if (!c.micTrack) return;
		const waits = this.pending.get(c.id)?.kind;
		if (waits === 'hold' || waits === 'resume' || c.localHold) c.micTrack.enabled = false;
		else c.micTrack.enabled = !c.remoteHold && !c.muted && !c.aside;
	}

	/** What waited goes out now where it can. */
	private runPending() {
		for (const [id, p] of [...this.pending]) {
			const c = this.calls.get(id);
			if (!c || c.state === 'ended') {
				clearTimeout(p.timer);
				this.pending.delete(id);
				continue;
			}
			this.runPendingOf(c);
		}
	}

	private runPendingOf(c: Call) {
		const p = this.pending.get(c.id);
		if (!p) return;
		// An answer needs the socket only; the others wait for the call's recovery too,
		// an attended transfer for its consultation call's as well
		const consult = p.consult ? this.calls.get(p.consult) : undefined;
		if (p.kind === 'answer' ? this.registration !== 'registered' : !this.canSignal(c)) return;
		if (consult && consult.state !== 'ended' && !this.canSignal(consult)) return;
		clearTimeout(p.timer);
		this.pending.delete(c.id);
		this.log('action_sent', { call: c.id, action: p.kind });
		if (p.kind === 'hold') c.session.hold();
		else if (p.kind === 'resume') c.session.unhold();
		else if (p.kind === 'transfer') {
			if (consult && consult.state === 'ended') {
				// The consultation call ended while the transfer waited: nothing to connect
				c.transferring = false;
				c.partner = null;
				this.say('action_not_sent');
				this.emit();
			} else if (consult) c.session.refer(consult.remote.number, consult.session);
			else if (p.target) c.session.refer(p.target);
		} else if (p.stream) c.session.answer(p.stream);
	}

	private dropPending(c: Call) {
		const p = this.pending.get(c.id);
		if (!p) return;
		clearTimeout(p.timer);
		this.pending.delete(c.id);
	}

	/** An action that waited too long is given up: the call goes back to how it was, and the person is told. */
	private notSent(c: Call) {
		const p = this.pending.get(c.id);
		if (!p) return;
		this.pending.delete(c.id);
		if (c.state === 'ended') return;
		this.log('action_not_sent', { call: c.id, action: p.kind });
		if (p.kind === 'hold') {
			c.localHold = c.putAside = false;
			if (c.state === 'held') c.state = this.talkingState(c);
			this.syncMic(c);
		} else if (p.kind === 'resume') {
			c.localHold = true;
			if (c.state !== 'recovering') c.state = 'held';
			this.syncMic(c);
		} else if (p.kind === 'transfer') {
			// The call stays as it was, with the person
			c.transferring = false;
			c.partner = null;
			this.emit();
		} else {
			// Never shown as connected: the call ends here, and the refusal
			// of this device (not of the person's other devices) waits
			// Ended first: the SIP library reports its own hang-up at once, as a local end
			this.finish(c, 'network');
			c.session.hangup();
		}
		this.say('action_not_sent');
	}

	/** Turns to another call: the others go on hold, and beside an emergency call it asks first (turnTo). */
	switchTo(id: string, asked = false): void {
		const c = this.get(id);
		if (c.localHold) {
			this.resume(id, asked);
			return;
		}
		// An emergency call that is up, and a call taken beside one, are heard already
		if (c.beside) return;
		if (!asked && this.asksFirst(c)) {
			this.turnToOnceAsked(id);
			return;
		}
		this.holdOthers(c.id);
		this.turnTo(c);
		this.emit();
	}

	/** Turning to this call needs a word from the person: an emergency call is up, and they gave none beside it yet. Only the desktop app knows of one elsewhere. */
	private asksFirst(c: Call): boolean {
		if (c.emergency) return false;
		const emergency = this.emergencyBeside(c.id);
		return (emergency !== null && c.agreed !== emergency.id) || this.elsewhere !== null;
	}

	private turnToOnceAsked(id: string): void {
		void this.goesOn(id).then((yes) => {
			const c = this.calls.get(id);
			if (yes && c && c.state !== 'ended') this.switchTo(id, true);
		});
	}

	/** Sends keys as RFC 4733 telephone events. */
	sendDTMF(id: string, keys: string): void {
		if (!/^[0-9*#A-D]+$/i.test(keys)) throw new Error('softphone: not a DTMF key');
		const c = this.get(id);
		if (c.state !== 'active' && c.state !== 'remote_held') return;
		c.session.sendDTMF(keys.toUpperCase());
	}

	/** Hands the call to another number (blind transfer). */
	blindTransfer(id: string, input: string): void {
		const target = this.dialTargetOf(input);
		if (!target) throw new Error('softphone: not a number');
		const c = this.get(id);
		c.transferring = true;
		c.partner = null;
		// While the socket is down the transfer waits for it, as a hold does (#2381)
		if (!this.canSignal(c)) this.wait(c, 'transfer', null, { target });
		else c.session.refer(target);
		this.emit();
	}

	/** Connects the far ends of two calls (attended transfer): `id` is handed to the party of `consultId`. */
	attendedTransfer(id: string, consultId: string): void {
		const c = this.get(id);
		const consult = this.get(consultId);
		c.transferring = true;
		c.partner = consult.id;
		if (!this.canSignal(c) || !this.canSignal(consult))
			this.wait(c, 'transfer', null, { consult: consult.id });
		else c.session.refer(consult.remote.number, consult.session);
		this.emit();
	}

	/** The RTCPeerConnection of a call, for audio meters and diagnostics; null when it has none. */
	connection(id: string): RTCPeerConnection | null {
		return this.calls.get(id)?.session.peerConnection() ?? null;
	}

	// ---- Recovery --------------------------------------------------------

	/** Calls that are answered and in a state that can recover. */
	private answered(): Call[] {
		return this.liveCalls().filter(
			(c) =>
				c.answeredAt !== null &&
				['active', 'held', 'remote_held', 'connecting', 'recovering'].includes(c.state)
		);
	}

	/** Every answered call waits for the socket: its signalling has to move to the new one. */
	private markCallsRecovering() {
		for (const c of this.answered()) this.startRecovery(c, 'signalling');
	}

	private startRecovery(c: Call, phase: RecoveryPhase) {
		c.recovery = phase;
		c.state = 'recovering';
		if (c.recoveringSince === null) {
			c.recoveringSince = this.now();
			this.log('call_recovering', { call: c.id, phase });
		}
		c.recoverTimer ??= setTimeout(() => {
			c.recoverTimer = null;
			if (c.state === 'ended') return;
			this.log('call_lost', { call: c.id, after_ms: this.now() - (c.recoveringSince ?? this.now()) });
			// Ended first: the SIP library reports its own hang-up at once, as a local end
			this.finish(c, 'network');
			c.session.hangup();
		}, this.deps.recoverMs ?? 30_000);
		this.emit();
	}

	/** Once registered again: every call waiting for its signalling sends a re-INVITE with an ICE restart. */
	private recoverCalls() {
		for (const c of this.calls.values()) {
			if (c.recovery === 'signalling' && c.state !== 'ended') this.renegotiate(c);
		}
	}

	private renegotiate(c: Call) {
		if (c.state === 'ended' || c.recovery === null) return;
		if (!c.session.renegotiate()) {
			// Another re-INVITE is under way (a hold, the far end's): try again soon.
			c.recovery = 'signalling';
			setTimeout(() => {
				if (c.recovery === 'signalling' && this.registration === 'registered') this.renegotiate(c);
			}, 1000);
			return;
		}
		c.recovery = 'renegotiating';
		this.log('call_renegotiating', { call: c.id, relay_only: c.relayOnly });
	}

	private renegotiated(c: Call, ok: boolean) {
		if (c.recovery === null || c.state === 'ended') return;
		if (!ok) {
			// Ended first: the SIP library reports its own hang-up at once, as a local end
			this.finish(c, 'network');
			c.session.hangup();
			return;
		}
		// The transport may have stayed healthy all along (only the socket
		// broke); otherwise it has stallMs from now to show life.
		const ice = c.session.peerConnection()?.iceConnectionState;
		const iceHealthy = ice !== 'disconnected' && ice !== 'failed';
		if (
			c.localHold ||
			(!c.mediaLost && iceHealthy && this.now() - c.transportAt < (this.deps.stallMs ?? DEFAULT_STALL_MS))
		) {
			this.recovered(c);
			return;
		}
		c.recovery = 'media';
		c.transportAt = this.now();
		this.emit();
	}

	private recovered(c: Call) {
		this.log('call_recovered', { call: c.id, after_ms: this.now() - (c.recoveringSince ?? this.now()) });
		c.recovery = null;
		c.recoveringSince = null;
		c.stalls = 0;
		c.mediaLost = false;
		if (c.recoverTimer) clearTimeout(c.recoverTimer);
		c.recoverTimer = null;
		c.state = this.talkingState(c);
		// Its own action, and an attended transfer that waited for it as
		// the consultation call
		this.runPending();
		this.emit();
	}

	/** Whether no call would lose a transaction under way when the socket is dropped on purpose. */
	private safeToDropSocket(): boolean {
		return !this.liveCalls().some(
			(c) =>
				c.transferring || ['dialing', 'ringing_out', 'ringing_in'].includes(c.state) || c.answeredAt === null
		);
	}

	/**
	 * The transport of an answered call is in trouble (ICE disconnected or
	 * failed, or the selected candidate pair saw neither STUN consent
	 * responses nor any received bytes for stallMs): log what the connection
	 * looks like, then restart ICE. The socket is renewed too when no other
	 * call would lose a transaction by it, because a network that dropped the
	 * transport usually dropped the socket as well, and a re-INVITE sent on a
	 * dead socket ends the call. After RELAY_AFTER_STALLS rounds the call
	 * tries the TURN relay only.
	 */
	private stalled(
		c: Call,
		why: 'transport_stalled' | 'ice_disconnected' | 'ice_failed',
		info: Record<string, unknown>
	) {
		c.stalls++;
		c.mediaLost = true;
		c.tracker.recoveries++;
		this.log('call_stalled', { call: c.id, why, round: c.stalls, ...info });
		if (c.stalls >= RELAY_AFTER_STALLS && !c.relayOnly && this.deps.relayAvailable?.()) {
			c.relayOnly = true;
			c.session.setRelayOnly();
			this.log('call_relay_only', { call: c.id });
		}
		c.transportAt = this.now();
		if (this.registration === 'registered' && this.ua && !this.parting && this.safeToDropSocket()) {
			this.forceReconnect();
			return;
		}
		this.startRecovery(c, 'signalling');
		if (this.registration === 'registered') this.renegotiate(c);
		else this.startRetry();
	}

	// ---- Statistics: quality and the stall check ------------------------

	private startStats() {
		if (this.statsTimer) return;
		this.statsTimer = setInterval(() => void this.readStats(), this.deps.statsEveryMs ?? 1000);
	}

	private stopStats() {
		if (this.statsTimer) clearInterval(this.statsTimer);
		this.statsTimer = null;
	}

	private async readStats() {
		let changed = false;
		for (const c of this.liveCalls()) {
			if (await this.checkCall(c, null)) changed = true;
		}
		if (changed) this.emit();
	}

	/**
	 * Reads one call's statistics: its quality every qualityEveryMs, and
	 * whether its transport is in trouble. iceEvent checks at once after the
	 * browser said ICE disconnected or failed. Answers whether the snapshot
	 * changed.
	 */
	private async checkCall(c: Call, iceEvent: 'disconnected' | 'failed' | null): Promise<boolean> {
		const pc = c.session.peerConnection();
		if (!pc || c.answeredAt === null || c.state === 'ended') return false;
		let report: Map<string, never>;
		try {
			report = (await pc.getStats()) as unknown as Map<string, never>;
		} catch {
			// a closed connection has no statistics
			return false;
		}
		// The call may have ended while the browser read the statistics.
		if ((c.state as CallState) === 'ended') return false;
		const now = this.now();
		const sample = sampleOf(report, now);
		const tr = transportOf(report);
		let changed = false;
		const pcIce = (pc as RTCPeerConnection).iceConnectionState;
		const ice =
			pcIce === 'failed' || iceEvent === 'failed'
				? 'failed'
				: pcIce === 'disconnected' || iceEvent === 'disconnected'
					? 'disconnected'
					: pcIce;
		let transportAlive = false;
		if (tr.pair_id !== null) {
			const switched = c.pairId !== null && tr.pair_id !== c.pairId;
			const respGrew =
				tr.responses_received !== null &&
				(switched || c.pairResponses === null
					? tr.responses_received > 0
					: tr.responses_received > c.pairResponses);
			const bytesGrew =
				tr.bytes_received !== null &&
				(switched || c.pairBytes === null ? tr.bytes_received > 0 : tr.bytes_received > c.pairBytes);
			if (switched) {
				transportAlive = respGrew || bytesGrew;
			} else if (c.pairId === null) {
				// First reading on this call: only received bytes advance transportAt,
				// so a call whose initial ICE check succeeded at answer but never
				// received consent responses or packets (#266) still recovers.
				transportAlive = bytesGrew;
			} else {
				transportAlive = respGrew || bytesGrew;
			}
			c.pairId = tr.pair_id;
			c.pairResponses = tr.responses_received;
			c.pairBytes = tr.bytes_received;
		}
		if (transportAlive) {
			c.transportAt = now;
			if (c.recovery === 'media' && ice !== 'disconnected' && ice !== 'failed') {
				this.recovered(c);
				changed = true;
			}
		}
		// The stall check: answered, not on hold here, not waiting for the
		// socket or a re-INVITE. Starts recovery only when the transport is
		// in trouble, never on missing audio packets alone.
		const watching =
			!c.localHold &&
			(c.recovery === null || c.recovery === 'media') &&
			['active', 'remote_held', 'recovering'].includes(c.state);
		const limit = this.deps.stallMs ?? DEFAULT_STALL_MS;
		const iceTrouble = ice === 'failed' || (ice === 'disconnected' && c.recovery === null);
		const transportTimedOut = now - c.transportAt >= limit;
		if (watching && (iceTrouble || transportTimedOut)) {
			let info: Record<string, unknown> = {};
			try {
				info = { ...connectionInfo(pc, report) };
			} catch {
				// a fake connection in tests has fewer fields
			}
			const why =
				ice === 'failed' ? 'ice_failed' : ice === 'disconnected' ? 'ice_disconnected' : 'transport_stalled';
			this.stalled(c, why, info);
			changed = true;
		}
		if (c.localHold) return changed;
		const every = this.deps.qualityEveryMs ?? 2000;
		const step = this.deps.statsEveryMs ?? 1000;
		if (c.qualityAt === null || now - c.qualityAt >= every - step / 2) {
			c.qualityAt = now;
			const q = c.tracker.add(sample);
			if (q) {
				c.quality = q;
				changed = true;
			}
		}
		return changed;
	}

	private sendSummary(c: Call, leaving = false) {
		if (c.summarySent || c.answeredAt === null || !this.deps.reportQuality || !this.creds) return;
		const summary = c.tracker.summary((c.endedAt ?? this.now()) - c.answeredAt);
		if (!summary) return;
		c.summarySent = true;
		try {
			this.deps.reportQuality(this.callSnapshot(c), summary, this.creds.device_id, leaving);
		} catch {
			// a summary that cannot be sent is no reason to break the call's end
		}
	}

	/**
	 * The page goes away (the tab or the browser closes, a reload) with
	 * calls up: their summaries go now, as far as they got, since the
	 * calls end with the page (#651). Once sent, a call sends none at its
	 * end. The socket says that the page leaves: this page cannot send a
	 * BYE any more, so the server hangs up (#1834).
	 */
	private pageHidden() {
		const calls = this.liveCalls();
		for (const c of calls) this.sendSummary(c, true);
		if (calls.length > 0) this.ua?.leave();
	}
}
