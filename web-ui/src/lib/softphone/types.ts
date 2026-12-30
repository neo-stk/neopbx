/**
 * The softphone's states, errors and snapshots. Every state is a plain word
 * the UI turns into a sentence with a language key: `softphone.registration.<state>`,
 * `softphone.call.<state>`, `softphone.microphone.<state>`,
 * `softphone.error.<code>` and `softphone.end.<reason>`.
 */

/** Where the softphone's registration is. */
export const REGISTRATION_STATES = [
	/** Not started, or stopped. */
	'off',
	/** Another tab of this browser holds the web caller. */
	'other_tab',
	/** Asking the server for the device's credentials. */
	'fetching_credentials',
	/** Opening the socket to the server. */
	'connecting',
	/** The socket is open; the REGISTER is on its way. */
	'registering',
	/** Calls can come in and go out. */
	'registered',
	/** The socket broke; trying again after a pause. */
	'reconnecting',
	/** Stopped for good until started again; `error` says why. */
	'failed'
] as const;
export type RegistrationState = (typeof REGISTRATION_STATES)[number];

/** Where one call is. */
export const CALL_STATES = [
	/** Our INVITE is out, nothing came back yet. */
	'dialing',
	/** The far end rings (180 or 183). */
	'ringing_out',
	/** A call for us rings here. */
	'ringing_in',
	/** Answered, media is being set up. */
	'connecting',
	/** Talking. */
	'active',
	/** We put the call on hold (the far end may also hold). */
	'held',
	/** Only the far end put the call on hold. */
	'remote_held',
	/** The socket broke or the audio stopped during the call; it reconnects and restarts ICE. */
	'recovering',
	/** Over; `end` says why. */
	'ended'
] as const;
export type CallState = (typeof CALL_STATES)[number];

/** What the browser lets the softphone do with the microphone. */
export const MICROPHONE_STATES = [
	/** Not asked yet in this page; the browser may ask the person. */
	'unknown',
	/** The browser is asking the person right now. */
	'asking',
	'granted',
	/** The person or a policy said no. */
	'denied',
	/** There is no microphone, or another program holds it. */
	'unavailable'
] as const;
export type MicrophoneState = (typeof MICROPHONE_STATES)[number];

/** Why a call ended. */
export const END_REASONS = [
	/** We hung up, declined or cancelled. */
	'local',
	/** The other side hung up. */
	'remote',
	'busy',
	'declined',
	/** The number does not exist. */
	'not_found',
	/** Nobody could be reached. */
	'unavailable',
	'no_answer',
	/** Someone else took the call (another device answered first). */
	'answered_elsewhere',
	/** We handed the call on with a transfer. */
	'transferred',
	/** The call went on on another device of ours (docs/own-devices.md). */
	'moved',
	/** The connection was lost and the call could not be recovered. */
	'network',
	/** No microphone: the call could not start. */
	'microphone',
	/** Anything else. */
	'failed'
] as const;
export type EndReason = (typeof END_REASONS)[number];

/** The typed errors of the softphone. */
export const ERROR_CODES = [
	/** The account has no extension (409 no_extension). */
	'no_extension',
	/** The web device is switched off (409 device_disabled or socket 4403). */
	'device_disabled',
	/** The device was removed (socket 4404 or removed from Your devices). */
	'device_removed',
	/** The session ended (401, socket 4401). */
	'signed_out',
	/** An admin is signed in as the person: no calls from this browser (403 not_while_impersonating). */
	'viewing_as',
	/** Another socket of the same device took over (socket 4000). */
	'replaced',
	/** Asterisk refused the registration (wrong or expired password). */
	'registration_refused',
	/** The browser has no WebRTC or no WebSocket. */
	'unsupported_browser',
	'microphone_denied',
	'microphone_unavailable',
	/** The browser blocks the camera (#396). */
	'camera_denied',
	/** No camera, another program holds it, or the call cannot carry video now. */
	'camera_unavailable',
	/** The server could not be reached. */
	'network',
	/**
	 * An emergency number while the web caller is not registered: no call
	 * can leave, so the person is told to use another phone (#1904).
	 */
	'emergency_unavailable',
	/** The person already uses as many devices as they may (409 device_limit). */
	'device_limit',
	/** Anything the server answered that the softphone did not expect. */
	'server'
] as const;
export type ErrorCode = (typeof ERROR_CODES)[number];

