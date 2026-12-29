/**
 * The web caller's socket for JsSIP (#2356). JsSIP fails every open
 * transaction when its socket closes, so a ringing call ended, an answer
 * went nowhere and a hold or a hang-up was lost while the server restarted.
 * This socket keeps the change of WebSocket from JsSIP while the SIP keeper
 * holds the connection to Asterisk:
 *
 * - The server closes with 4012 at a restart (the keeper holds), and with
 *   4013 when it moves the idle device to another keeper after an update
 *   (#2319); the web caller renews a stalled socket itself, closing with
 *   4010 so the server leaves the connection to the keeper. In each case
 *   JsSIP still
 *   sees a connected socket for up to `windowMs`, a little less than the
 *   keeper's 30 seconds, and keeps its sessions and transactions.
 *   Whatever it sends meanwhile waits here.
 * - Any other close, a fatal one included, and a window that runs out
 *   without a socket are a real disconnect for JsSIP, as before.
 * - On a new socket the REGISTER goes out first. What waited goes out once
 *   the adapter calls release() (the REGISTER was answered) or after
 *   `releaseMs`: hang-ups (BYE, CANCEL, the refusal of a ringing call)
 *   first, then answers (2xx to an INVITE), then the rest in order.
 * - A BYE, CANCEL, INVITE or REGISTER that got no answer before its socket
 *   went goes out again on the next one; JsSIP's open REGISTER goes first.
 *   So does the refusal of a ringing call (a final answer of 300 or more
 *   to an INVITE) until its ACK came. A request whose answer arrives on the
 *   new socket before it went out again (the keeper hands over what
 *   Asterisk sent meanwhile) is dropped.
 * - A hang-up waits without a time limit, also after JsSIP's own
 *   transaction gave up on it. Anything else goes out at most about 31
 *   seconds late (the window and the release), so its JsSIP transaction
 *   (32 seconds) still runs; at a real disconnect it is dropped, since
 *   JsSIP fails those transactions itself.
 * - Once the UA stops, no new socket opens (halt()).
 * - An INVITE of ours that had no final answer when JsSIP was told the
 *   socket went has lost its transaction there. A final answer that still
 *   comes for it on a later socket gets its ACK here, and a 200 also a BYE,
 *   so the far end does not stay connected to a call that ended here
 *   (#2381).
 */

import type { Socket } from 'jssip/lib/Socket';

/** The close a client sends for a socket that stalled when a new one comes at once (#2311). */
export const CLOSE_COMING_BACK = 4010;
/** The close of a page that unloads with calls up: the server ends them unless the device comes back within seconds (#1834). */
export const CLOSE_LEAVING = 4014;
/** The close of a server restart while the SIP keeper holds the connection. */
export const CLOSE_RESTART_HELD = 4012;
/** The close of a move to another SIP keeper: the device had no call, and a new socket goes to the new keeper at once (#2319). */
export const CLOSE_MOVED = 4013;
/** Closes after which no new socket helps; JsSIP is told at once. */
export const FATAL_CLOSES = new Set([4000, 4401, 4403, 4404, 1008, 1009]);

/**
 * How long a hidden change may last: the keeper keeps a connection 30
 * seconds, counted from its own side's close, which the server makes just
 * before it sends 4012. Two seconds less, so a socket in time here still
 * finds the keeper's connection.
 */
const WINDOW_MS = 28_000;
/** Between the tries for a new socket while the change is hidden. */
const RETRY_MS = 500;
/** How long what waits holds for the REGISTER's answer on a new socket. */
const RELEASE_MS = 3000;
/** At most this many waiting messages; the oldest that are no hang-up go first. */
const MAX_WAITING = 500;
/** How long an INVITE JsSIP dropped waits for a late answer. */
const LATE_ANSWER_MS = 10 * 60_000;
/** At most this many such INVITEs; the oldest go first. */
const MAX_DROPPED = 50;

type Kind = 'register' | 'hangup' | 'answer' | 'other';

interface Waiting {
	text: string;
	kind: Kind;
}

export interface KeptSocketEvents {
	/** A new WebSocket opened while JsSIP believed the old one still up. */
	reopened(): void;
	/** A WebSocket closed and JsSIP was not told: a restart (4012), a move (4013) or a renewal. */
	hiddenClose(code: number): void;
	/** The window ran out without a socket; JsSIP is told right after, and hang-ups sent now still wait. */
	givingUp(): void;
}

