// @vitest-environment node
import { beforeEach, describe, expect, test, vi } from 'vitest';
import { EventEmitter } from 'node:events';

/**
 * The JsSIP adapter against a stand-in of JsSIP: what the adapter
 * configures, and how it turns JsSIP's events into the port's.
 */

const made: { ua: FakeJsUA[] } = { ua: [] };

class FakeRTC extends EventEmitter {
	id = 'rtc1';
	direction = 'outgoing';
	remote_identity = { uri: { user: '202' }, display_name: 'Ben Kohl' };
	connection: unknown = null;
	calls: [string, unknown[]][] = [];
	ended = false;
	isEnded() {
		return this.ended;
	}
	answer(...a: unknown[]) {
		this.calls.push(['answer', a]);
	}
	terminate(...a: unknown[]) {
		this.calls.push(['terminate', a]);
	}
	// JsSIP's rule for the sender's track, as in RTCSession's
	// _setLocalMediaStatus: off while either side holds or the call is
	// muted. hold, unhold, mute, unmute and renegotiate all apply it.
	localHold = false;
	remoteHold = false;
	audioMuted = false;
	isMuted() {
		return { audio: this.audioMuted, video: false };
	}
	isOnHold() {
		return { local: this.localHold, remote: this.remoteHold };
	}
	private setLocalMediaStatus() {
		const on = !this.localHold && !this.remoteHold && !this.audioMuted;
		const pc = this.connection as RTCPeerConnection | null;
		for (const s of pc?.getSenders() ?? []) if (s.track?.kind === 'audio') s.track.enabled = on;
	}
	mute(...a: unknown[]) {
		this.calls.push(['mute', a]);
		this.audioMuted = true;
		this.setLocalMediaStatus();
	}
	unmute(...a: unknown[]) {
		this.calls.push(['unmute', a]);
		this.audioMuted = false;
		this.setLocalMediaStatus();
	}
	hold(...a: unknown[]) {
		this.calls.push(['hold', a]);
		this.localHold = true;
		this.setLocalMediaStatus();
		this.emit('hold', { originator: 'local' });
	}
	unhold(...a: unknown[]) {
		this.calls.push(['unhold', a]);
		this.localHold = false;
		this.setLocalMediaStatus();
		this.emit('unhold', { originator: 'local' });
	}
	/** The far end holds or resumes the call (a re-INVITE in JsSIP). */
	remote(held: boolean) {
		this.remoteHold = held;
		this.setLocalMediaStatus();
		this.emit(held ? 'hold' : 'unhold', { originator: 'remote' });
	}
	sendDTMF(...a: unknown[]) {
		this.calls.push(['sendDTMF', a]);
	}
	refer(...a: unknown[]) {
		this.calls.push(['refer', a]);
	}
	renegotiate(...a: unknown[]) {
		this.calls.push(['renegotiate', a]);
		// JsSIP applies the rule again after the new offer, with no event
		this.setLocalMediaStatus();
		return true;
	}
}

/** JsSIP's Transport: disconnect() tells the UA, as the real one does. */
class FakeTransport {
	ua: FakeJsUA;
	status: 'connected' | 'connecting' | 'disconnected' = 'connected';
	did: string[] = [];
	constructor(ua: FakeJsUA) {
		this.ua = ua;
	}
	connect() {
		this.did.push('connect');
		this.status = 'connecting';
		this.ua.emit('connecting', {});
	}
	disconnect() {
		this.did.push('disconnect');
		this.status = 'disconnected';
		this.ua.emit('disconnected', { error: false });
	}
	isConnected() {
		return this.status === 'connected';
	}
	isConnecting() {
		return this.status === 'connecting';
	}
}