/** Why a microphone the browser allows still could not open. */
export type MicrophoneProblem = 'missing' | 'busy';

/** The person stays in their emergency call: nothing was dialled, answered or switched (Softphone.askBeside). */
export class StayedInCall extends Error {}

export class SoftphoneError extends Error {
	readonly code: ErrorCode;
	/** For microphone_unavailable: no microphone, or another program holds it. */
	readonly microphone: MicrophoneProblem | null;
	constructor(code: ErrorCode, message?: string, microphone: MicrophoneProblem | null = null) {
		super(message ?? code);
		this.name = 'SoftphoneError';
		this.code = code;
		this.microphone = microphone;
	}
}

/** Who is at the other end. */
export interface Party {
	/** The number or user, as SIP names it. */
	number: string;
	/** The display name, '' for none. */
	name: string;
}

/** How a call sounds, in three steps (docs/call-quality.md). */
export const QUALITY_LEVELS = ['good', 'fair', 'poor'] as const;
export type QualityLevel = (typeof QUALITY_LEVELS)[number];

/** The main reason a call is fair or poor. */
export const QUALITY_REASONS = [
	/** Audio packets get lost, or the browser has to fill gaps. */
	'packet_loss',
	/** The round trip takes long. */
	'latency',
	/** Packets arrive unevenly. */
	'jitter',
	/** No audio packet arrived at all. */
	'no_audio'
] as const;
export type QualityReason = (typeof QUALITY_REASONS)[number];

/** Call quality of the last stretch (two seconds), from the browser's statistics. */
export interface Quality {
	/** Round trip time to Asterisk, null until known. */
	rtt_ms: number | null;
	/** Jitter of the audio we receive. */
	jitter_ms: number | null;
	/** Share of the audio packets of the stretch that did not arrive. */
	packets_lost_percent: number | null;
	/** Share of the audio the browser had to make up (concealment). */
	concealed_percent: number | null;
	/** Bitrate of the audio we receive. */
	bitrate_kbps: number | null;
	/** The codec of the audio we receive, "opus". */
	codec: string | null;
	/** The audio runs through a TURN relay. */
	relayed: boolean;
	/** Score on the MOS scale, 1 to 4.5. */
	mos: number;
	level: QualityLevel;
	/** Why it is fair or poor; null when good. */
	reason: QualityReason | null;
}

/** What a device sends about a call when it ends: no audio and no addresses. */
export interface QualitySummary {
	/** The time the call was answered on this device. */
	duration_ms: number;
	/** How many stretches were measured. */
	samples: number;
	codec: string | null;
	/** Mean MOS of the call, and its level and main reason. */
	mos: number;
	level: QualityLevel;
	reason: QualityReason | null;
	average: {
		packets_lost_percent: number | null;
		jitter_ms: number | null;
		rtt_ms: number | null;
		bitrate_kbps: number | null;
		concealed_percent: number | null;
	};
	/** The worst ten seconds: where they start in the call, how long, how they were. */
	worst: {
		offset_ms: number;
		duration_ms: number;
		mos: number;
		reason: QualityReason | null;
		packets_lost_percent: number | null;
		jitter_ms: number | null;
		rtt_ms: number | null;
	};
	/** Share of the stretches at each level. */
	levels_percent: { good: number; fair: number; poor: number };
	/** How often media or signalling had to recover. */
	recoveries: number;
	/** The audio ran through a TURN relay at some point. */
	relayed: boolean;
}