export interface KeptSocketOptions {
	windowMs?: number;
	retryMs?: number;
	releaseMs?: number;
	/** The WebSocket class, for tests. */
	WebSocket?: typeof WebSocket;
}

function firstLine(text: string): string {
	const i = text.indexOf('\r\n');
	return i < 0 ? text : text.slice(0, i);
}

function cseqMethod(text: string): string {
	return /^CSeq\s*:\s*\d+\s+([A-Za-z]+)/im.exec(text)?.[1]?.toUpperCase() ?? '';
}

/** The branch of the topmost Via. */
function branchOf(text: string): string {
	const via = /^(?:Via|v)\s*:\s*([^\r\n]*)/im.exec(text)?.[1] ?? '';
	return /;\s*branch=([^;,\s]+)/i.exec(via)?.[1] ?? '';
}

function kindOf(text: string): Kind {
	const line = firstLine(text);
	if (line.startsWith('SIP/2.0 ')) {
		const status = Number(line.split(' ')[1]);
		if (cseqMethod(text) !== 'INVITE') return 'other';
		if (status >= 300) return 'hangup';
		if (status >= 200) return 'answer';
		return 'other';
	}
	const method = line.split(' ')[0]?.toUpperCase();
	if (method === 'REGISTER') return 'register';
	if (method === 'BYE' || method === 'CANCEL') return 'hangup';
	return 'other';
}

function isResponse(text: string): boolean {
	return firstLine(text).startsWith('SIP/2.0 ');
}

/** A final answer of 300 or more to an INVITE: the refusal of a ringing call. */
function isRefusal(text: string): boolean {
	return isResponse(text) && Number(firstLine(text).split(' ')[1]) >= 300 && cseqMethod(text) === 'INVITE';
}

/** What goes out again when its socket went before an answer (a refusal: before its ACK). */
function resent(text: string): boolean {
	if (isResponse(text)) return isRefusal(text);
	const method = firstLine(text).split(' ')[0]?.toUpperCase();
	return method === 'BYE' || method === 'CANCEL' || method === 'INVITE' || method === 'REGISTER';
}

/** The key of a refusal in `unanswered`: its ACK carries the INVITE's branch. */
const ACKED = 'ack:';

/** Compact header names (RFC 3261 7.3.3) as their full ones. */
const COMPACT: Record<string, string> = { v: 'via', f: 'from', t: 'to', i: 'call-id', m: 'contact' };

/** The values of a header, in order, by its lower-case full name. */
function headerValues(text: string, name: string): string[] {
	const end = text.indexOf('\r\n\r\n');
	const out: string[] = [];
	for (const line of (end < 0 ? text : text.slice(0, end)).split('\r\n').slice(1)) {
		const i = line.indexOf(':');
		if (i < 0) continue;
		const n = line.slice(0, i).trim().toLowerCase();
		if ((COMPACT[n] ?? n) === name) out.push(line.slice(i + 1).trim());
	}
	return out;
}

/** A new INVITE of ours, not one inside a call: its To has no tag. */
function isNewInvite(text: string): boolean {
	if (firstLine(text).split(' ')[0]?.toUpperCase() !== 'INVITE') return false;
	return !/;\s*tag=/i.test(headerValues(text, 'to')[0] ?? '');
}

function newBranch(): string {
	return 'z9hG4bK' + Math.random().toString(36).slice(2, 12) + Math.random().toString(36).slice(2, 8);
}

/**
 * The ACK for a final answer to an INVITE whose transaction JsSIP dropped,
 * and for a 200 the BYE after it (RFC 3261 13.2.2.4, 17.1.1.3).
 */