class FakeJsUA extends EventEmitter {
	config: Record<string, unknown>;
	set_: [string, unknown][] = [];
	started = false;
	transport: FakeTransport;
	constructor(config: Record<string, unknown>) {
		super();
		this.config = config;
		this.transport = new FakeTransport(this);
		made.ua.push(this);
	}
	start() {
		this.started = true;
	}
	stop() {}
	registers = 0;
	register() {
		this.registers++;
	}
	set(k: string, v: unknown) {
		this.set_.push([k, v]);
	}
	call(target: string, opts: unknown) {
		const rtc = new FakeRTC();
		rtc.calls.push(['call', [target, opts]]);
		return rtc;
	}
}

vi.mock('jssip', () => ({ UA: FakeJsUA }));

const { createJsSIPUA, hasRelay, pcConfig, setICEServers, setRelayOnly, withConnectionAddress } =
	await import('#lib/softphone/jssip.ts');
const { KeptSocket } = await import('#lib/softphone/keptsocket.ts');

const config = {
	socketUrl: 'wss://pbx.example.com/ws/sip?device=web1',
	uri: 'sip:dev-web1@pbx.example.com',
	username: 'dev-web1',
	password: 'pw-1',
	displayName: 'Ada Lang',
	reconnectMinSeconds: 1,
	reconnectMaxSeconds: 30
};

beforeEach(() => {
	made.ua = [];
});

