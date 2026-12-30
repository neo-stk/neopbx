/**
 * The port between the softphone and a SIP library. The softphone only
 * knows these interfaces; `jssip.ts` implements them with JsSIP, and the
 * unit tests with fakes. Events are plain callbacks, one listener each.
 */

import type { Party } from './types.ts';

export interface SipConfig {
	/** wss://host/ws/sip?device=<id> */
	socketUrl: string;
	/** sip:dev-<id>@domain */
	uri: string;
	/** The digest user, dev-<id>. */
	username: string;
	password: string;
	displayName: string;
	/** Pauses between reconnects, in seconds. */
	reconnectMinSeconds: number;
	reconnectMaxSeconds: number;
}

export interface UAEvents {
	/** The socket opened. */
	connected(): void;
	/** The socket closed; code is the close code (1006 when it broke). */
	disconnected(code: number): void;
	registered(): void;
	unregistered(): void;
	/** The registrar refused (status) or did not answer (0). */
	registrationFailed(status: number): void;
	/** A call came in. */
	incoming(session: SipSession): void;
	/**
	 * The server's restart outlasts the SIP keeper's 30 seconds: the
	 * library is told the socket is gone right after. A hang-up sent now
	 * still waits for the next socket (#2356).
	 */
	restartOver(): void;
}

export interface SipUA {
	start(): void;
	/** Unregisters, ends every call and closes the socket. */
	stop(): void;
	/** Opens no new socket from here on; the calls that are up go on until stop(). */
	detach(): void;
	/** Sends a REGISTER now (also after a new password). */
	register(): void;
	/** Takes a new password for the next REGISTER and challenge. */
	setPassword(password: string): void;
	/**
	 * Drops the socket (or the attempt under way) and connects again at
	 * once, without a disconnected event: the softphone asked for it.
	 */
	reconnect(): void;
	/**
	 * Connects now unless the socket is up or an attempt younger than a few
	 * seconds is under way; an older attempt is dropped first. For the
	 * retries while a call waits for its signalling.
	 */
	connectNow(): void;
	/** Tells the server that the page unloads with calls up, so it ends them (#1834). */
	leave(): void;
	/**
	 * Hang-ups (BYE, CANCEL, a refusal) that wait for a socket: the
	 * server restarts or the socket is gone (#2356). They go out first
	 * once a new socket has registered.
	 */
	waitingHangups(): number;
	/**
	 * Resolves once no request of the UA waits for its answer: a CANCEL
	 * or BYE sent just before was answered (sign-out, #1834).
	 */
	settled(): Promise<void>;
	/**
	 * Places a call; headers go on the INVITE ("Name: value"), such as the
	 * number to show. Every call offers a video line that only receives,
	 * which Asterisk takes between web devices that may carry video and
	 * turns down elsewhere (#396).
	 */
	call(target: string, stream: MediaStream, headers?: string[]): SipSession;
	on<K extends keyof UAEvents>(event: K, fn: UAEvents[K]): void;
}

/** Why a session ended, in the softphone's words before mapping to an EndReason. */
export interface SessionEnd {
	/** Who ended it: we, the far end, or the library (a timeout, an error). */
	by: 'local' | 'remote' | 'system';
	/** The SIP status of a failed INVITE, 0 for none. */
	status: number;
	/** The SIP Reason or library cause, lower case words: "busy", "rejected", "canceled". */
	cause: string;
}

export interface SessionEvents {
	/** 180 or 183 for our call; early is true when it brought media (183 with SDP). */
	progress(early: boolean): void;
	/** 2xx sent or received. */
	accepted(): void;
	/** The ACK went or came: the call is up. */
	confirmed(): void;
	ended(end: SessionEnd): void;
	/** The far end put the call on hold or resumed it. */
	remoteHold(held: boolean): void;
	/** The audio from the far end. */
	track(stream: MediaStream): void;
	/** The far side's video: a stream while it sends pictures, null when it stops (#396). */
	video(stream: MediaStream | null): void;
	/** A re-INVITE we sent failed or succeeded. */
	renegotiated(ok: boolean): void;
	/** The connection's ICE or overall state changed. */
	connectionState(state: { ice: string; connection: string }): void;
	/** The far end took our REFER (202): the transfer is under way. */
	transferAccepted(): void;
	/** The far end's answer to our REFER: accepted (2xx NOTIFY) or failed. */
	transferResult(ok: boolean): void;
}