function lateAnswerRequests(invite: string, answer: string, status: number): string[] {
	const via = headerValues(invite, 'via')[0] ?? '';
	const from = headerValues(invite, 'from')[0] ?? '';
	const callId = headerValues(invite, 'call-id')[0] ?? '';
	const cseq = Number(/^\s*(\d+)/.exec(headerValues(invite, 'cseq')[0] ?? '')?.[1] ?? '1');
	const to = headerValues(answer, 'to')[0] ?? headerValues(invite, 'to')[0] ?? '';
	const build = (method: string, uri: string, branchVia: string, number: number, route: string[]) =>
		[
			`${method} ${uri} SIP/2.0`,
			`Via: ${branchVia}`,
			'Max-Forwards: 70',
			...route.map((r) => `Route: ${r}`),
			`To: ${to}`,
			`From: ${from}`,
			`Call-ID: ${callId}`,
			`CSeq: ${number} ${method}`,
			'Content-Length: 0',
			'',
			''
		].join('\r\n');
	if (status >= 300) {
		// Part of the INVITE's transaction: its Request-URI, Via and Route
		const uri = firstLine(invite).split(' ')[1] ?? '';
		return [build('ACK', uri, via, cseq, headerValues(invite, 'route'))];
	}
	// A request of the dialog: to the far end's Contact, along its Record-Route
	const contact = headerValues(answer, 'contact')[0] ?? '';
	const uri = /<([^>]+)>/.exec(contact)?.[1] ?? contact.split(';')[0]?.trim() ?? '';
	const route = headerValues(answer, 'record-route')
		.flatMap((v) => v.split(/,(?![^<]*>)/))
		.map((v) => v.trim())
		.filter(Boolean)
		.reverse();
	const fresh = () => via.replace(/;\s*branch=[^;,\s]+/i, `;branch=${newBranch()}`);
	return [build('ACK', uri, fresh(), cseq, route), build('BYE', uri, fresh(), cseq + 1, route)];
}

/** An INVITE whose transaction JsSIP dropped, waiting for an answer that may still come. */
interface Dropped {
	invite: string;
	until: number;
	/** The BYE after a 200 went out: a 200 that comes again gets its ACK only. */
	bye: boolean;
}

export class KeptSocket implements Socket {
	readonly url: string;
	readonly sip_uri: string;
	private viaTransport: string;

	// Set by JsSIP's Transport
	onconnect: () => void = () => {};
	ondisconnect: (error: boolean, code?: number, reason?: string) => void = () => {};
	ondata: (data: string | ArrayBuffer) => void = () => {};

	private readonly opts: Required<Omit<KeptSocketOptions, 'WebSocket'>> & { WebSocket: typeof WebSocket };
	private events: Partial<KeptSocketEvents> = {};
	private ws: WebSocket | null = null;
	/** Whether JsSIP believes the socket is up. */
	private up = false;
	/** JsSIP closed the socket (disconnect()); nothing reconnects by itself. */
	private stopped = true;
	/** A fatal close: no new socket until JsSIP connects again. */
	private fatal = false;
	/** The new socket holds what waits until the REGISTER was answered. */
	private holding = false;
	/** The UA stopped: no new socket opens again; one that is open may still send. */
	private halted = false;
	/** Tries that did not open since the last socket that did. */
	private failed = 0;
	private waiting: Waiting[] = [];
	/**
	 * Requests sent on the current socket that had no answer yet, by Via
	 * branch. A CANCEL shares its INVITE's branch and takes its place here:
	 * JsSIP sends a CANCEL only after the INVITE got a provisional answer,
	 * so the INVITE arrived and is not sent again.
	 */
	private unanswered = new Map<string, string>();
	/** New INVITEs written on a socket that have no final answer yet, by Via branch. */
	private invites = new Map<string, string>();
	/** INVITEs whose transaction JsSIP dropped, by Via branch (#2381). */
	private dropped = new Map<string, Dropped>();
	/** The branches of the BYEs this socket sent for a late answer: their answers are not JsSIP's. */
	private ownByes = new Set<string>();
	private windowTimer: ReturnType<typeof setTimeout> | null = null;
	private retryTimer: ReturnType<typeof setTimeout> | null = null;
	private releaseTimer: ReturnType<typeof setTimeout> | null = null;

	constructor(url: string, opts: KeptSocketOptions = {}) {
		this.url = url;
		const u = new URL(url);
		if (u.protocol !== 'wss:' && u.protocol !== 'ws:') throw new TypeError(`not a WebSocket URL: ${url}`);
		this.sip_uri = `sip:${u.host};transport=ws`;
		this.viaTransport = u.protocol === 'wss:' ? 'WSS' : 'WS';
		this.opts = {
			windowMs: opts.windowMs ?? WINDOW_MS,
			retryMs: opts.retryMs ?? RETRY_MS,
			releaseMs: opts.releaseMs ?? RELEASE_MS,
			WebSocket: opts.WebSocket ?? globalThis.WebSocket
		};
	}

	get via_transport(): string {
		return this.viaTransport;
	}

	set via_transport(value: string) {
		this.viaTransport = value.toUpperCase();
	}

	on<K extends keyof KeptSocketEvents>(event: K, fn: KeptSocketEvents[K]): void {
		this.events[event] = fn;
	}