export interface CallSnapshot {
	id: string;
	direction: 'incoming' | 'outgoing';
	state: CallState;
	remote: Party;
	/** When the call was answered (ms since the epoch), null before. */
	answered_at: number | null;
	/** When it ended, null before. */
	ended_at: number | null;
	end: EndReason | null;
	/** The person muted themselves in this call. */
	muted: boolean;
	/** It is with the emergency service, by its number or as the server says. */
	emergency: boolean;
	/** The far end holds the call. */
	remote_hold: boolean;
	/** A transfer is under way. */
	transferring: boolean;
	quality: Quality | null;
	/** Since when the call recovers (ms since the epoch), null while it does not. */
	recovering_since: number | null;
	/**
	 * An emergency call the far end can't hear yet (P84, P84a): it went
	 * out without the microphone, and the microphone is not on it, or the
	 * call is muted or on hold.
	 */
	microphone_off: boolean;
	/** The call sends silence: the microphone is not on it yet. */
	microphone_missing: boolean;
	/** The person's camera is on in this call (#396). */
	camera: boolean;
	/** Pictures come from the far side's camera. */
	far_video: boolean;
}

export interface AudioDevice {
	id: string;
	label: string;
}

export interface Snapshot {
	registration: RegistrationState;
	/** Since when the softphone reconnects (ms since the epoch), null while it does not. */
	reconnecting_since: number | null;
	/** Why the registration failed or is reconnecting. */
	error: ErrorCode | null;
	microphone: MicrophoneState;
	muted: boolean;
	/** The device's extension and name once credentials came. */
	extension: string | null;
	display_name: string | null;
	/** This browser's device and its name, which the person may change under Your devices. */
	device_id: string | null;
	device_name: string | null;
	calls: CallSnapshot[];
	/** The call the microphone and speaker belong to. */
	current: string | null;
	microphones: AudioDevice[];
	speakers: AudioDevice[];
	/** The devices in use, '' for the system's default: the chosen ones, while they are there. */
	microphone_id: string;
	/** One picked during a call while it opens; until then the calls have microphone_id. */
	microphone_opening: string | null;
	speaker_id: string;
	ringer_id: string;
	/** The name of a chosen device that went away during a call, which goes on with the default; '' once it is back. */
	device_gone: string;
	/** How loud it rings, 0 to 1. */
	ring_volume: number;
	/** The browser's noise suppression on the microphone; on unless the person turned it off (#671). */
	noise_suppression: boolean;
	/** The browser can choose the speaker (setSinkId) and lists some. */
	can_choose_speaker: boolean;
	/** The last thing the call screen tells the person; seq grows with each. */
	notice: { seq: number; code: NoticeCode } | null;
	/** What the call screen says of an emergency call while its signalling waits; it stays until closed. */
	emergency_notice: { seq: number; code: EmergencyNoticeCode } | null;
	/** Hang-ups that wait for the socket (#2356): the page should not close before they went out. */
	hangups_waiting: number;
}

/** What the call screen tells the person for a moment: `caller.call.<code>`. */
export const NOTICE_CODES = [
	/** A hang-up waits for the server: the other side may still be connected. */
	'hangup_not_sent',
	/** A hang-up that waited went out once the server was back. */
	'hangup_sent',
	/** An answer, hold or resume could not go out in time; the call is as it was. */
	'action_not_sent'
] as const;
export type NoticeCode = (typeof NOTICE_CODES)[number];

/** What the call screen says of an emergency call while the socket is down: `caller.call.<code>`. */
export const EMERGENCY_NOTICE_CODES = [
	/** Dialling or ringing out for 5 seconds without the socket. */
	'emergency_may_not_be_out',
	/** It ended because the socket did not come back. */
	'emergency_not_placed'
] as const;
export type EmergencyNoticeCode = (typeof EMERGENCY_NOTICE_CODES)[number];