export interface SipSession {
	readonly id: string;
	readonly direction: 'incoming' | 'outgoing';
	readonly remote: Party;
	/**
	 * The call id in the X-NeoPBX-Take header of an incoming INVITE: the
	 * engine rings this device because it asked to take that call.
	 */
	readonly takeId: string | null;
	/** The engine's id of the call in the X-NeoPBX-Call header of an incoming INVITE. */
	readonly engineId?: string | null;
	/**
	 * Whether the server's mark on an incoming INVITE (X-NeoPBX-Callback) says
	 * that the emergency service may be calling back this device, and that the
	 * call outlives the session.
	 */
	readonly callBack: boolean;
	answer(stream: MediaStream): void;
	/**
	 * Mutes or unmutes the call's microphone in the SIP library, so a
	 * resume, a renegotiation or a new track never turns a muted
	 * microphone back on.
	 */
	setMuted(muted: boolean): void;
	/** Cancels our ringing call, or hangs up. */
	hangup(): void;
	/** Declines a ringing call with 603 Decline, which declines it on every device of the person. */
	decline(): void;
	/** Holds or resumes with a re-INVITE (sendonly or sendrecv). */
	hold(): void;
	unhold(): void;
	/** RFC 4733 telephone events through the RTP sender. */
	sendDTMF(tones: string): void;
	/** REFER, with Replaces of `replaces` for an attended transfer. */
	refer(target: string, replaces?: SipSession): void;
	/**
	 * A re-INVITE with an ICE restart, after the network changed, the
	 * socket came back or the audio stopped. False when the library cannot
	 * send one now (another re-INVITE is under way); try again later.
	 */
	renegotiate(): boolean;
	/** From the next ICE restart on, only TURN relay candidates. */
	setRelayOnly(): void;
	/** Swaps the microphone track without a re-INVITE. */
	replaceTrack(track: MediaStreamTrack): Promise<void>;
	/**
	 * Sends a camera track on the call's video line, or stops sending
	 * video with null, with a re-INVITE that changes only the line's
	 * direction (#396). False when the call has no video line Asterisk
	 * took, or no re-INVITE can go out now.
	 */
	setVideo(track: MediaStreamTrack | null): Promise<boolean>;
	peerConnection(): RTCPeerConnection | null;
	on<K extends keyof SessionEvents>(event: K, fn: SessionEvents[K]): void;
}

export type CreateUA = (config: SipConfig) => SipUA;

/**
 * Codes after which a dialled string may carry a number in international
 * form, plus and all ("#31#+49112", France's "3651+3317"): the codes that
 * hide or show the caller's number for one call and the anonymous prefixes
 * of the server's number plans (Go numbering.PlusPrefixes), which take an
 * emergency number in that form. dial-target.test.ts compares this list
 * with the plans.
 */
export const PLUS_PREFIXES: readonly string[] = ['#31#', '*31#', '3651', '141', '067'];

const DIALABLE = new RegExp(
	`^(?:\\+|${PLUS_PREFIXES.map((p) => p.replace(/[*#+]/g, '\\$&') + '\\+').join('|')})?[0-9*#]{1,32}$`
);

/**
 * A dialled string as a SIP target: digits, *, # and a + at the start or
 * right after one of PLUS_PREFIXES stay; anything else is refused.
 */
export function dialTarget(input: string): string | null {
	const cleaned = input.replace(/[\s()./-]/g, '');
	if (!DIALABLE.test(cleaned)) return null;
	return cleaned;
}