	// ---- JsSIP's side -------------------------------------------------

	connect(): void {
		if (this.halted) return;
		this.stopped = false;
		this.fatal = false;
		if (this.ws) return;
		this.open();
	}

	/**
	 * The UA stops (another tab took over, a sign-out, a final close): no
	 * new socket opens, so a stopped tab never attaches for its device
	 * again. A socket that is open stays for JsSIP's last messages until
	 * JsSIP closes it.
	 */
	halt(): void {
		this.halted = true;
		if (this.windowTimer) clearTimeout(this.windowTimer);
		if (this.retryTimer) clearTimeout(this.retryTimer);
		this.windowTimer = this.retryTimer = null;
		if (this.ws && this.ws.readyState !== this.ws.OPEN) this.drop(1000, '');
	}

	/**
	 * JsSIP closes the socket: when the UA stops, or for the adapter's
	 * reconnect while JsSIP knows the socket gone. Hang-ups keep waiting
	 * for the next socket; a stopped UA's socket is never opened again.
	 */
	disconnect(): void {
		this.stopped = true;
		this.up = false;
		this.holding = false;
		this.clearTimers();
		this.keepHangups();
		this.dropInvites();
		this.drop(1000, '');
	}

	send(message: string | ArrayBufferLike | Blob | ArrayBufferView): boolean {
		const text = String(message);
		const kind = kindOf(text);
		const ws = this.ws;
		if (ws && ws.readyState === ws.OPEN && (!this.holding || kind === 'register')) {
			this.write(ws, text);
			return true;
		}
		if (!this.up) return false;
		// Only JsSIP's newest REGISTER waits: it goes out first on the new
		// socket, since JsSIP sends no other while that one is open
		if (kind === 'register') this.waiting = this.waiting.filter((w) => w.kind !== 'register');
		// JsSIP sends a 2xx again until its ACK comes: one waits
		if (!this.waiting.some((w) => w.text === text)) this.waiting.push({ text, kind });
		this.trim();
		return true;
	}

	isConnected(): boolean {
		return this.up;
	}

	isConnecting(): boolean {
		return !this.up && this.ws !== null && this.ws.readyState === this.ws.CONNECTING;
	}

	// ---- The adapter's side -------------------------------------------

	/** Whether a change of socket is hidden from JsSIP right now. */
	get hidden(): boolean {
		return this.windowTimer !== null;
	}

	/** Tries for a socket that did not open since the last one that did. */
	get failedTries(): number {
		return this.failed;
	}

	/** Hang-ups that wait for a socket. */
	get waitingHangups(): number {
		return this.waiting.filter((w) => w.kind === 'hangup').length;
	}

	/**
	 * Closes the socket with 4010 and opens a new one at once, without
	 * telling JsSIP: the server leaves the connection to the SIP keeper.
	 * Answers false when JsSIP does not believe the socket up; the adapter
	 * reconnects through JsSIP then.
	 */
	renew(): boolean {
		if (!this.up || this.stopped || this.halted) return false;
		// A socket still opening in a hidden change is only dropped; one that
		// closes already never tells: drop() takes its events
		if (this.ws !== null && this.ws.readyState !== this.ws.CONNECTING) this.lost(CLOSE_COMING_BACK);
		this.drop(CLOSE_COMING_BACK, 'stalled; a new socket comes');
		this.retryNow();
		return true;
	}

	/**
	 * Closes the socket with 4014: the page unloads. Its events stay, so a
	 * page that goes on after all takes it as a lost connection.
	 */
	leave(): void {
		if (this.ws?.readyState === WebSocket.OPEN) this.ws.close(CLOSE_LEAVING, 'the page leaves');
	}

	/** Tries for a new socket now while the change is hidden. */
	connectNow(): boolean {
		if (!this.hidden) return false;
		if (!this.ws) this.retryNow();
		return true;
	}