describe('the JsSIP adapter', () => {
	test('a hang-up while JsSIP knows the socket gone is sent once registered again, once (review 104)', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const terminates = () => rtc.calls.filter(([what]) => what === 'terminate').length;
		// The socket never came up here: JsSIP would send the BYE into nothing
		s.hangup();
		expect(terminates()).toBe(0);
		expect(ua.waitingHangups()).toBe(1);
		js.emit('registered', {});
		expect(terminates()).toBe(1);
		expect(ua.waitingHangups()).toBe(0);
		js.emit('registered', {});
		expect(terminates()).toBe(1);
	});

	test('a stopped UA neither registers nor says it is connected on a new socket (review 104)', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const seen: string[] = [];
		ua.on('connected', () => seen.push('connected'));
		const socket = (js.config.sockets as unknown[])[0] as {
			events: { reopened(): void };
			halted: boolean;
		};
		ua.stop();
		expect(socket.halted).toBe(true);
		socket.events.reopened();
		expect(seen).toEqual([]);
		expect(js.registers).toBe(0);
	});

	test('after a restart JsSIP did not see, registers on the new socket and says registered at its refresh (#2356)', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const seen: string[] = [];
		ua.on('connected', () => seen.push('connected'));
		ua.on('registered', () => seen.push('registered'));
		ua.on('disconnected', (code) => seen.push(`disconnected ${code}`));
		const socket = (js.config.sockets as unknown[])[0] as {
			events: { reopened(): void; hiddenClose(code: number): void };
		};
		// The restart: the softphone hears 4012; a renewal it asked for and a move to another keeper (4013) say nothing
		socket.events.hiddenClose(4012);
		socket.events.hiddenClose(4010);
		socket.events.hiddenClose(4013);
		socket.events.reopened();
		expect(seen).toEqual(['disconnected 4012', 'connected']);
		expect(js.registers).toBe(1);
		// JsSIP still counts itself registered: the answer is a refresh
		js.emit('registrationRefreshed', {});
		expect(seen).toEqual(['disconnected 4012', 'connected', 'registered']);
		// A plain refresh later says nothing
		js.emit('registrationRefreshed', {});
		expect(seen).toHaveLength(3);
	});

	test('configures JsSIP with the device, its socket and no session timers', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		// The socket that keeps a restart from JsSIP (#2356)
		const [socket] = js.config.sockets as unknown[];
		expect(socket).toBeInstanceOf(KeptSocket);
		expect((socket as InstanceType<typeof KeptSocket>).url).toBe(config.socketUrl);
		expect((socket as InstanceType<typeof KeptSocket>).via_transport).toBe('WSS');
		expect(js.config).toMatchObject({
			uri: config.uri,
			authorization_user: 'dev-web1',
			password: 'pw-1',
			display_name: 'Ada Lang',
			register: true,
			session_timers: false,
			connection_recovery_min_interval: 1,
			connection_recovery_max_interval: 30
		});
		ua.setPassword('pw-2');
		expect(js.set_).toEqual([['password', 'pw-2']]);
	});

	test('reconnects at once without telling the softphone the socket broke', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const seen: number[] = [];
		ua.on('disconnected', (code) => seen.push(code));
		ua.reconnect();
		expect(js.transport.did).toEqual(['disconnect', 'connect']);
		expect(seen).toEqual([]);
		// A socket that breaks by itself is still reported
		js.emit('disconnected', { code: 1006 });
		expect(seen).toEqual([1006]);
	});

	test('connects now only when no fresh attempt is under way', () => {
		vi.useFakeTimers();
		try {
			const ua = createJsSIPUA(config);
			const t = made.ua[0]!.transport;
			ua.connectNow();
			expect(t.did).toEqual([]);
			t.status = 'disconnected';
			ua.connectNow();
			expect(t.did).toEqual(['disconnect', 'connect']);
			// Connecting since a moment: left alone
			vi.advanceTimersByTime(1000);
			ua.connectNow();
			expect(t.did).toHaveLength(2);
			// An attempt that hangs is dropped and started again
			vi.advanceTimersByTime(4000);
			ua.connectNow();
			expect(t.did).toEqual(['disconnect', 'connect', 'disconnect', 'connect']);
			// After many failed ones Chromium holds each back for up to 5 seconds: left alone that long (#3042)
			const socket = (made.ua[0]!.config.sockets as { failedTries: number }[])[0]!;
			vi.spyOn(socket, 'failedTries', 'get').mockReturnValue(8);
			vi.advanceTimersByTime(6000);
			ua.connectNow();
			expect(t.did).toHaveLength(4);
			vi.advanceTimersByTime(2000);
			ua.connectNow();
			expect(t.did).toHaveLength(6);
		} finally {
			vi.useRealTimers();
		}
	});

	test('knows a TURN relay among the ICE servers and can go relay only', () => {
		setICEServers([{ urls: ['stun:stun.example.net:3478'] }]);
		expect(hasRelay()).toBe(false);
		expect(pcConfig().iceTransportPolicy).toBe('all');
		setICEServers([
			{ urls: 'stun:stun.example.net:3478' },
			{ urls: ['turns:turn.example.net:5349?transport=tcp'], username: 'u', credential: 'p' }
		]);
		expect(hasRelay()).toBe(true);
		setRelayOnly(true);
		expect(pcConfig().iceTransportPolicy).toBe('relay');
		setRelayOnly(false);
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const configs: RTCConfiguration[] = [];
		const pc = Object.assign(new EventTarget(), {
			iceConnectionState: 'failed',
			connectionState: 'failed',
			getConfiguration: () => ({ iceServers: [], iceTransportPolicy: 'all' as const }),
			setConfiguration: (c: RTCConfiguration) => configs.push(c)
		});
		rtc.connection = pc;
		s.setRelayOnly();
		expect(configs).toEqual([{ iceServers: [], iceTransportPolicy: 'relay' }]);
		setICEServers([]);
	});

	test('passes on the connection state of a call', () => {
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const pc = Object.assign(new EventTarget(), {
			iceConnectionState: 'checking',
			connectionState: 'connecting'
		});
		const seen: unknown[] = [];
		s.on('connectionState', (st) => seen.push(st));
		rtc.emit('peerconnection', { peerconnection: pc });
		pc.iceConnectionState = 'failed';
		pc.connectionState = 'failed';
		pc.dispatchEvent(new Event('iceconnectionstatechange'));
		expect(seen).toEqual([{ ice: 'failed', connection: 'failed' }]);
	});

	test('passes on the socket and registration events with their codes', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const seen: unknown[] = [];
		ua.on('disconnected', (code) => seen.push(['disconnected', code]));
		ua.on('registrationFailed', (status) => seen.push(['failed', status]));
		js.emit('disconnected', { code: 4401 });
		js.emit('disconnected', {});
		js.emit('registrationFailed', { response: { status_code: 403 } });
		js.emit('registrationFailed', {});
		expect(seen).toEqual([
			['disconnected', 4401],
			['disconnected', 1006],
			['failed', 403],
			['failed', 0]
		]);
	});

	test('hands on incoming calls only, with the caller', () => {
		const ua = createJsSIPUA(config);
		const js = made.ua[0]!;
		const calls: { remote: unknown; direction: string }[] = [];
		ua.on('incoming', (s) => calls.push({ remote: s.remote, direction: s.direction }));
		const inbound = new FakeRTC();
		inbound.direction = 'incoming';
		js.emit('newRTCSession', { originator: 'local', session: new FakeRTC() });
		js.emit('newRTCSession', { originator: 'remote', session: inbound });
		expect(calls).toEqual([{ remote: { number: '202', name: 'Ben Kohl' }, direction: 'incoming' }]);
	});

	test('maps how a session ended, an answer elsewhere included', () => {
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const ends: unknown[] = [];
		s.on('ended', (e) => ends.push(e));
		rtc.emit('failed', { originator: 'remote', cause: 'Busy', message: { status_code: 486 } });
		rtc.emit('failed', {
			originator: 'remote',
			cause: 'Canceled',
			message: { getHeader: () => 'SIP;cause=200;text="Call completed elsewhere"' }
		});
		rtc.emit('ended', { originator: 'local', cause: 'Terminated' });
		rtc.emit('failed', { originator: 'system', cause: 'Request Timeout' });
		expect(ends).toEqual([
			{ by: 'remote', status: 486, cause: 'busy' },
			{ by: 'remote', status: 0, cause: 'answered_elsewhere' },
			{ by: 'local', status: 0, cause: 'terminated' },
			{ by: 'system', status: 0, cause: 'request_timeout' }
		]);
	});

	test('an INVITE says whether the call back it may be outlives the session (#3205)', () => {
		const ua = createJsSIPUA(config);
		const got: boolean[] = [];
		ua.on('incoming', (s) => got.push(s.callBack));
		for (const value of ['stays', 'rings', undefined]) {
			const session = new FakeRTC();
			session.direction = 'incoming';
			const request = { getHeader: (name: string) => (name === 'X-NeoPBX-Callback' ? value : undefined) };
			made.ua[0]!.emit('newRTCSession', { originator: 'remote', session, request });
		}
		expect(got).toEqual([true, false, false]);
	});

	test('an offer with only mDNS candidates gets a connection address, so Asterisk does not hear a hold (#930)', () => {
		const mdns = [
			'v=0',
			'o=mozilla...THIS_IS_SDPARTA-99.0 1 0 IN IP4 0.0.0.0',
			's=-',
			't=0 0',
			'm=audio 9 UDP/TLS/RTP/SAVPF 109 0',
			'c=IN IP4 0.0.0.0',
			'a=candidate:0 1 UDP 2122187007 0d9e4f2c-1b7a-4c1e-9d3e-1f2a3b4c5d6e.local 51234 typ host',
			'a=sendrecv',
			''
		].join('\r\n');
		const out = withConnectionAddress(mdns);
		expect(out).toContain('c=IN IP4 127.0.0.1\r\n');
		expect(out).not.toMatch(/^c=IN IP4 0\.0\.0\.0/m);
		// The origin line and the direction stay as they were
		expect(out).toContain('o=mozilla...THIS_IS_SDPARTA-99.0 1 0 IN IP4 0.0.0.0');
		expect(out).toContain('a=sendrecv');
		// A real candidate's address is the better one
		const withSrflx = mdns.replace(
			'a=sendrecv',
			'a=candidate:1 1 UDP 1685987327 203.0.113.7 51234 typ srflx raddr 0.0.0.0 rport 0\r\na=sendrecv'
		);
		expect(withConnectionAddress(withSrflx)).toContain('c=IN IP4 203.0.113.7\r\n');
		// An offer with a real address is left alone
		const chrome = mdns.replace('c=IN IP4 0.0.0.0', 'c=IN IP4 192.0.2.10');
		expect(withConnectionAddress(chrome)).toBe(chrome);

		// Applied to our SDP only, offers and answers alike
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const local = { originator: 'local', type: 'offer', sdp: mdns };
		const remote = { originator: 'remote', type: 'answer', sdp: mdns };
		rtc.emit('sdp', local);
		rtc.emit('sdp', remote);
		expect(local.sdp).toContain('c=IN IP4 127.0.0.1');
		expect(remote.sdp).toBe(mdns);
	});

	test('every offer of ours names the browser as the one that opens the connection (#3583)', () => {
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const sdp = [
			'm=audio 9 UDP/TLS/RTP/SAVPF 111',
			'a=setup:actpass',
			'm=video 9 UDP/TLS/RTP/SAVPF 96',
			'a=setup:actpass',
			''
		].join('\r\n');
		const sent = (originator: string, type: string, text = sdp) => {
			const e = { originator, type, sdp: text };
			rtc.emit('sdp', e);
			return e.sdp;
		};
		// The first offer and those of a hold, a camera or a reconnect, on every line
		for (let i = 0; i < 2; i++) expect(sent('local', 'offer')).toBe(sdp.replaceAll('actpass', 'active'));
		// Asterisk's offers and our answers stay as they are
		expect(sent('remote', 'offer')).toBe(sdp);
		const answer = sdp.replaceAll('actpass', 'active');
		expect(sent('local', 'answer', answer)).toBe(answer);
	});

	test('the picture line Firefox bundles gets the port it shares, a refused one stays refused (#3584)', () => {
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const sent = (lines: string[], type = 'offer') => {
			const e = { originator: 'local', type, sdp: ['v=0', ...lines, ''].join('\r\n') };
			rtc.emit('sdp', e);
			return e.sdp.split('\r\n').slice(1, -1);
		};
		const audio = ['m=audio 35095 UDP/TLS/RTP/SAVPF 109', 'a=mid:0'];
		expect(
			sent([...audio, 'm=video 0 UDP/TLS/RTP/SAVPF 120', 'a=bundle-only', 'a=recvonly', 'a=mid:1'])
		).toEqual([...audio, 'm=video 35095 UDP/TLS/RTP/SAVPF 120', 'a=recvonly', 'a=mid:1']);
		const refused = [...audio, 'm=video 0 UDP/TLS/RTP/SAVPF 120', 'a=inactive'];
		expect(sent(refused)).toEqual(refused);
		expect(sent(refused, 'answer')).toEqual(refused);
	});

	test('says whether a 183 brought early media, and passes the far end holding', () => {
		const ua = createJsSIPUA(config);
		const s = ua.call('202', {} as MediaStream);
		const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
		const seen: unknown[] = [];
		s.on('progress', (early) => seen.push(['progress', early]));
		s.on('remoteHold', (held) => seen.push(['hold', held]));
		rtc.emit('progress', { response: { status_code: 180 } });
		rtc.emit('progress', { response: { status_code: 183, body: 'v=0' } });
		rtc.emit('hold', { originator: 'local' });
		rtc.emit('hold', { originator: 'remote' });
		rtc.emit('unhold', { originator: 'remote' });
		expect(seen).toEqual([
			['progress', false],
			['progress', true],
			['hold', true],
			['hold', false]
		]);
	});

	test('sends keys as RFC 4733, refers with Replaces and renegotiates with an ICE restart', () => {
		const ua = createJsSIPUA(config);
		const a = ua.call('202', {} as MediaStream);
		const b = ua.call('203', {} as MediaStream);
		const ra = (a as unknown as { rtc: FakeRTC }).rtc;
		const rb = (b as unknown as { rtc: FakeRTC }).rtc;
		a.sendDTMF('12#');
		a.refer('203', b);
		expect(a.renegotiate()).toBe(true);
		expect(ra.calls.find(([m]) => m === 'sendDTMF')![1]).toEqual([
			'12#',
			{ transportType: 'RFC2833', duration: 100, interToneGap: 70 }
		]);
		const refer = ra.calls.find(([m]) => m === 'refer')![1] as [string, { replaces: unknown }];
		expect(refer[0]).toBe('203');
		expect(refer[1].replaces).toBe(rb);
		const reneg = ra.calls.find(([m]) => m === 'renegotiate')![1] as [{ rtcOfferConstraints: unknown }];
		expect(reneg[0].rtcOfferConstraints).toEqual({ iceRestart: true });
	});

	describe("a call's microphone track follows mute and hold", () => {
		/** A session with a peer connection whose sender carries a track. */
		function withTrack() {
			const ua = createJsSIPUA(config);
			const s = ua.call('202', {} as MediaStream);
			const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
			const sender = {
				track: { kind: 'audio', enabled: true } as { kind: string; enabled: boolean },
				async replaceTrack(t: { kind: string; enabled: boolean }) {
					this.track = t;
				}
			};
			const pc = Object.assign(new EventTarget(), { getSenders: () => [sender] });
			rtc.connection = pc;
			rtc.emit('peerconnection', { peerconnection: pc });
			return { s, rtc, sender, on: () => sender.track.enabled };
		}

		test('mute, then hold, then resume: the track stays off', () => {
			const { s, on } = withTrack();
			s.setMuted(true);
			expect(on()).toBe(false);
			s.hold();
			s.unhold();
			expect(on()).toBe(false);
			s.setMuted(false);
			expect(on()).toBe(true);
		});

		test('the far end holds and resumes: off, then on', () => {
			const { rtc, on } = withTrack();
			rtc.remote(true);
			expect(on()).toBe(false);
			rtc.remote(false);
			expect(on()).toBe(true);
		});

		test('unmute while the far end holds keeps it off', () => {
			const { s, rtc, on } = withTrack();
			s.setMuted(true);
			rtc.remote(true);
			s.setMuted(false);
			expect(on()).toBe(false);
		});

		test('a track put on a held call is off, on a muted call too', async () => {
			const { s, sender } = withTrack();
			s.hold();
			await s.replaceTrack({ kind: 'audio', enabled: true } as unknown as MediaStreamTrack);
			expect(sender.track.enabled).toBe(false);
			s.unhold();
			s.setMuted(true);
			await s.replaceTrack({ kind: 'audio', enabled: true } as unknown as MediaStreamTrack);
			expect(sender.track.enabled).toBe(false);
		});

		test('a mute before the peer connection reaches JsSIP once it exists', () => {
			const ua = createJsSIPUA(config);
			const s = ua.call('202', {} as MediaStream);
			const rtc = (s as unknown as { rtc: FakeRTC }).rtc;
			s.setMuted(true);
			expect(rtc.calls.some(([m]) => m === 'mute')).toBe(false);
			const pc = Object.assign(new EventTarget(), { getSenders: () => [] });
			rtc.connection = pc;
			rtc.emit('peerconnection', { peerconnection: pc });
			expect(rtc.isMuted().audio).toBe(true);
		});

		test('a call answered while muted tells JsSIP', () => {
			const inbound = new FakeRTC();
			inbound.direction = 'incoming';
			inbound.answer = function () {
				this.connection = Object.assign(new EventTarget(), { getSenders: () => [] });
			};
			const ua = createJsSIPUA(config);
			let s: import('#lib/softphone/sip.ts').SipSession | undefined;
			ua.on('incoming', (x) => (s = x));
			made.ua[0]!.emit('newRTCSession', { originator: 'remote', session: inbound });
			s!.setMuted(true);
			s!.answer({} as MediaStream);
			expect(inbound.isMuted().audio).toBe(true);
		});

		test('a renegotiation of a muted call keeps the track off', () => {
			const { s, on } = withTrack();
			s.setMuted(true);
			s.renegotiate();
			expect(on()).toBe(false);
		});
	});
});