	/** The REGISTER on the new socket was answered: what waits goes out. */
	release(): void {
		if (!this.holding) return;
		this.holding = false;
		if (this.releaseTimer) clearTimeout(this.releaseTimer);
		this.releaseTimer = null;
		const ws = this.ws;
		if (!ws || ws.readyState !== ws.OPEN) return;
		const order: Kind[] = ['hangup', 'answer', 'other'];
		const out = this.waiting
			.filter((w) => w.kind !== 'register')
			.sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind));
		this.waiting = [];
		for (const w of out) this.write(ws, w.text);
	}

	// ---- The WebSocket -------------------------------------------------

	private open(): void {
		let ws: WebSocket;
		try {
			ws = new this.opts.WebSocket(this.url, 'sip');
		} catch {
			this.attemptFailed();
			return;
		}
		ws.binaryType = 'arraybuffer';
		this.ws = ws;
		let opened = false;
		ws.onopen = () => {
			if (this.ws !== ws) return;
			opened = true;
			this.opened();
		};
		ws.onmessage = (e: MessageEvent) => {
			if (this.ws !== ws) return;
			this.received(e.data as string | ArrayBuffer);
		};
		ws.onclose = (e: CloseEvent) => {
			if (this.ws !== ws) return;
			this.ws = null;
			if (opened) this.closed(e.code);
			else this.attemptFailed();
		};
		ws.onerror = () => {};
	}

	private opened(): void {
		this.failed = 0;
		this.holding = true;
		this.releaseTimer = setTimeout(() => this.release(), this.opts.releaseMs);
		if (!this.up) {
			this.up = true;
			this.onconnect();
			return;
		}
		if (this.windowTimer) clearTimeout(this.windowTimer);
		this.windowTimer = null;
		// JsSIP's REGISTER that was open when the socket went: its answer
		// comes on the new socket, and JsSIP sends no other meanwhile
		const ws = this.ws;
		for (const w of this.waiting) if (ws && w.kind === 'register') this.write(ws, w.text);
		this.waiting = this.waiting.filter((w) => w.kind !== 'register');
		this.events.reopened?.();
	}

	private received(data: string | ArrayBuffer): void {
		if (typeof data === 'string') {
			const line = firstLine(data);
			const branch = branchOf(data);
			if (line.startsWith('SIP/2.0 ')) {
				// An INVITE that got anything arrived; other requests wait for a
				// final answer. One that still waits to go out again is done.
				// The branch is the key, not the method: a CANCEL and its
				// INVITE share it, so the final answer to either ends both.
				// A 200 to the INVITE while its CANCEL waits: the call was
				// answered first, the CANCEL is moot, and JsSIP sends ACK and
				// BYE for the 200. A 200 to the CANCEL while its INVITE waits:
				// Asterisk had the INVITE and ends it with 487; sent again it
				// would be a second call.
				const status = Number(line.split(' ')[1]);
				const answered = (text: string) => status >= 200 || firstLine(text).startsWith('INVITE ');
				const text = this.unanswered.get(branch);
				if (text && answered(text)) this.unanswered.delete(branch);
				this.waiting = this.waiting.filter(
					(w) => isResponse(w.text) || !resent(w.text) || branchOf(w.text) !== branch || !answered(w.text)
				);
				if (status >= 200 && cseqMethod(data) === 'INVITE') {
					this.invites.delete(branch);
					// An answer to an INVITE JsSIP dropped: JsSIP has no
					// transaction for it and would throw it away
					if (this.lateAnswer(branch, data, status)) return;
				}
				if (status >= 200 && this.ownByes.delete(branch)) return;
			} else if (line.toUpperCase().startsWith('ACK ')) {
				// The ACK of a refusal carries the INVITE's branch
				this.unanswered.delete(ACKED + branch);
				this.waiting = this.waiting.filter((w) => !isRefusal(w.text) || branchOf(w.text) !== branch);
			}
		}
		this.ondata(data);
	}

	/**
	 * JsSIP was told the socket went: its INVITEs without a final answer
	 * failed there, and an answer that still comes is this socket's to end.
	 */
	private dropInvites(): void {
		const until = Date.now() + LATE_ANSWER_MS;
		for (const [branch, invite] of this.invites) this.dropped.set(branch, { invite, until, bye: false });
		this.invites.clear();
		const now = Date.now();
		for (const [branch, d] of this.dropped) if (d.until < now) this.dropped.delete(branch);
		while (this.dropped.size > MAX_DROPPED) this.dropped.delete(this.dropped.keys().next().value as string);
	}

	/** Ends a late answer to a dropped INVITE: ACK, and for a 200 a BYE once. Whether it was one. */
	private lateAnswer(branch: string, answer: string, status: number): boolean {
		const d = this.dropped.get(branch);
		if (!d) return false;
		const ws = this.ws;
		if (!ws || ws.readyState !== ws.OPEN) return true;
		const [ack, bye] = lateAnswerRequests(d.invite, answer, status);
		if (ack) this.write(ws, ack);
		if (bye && !d.bye) {
			d.bye = true;
			this.ownByes.add(branchOf(bye));
			this.write(ws, bye);
		}
		return true;
	}

	private closed(code: number): void {
		if (this.stopped) return;
		if (FATAL_CLOSES.has(code)) {
			this.fatal = true;
			this.real(code);
			return;
		}
		if ((code === CLOSE_RESTART_HELD || code === CLOSE_MOVED) && this.up && !this.halted) {
			this.lost(code);
			// A moved device's new keeper is there already
			this.retryTimer = setTimeout(() => this.retryNow(), code === CLOSE_MOVED ? 0 : this.opts.retryMs);
			return;
		}
		this.real(code);
	}

	/** A socket of a hidden change went: requests without an answer wait again, first. */
	private lost(code: number): void {
		this.holding = false;
		if (this.releaseTimer) clearTimeout(this.releaseTimer);
		this.releaseTimer = null;
		const again: Waiting[] = [...this.unanswered.values()].map((text) => ({
			text,
			kind: kindOf(text)
		}));
		this.unanswered.clear();
		this.waiting = [...again.filter((w) => !this.waiting.some((x) => x.text === w.text)), ...this.waiting];
		if (!this.windowTimer) this.windowTimer = setTimeout(() => this.giveUp(), this.opts.windowMs);
		this.events.hiddenClose?.(code);
	}

	private attemptFailed(): void {
		this.ws = null;
		this.failed++;
		if (this.stopped || this.fatal || this.halted) return;
		if (this.hidden) {
			this.retryTimer = setTimeout(() => this.retryNow(), this.opts.retryMs);
			return;
		}
		// JsSIP connects again after its own pause
		if (!this.up) this.ondisconnect(true, 1006, '');
	}

	private retryNow(): void {
		if (this.retryTimer) clearTimeout(this.retryTimer);
		this.retryTimer = null;
		if (this.stopped || this.halted || this.ws) return;
		this.open();
	}

	/** The window ran out without a socket: JsSIP is told now. */
	private giveUp(): void {
		this.windowTimer = null;
		this.events.givingUp?.();
		if (this.retryTimer) clearTimeout(this.retryTimer);
		this.retryTimer = null;
		this.drop(1000, '');
		this.real(1006);
	}

	/** A disconnect JsSIP is told of: it fails what is open and connects again itself. */
	private real(code: number): void {
		if (this.windowTimer) clearTimeout(this.windowTimer);
		this.windowTimer = null;
		this.holding = false;
		if (this.releaseTimer) clearTimeout(this.releaseTimer);
		this.releaseTimer = null;
		this.keepHangups();
		this.dropInvites();
		if (!this.up) return;
		this.up = false;
		this.ondisconnect(true, code, '');
	}

	/** Hang-ups still wait for the next socket; the rest went with JsSIP's transactions. */
	private keepHangups(): void {
		const again = [...this.unanswered.values()].filter((t) => kindOf(t) === 'hangup');
		this.unanswered.clear();
		this.waiting = [
			...again
				.filter((text) => !this.waiting.some((w) => w.text === text))
				.map((text) => ({ text, kind: 'hangup' as const })),
			...this.waiting.filter((w) => w.kind === 'hangup')
		];
	}

	private write(ws: WebSocket, text: string): void {
		ws.send(text);
		if (isNewInvite(text)) {
			const branch = branchOf(text);
			if (branch) this.invites.set(branch, text);
		}
		if (resent(text)) {
			const branch = branchOf(text);
			if (branch) this.unanswered.set(isResponse(text) ? ACKED + branch : branch, text);
		}
	}

	/** Closes the socket without its events. */
	private drop(code: number, reason: string): void {
		const ws = this.ws;
		this.ws = null;
		if (!ws) return;
		if (ws.readyState === ws.CONNECTING) this.failed++;
		ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
		try {
			if (ws.readyState === ws.OPEN || ws.readyState === ws.CONNECTING) ws.close(code, reason);
		} catch {
			// a socket that is already gone
		}
	}

	private trim(): void {
		while (this.waiting.length > MAX_WAITING) {
			const i = this.waiting.findIndex((w) => w.kind !== 'hangup');
			if (i < 0) break;
			this.waiting.splice(i, 1);
		}
	}

	private clearTimers(): void {
		for (const t of [this.windowTimer, this.retryTimer, this.releaseTimer]) if (t) clearTimeout(t);
		this.windowTimer = this.retryTimer = this.releaseTimer = null;
	}
}
