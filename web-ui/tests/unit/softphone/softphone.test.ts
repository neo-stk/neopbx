// @vitest-environment node
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { ENDED_KEEP_MS, Softphone, endReason, type BesideAnswer } from '#lib/softphone/softphone.ts';
import { SoftphoneError, StayedInCall } from '#lib/softphone/types.ts';
import { CREDS, FakePC, rig, type FakeOutput, type FakeSession, type FakeTrack, type Rig } from './fakes.ts';

/** Lets the softphone's promises run. */
async function settle() {
	for (let i = 0; i < 20; i++) await Promise.resolve();
}

let r: Rig;
let phone: Softphone;

async function started() {
	phone = new Softphone(r.deps);
	phone.start();
	await settle();
}

async function registered() {
	await started();
	r.ua().up();
	await settle();
}

beforeEach(() => {
	r = rig();
});

afterEach(() => {
	vi.useRealTimers();
});

describe('sign-out (#1834)', () => {
	test('ends the calls and waits until their hang-ups are answered; a ringing call is left', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		const ringing = r.ua().ring('204');
		r.ua().unsettled = true;
		let done = false;
		const ending = phone.endCalls().then(() => (done = true));
		expect(s.did).toContain('hangup');
		expect(ringing.did).toEqual([]);
		expect(phone.snapshot().calls.find((c) => c.id === id)).toMatchObject({ state: 'ended', end: 'local' });
		await settle();
		expect(done).toBe(false);
		r.ua().settle();
		await ending;
		expect(done).toBe(true);
	});

	test('leaves an emergency call to its parties (#2840)', async () => {
		await registered();
		await phone.call('202');
		await phone.call('112');
		await phone.endCalls();
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['ended', 'dialing']);
	});

	test('waits at most the limit for the answers', async () => {
		vi.useFakeTimers();
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		r.ua().unsettled = true;
		let done = false;
		void phone.endCalls(5000).then(() => (done = true));
		await vi.advanceTimersByTimeAsync(4900);
		expect(done).toBe(false);
		await vi.advanceTimersByTimeAsync(100);
		expect(done).toBe(true);
	});
});

describe('registration', () => {
	test('fetches credentials, opens the socket of its device and registers', async () => {
		const states: string[] = [];
		phone = new Softphone(r.deps);
		phone.subscribe((s) => {
			if (states[states.length - 1] !== s.registration) states.push(s.registration);
		});
		phone.start();
		await settle();
		const ua = r.ua();
		expect(ua.config).toMatchObject({
			socketUrl: 'wss://pbx.example.com/ws/sip?device=web1',
			uri: 'sip:dev-web1@pbx.example.com',
			username: 'dev-web1',
			password: 'pw-1',
			displayName: 'Ada Lang'
		});
		expect(ua.started).toBe(true);
		ua.emit('connected');
		ua.emit('registered');
		expect(states).toEqual(['off', 'fetching_credentials', 'connecting', 'registering', 'registered']);
		expect(phone.snapshot()).toMatchObject({ extension: '201', display_name: 'Ada Lang', error: null });
	});

	test.each([
		[{ status: 409, code: 'no_extension' }, 'no_extension'],
		[{ status: 409, code: 'device_disabled' }, 'device_disabled'],
		[{ status: 409, code: 'device_limit' }, 'device_limit'],
		[{ status: 401, code: 'session_required' }, 'signed_out'],
		[{ status: 403, code: 'not_while_impersonating' }, 'viewing_as']
	])('a refused credentials request %o stops with %s', async (failure, code) => {
		r.credentials = [failure];
		await started();
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: code });
		expect(r.uas).toHaveLength(0);
	});

	test('a call while an admin is signed in as the person says why it cannot leave', async () => {
		r.credentials = [{ status: 403, code: 'not_while_impersonating' }];
		await started();
		await expect(phone.call('201')).rejects.toMatchObject({ code: 'viewing_as' });
	});

	test('a server that cannot be reached is tried again', async () => {
		vi.useFakeTimers();
		r.credentials = [{ status: 0, code: null }, CREDS];
		await started();
		expect(phone.snapshot()).toMatchObject({ registration: 'reconnecting', error: 'network' });
		await vi.advanceTimersByTimeAsync(1000);
		expect(r.uas).toHaveLength(1);
		expect(phone.snapshot().registration).toBe('connecting');
		r.ua().emit('disconnected', 1006);
		await settle();
		expect(r.credentialCalls).toBe(2);
	});

	test.each([
		[4401, 'signed_out'],
		[4403, 'device_disabled'],
		[4404, 'device_removed'],
		[4000, 'replaced'],
		[1008, 'server'],
		[1009, 'server']
	])('the socket closed with %i stops with %s', async (code, error) => {
		await registered();
		r.ua().emit('disconnected', code);
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error });
		expect(r.ua().stopped).toBe(true);
	});

	// #2840: whoever takes the device or the session away does not end the
	// person's side of an emergency call
	test.each([
		['its socket ends for good', () => r.ua().emit('disconnected', 4404), 'device_removed'],
		['the session ends', () => r.ua().emit('disconnected', 4401), 'signed_out'],
		['the person removes the device', () => phone.markDeviceRemoved(), 'device_removed'],
		[
			'the server gives no credentials any more',
			() => {
				r.credentials = [{ status: 409, code: 'no_extension' }];
				r.ua().emit('registrationFailed', 403);
			},
			'no_extension'
		]
	])('an emergency call goes on when %s', async (_, end, error) => {
		await registered();
		await phone.call('112');
		const ua = r.ua();
		const session = ua.sessions[0]!;
		session.emit('accepted');
		session.emit('confirmed');
		end();
		await settle();
		const call = () => phone.snapshot().calls[0]!;
		expect(call().state).toBe('active');
		expect(session.did).not.toContain('hangup');
		expect(ua.stopped).toBe(false);
		expect(ua.detached).toBe(true);
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error });

		// Connecting again waits for its end, and takes a new device then
		r.credentials = [{ ...CREDS, device_id: 'dev-new' }];
		phone.start();
		await settle();
		expect(r.uas).toHaveLength(1);
		phone.hangup(call().id);
		await settle();
		expect(ua.stopped).toBe(true);
		expect(r.uas).toHaveLength(2);
	});

	test('an emergency call outlives the session on its socket, and nothing else does (#2598)', async () => {
		await registered();
		await phone.call('202');
		const ringing = r.ua().ring('204');
		await phone.call('112');
		const ua = r.ua();
		const [other, emergency] = [ua.sessions[0]!, ua.sessions[2]!];
		emergency.emit('accepted');
		emergency.emit('confirmed');
		phone.endSession();
		const states = () => phone.snapshot().calls.map((c) => c.state);
		expect(states()).toEqual(['ended', 'ended', 'active']);
		expect(other.did).toContain('hangup');
		// It goes on ringing on the person's other devices
		expect(ringing.did).toEqual([]);
		expect(ua.detached).toBe(false);

		// No new call, in or out
		const late = ua.ring('205');
		expect(states()).toHaveLength(3);
		expect(late.did).toEqual([]);
		await expect(phone.call('203')).rejects.toThrow();

		// A lost socket leaves the audio: the server takes no new one
		ua.emit('disconnected', 1006);
		expect(states()[2]).toBe('active');
		expect(ua.detached).toBe(true);
		expect(r.uas).toHaveLength(1);

		phone.hangup(phone.snapshot().calls[2]!.id);
		expect(emergency.did).toContain('hangup');
		expect(ua.stopped).toBe(true);
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: 'signed_out' });
	});

	test('a sign-out during an emergency call leaves it a connection that comes back (#2598)', async () => {
		await registered();
		await phone.call('202');
		await phone.call('112');
		const ua = r.ua();
		const [other, emergency] = [ua.sessions[0]!, ua.sessions[1]!];
		emergency.emit('accepted');
		emergency.emit('confirmed');
		phone.endSession(true);
		expect(other.did).toContain('hangup');
		ua.ring('205');
		expect(phone.snapshot().calls).toHaveLength(2);
		await expect(phone.call('203')).rejects.toThrow();
		ua.emit('disconnected', 1006);
		expect(ua.detached).toBe(false);
		expect(phone.snapshot().calls[1]!.state).toBe('recovering');
		ua.up();
		await settle();
		expect(phone.snapshot().registration).toBe('registered');
	});

	test('signed out everywhere meanwhile, a lost connection ends the emergency call only once it hears nothing (#2598)', async () => {
		vi.useFakeTimers();
		await registered();
		await phone.call('112');
		const ua = r.ua();
		const emergency = ua.sessions[0]!;
		emergency.emit('accepted');
		emergency.emit('confirmed');
		phone.endSession(true);
		// The server ended the session for good: no socket and no credentials
		r.credentials = [{ status: 401, code: 'session_signed_out' }];
		for (let i = 0; i < 5; i++) ua.emit('disconnected', 1006);
		await vi.advanceTimersByTimeAsync(100);
		expect(ua.detached).toBe(true);
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		await vi.advanceTimersByTimeAsync(60_000);
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		phone.hangup(phone.snapshot().calls[0]!.id);
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: 'signed_out' });
	});

	test('a call that may be the emergency service calling back outlives the session too (#2598)', async () => {
		await registered();
		const back = r.ua().ring('030112');
		const id = phone.snapshot().calls[0]!.id;
		await phone.answer(id);
		back.emit('accepted');
		back.emit('confirmed');
		expect(phone.emergencyCallUp()).toBe(false);
		phone.setCallBack(id, true);
		expect(phone.emergencyCallUp()).toBe(true);
		await phone.endCalls();
		phone.endSession();
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		expect(back.did).not.toContain('hangup');
	});

	test('a call back marked on its INVITE outlives a sign-out that the server never told more about (#3205)', async () => {
		await registered();
		const answered = async (callBack: boolean) => {
			const s = r.ua().ring('030112', 'Leitstelle', callBack);
			const id = phone.snapshot().calls.at(-1)!.id;
			await phone.answer(id);
			s.emit('accepted');
			s.emit('confirmed');
			return s;
		};
		const ordinary = await answered(false);
		await phone.endCalls();
		expect(ordinary.did).toContain('hangup');
		const back = await answered(true);
		expect(phone.emergencyCallUp()).toBe(true);
		await phone.endCalls();
		expect(back.did).not.toContain('hangup');
	});

	test('new credentials of another device wait while the server keeps this one for the call back', async () => {
		vi.useFakeTimers();
		await registered();
		r.credentials = [{ ...CREDS, device_id: 'dev-new', password: 'pw-new' }];
		await vi.advanceTimersByTimeAsync(24 * 3600 * 1000);
		expect(r.uas).toHaveLength(1);
		expect(r.ua().passwords).not.toContain('pw-new');
	});

	test('an ordinary call ends with its device while the emergency call goes on', async () => {
		await registered();
		await phone.call('202');
		await phone.call('112');
		r.ua().emit('disconnected', 4404);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['ended', 'dialing']);
	});

	test('removing this device clears its device id and start() reconnects with fresh credentials', async () => {
		await registered();
		r.ua().emit('disconnected', 4404);
		expect(phone.snapshot()).toMatchObject({
			registration: 'failed',
			error: 'device_removed',
			device_id: null
		});
		r.credentials = [{ ...CREDS, device_id: 'dev-new' }];
		phone.start();
		await settle();
		r.ua().up();
		expect(phone.snapshot()).toMatchObject({
			registration: 'registered',
			error: null,
			device_id: 'dev-new'
		});
	});

	test('a broken socket reconnects, and asks for credentials again when it keeps failing', async () => {
		await registered();
		const ua = r.ua();
		ua.emit('disconnected', 1006);
		expect(phone.snapshot()).toMatchObject({ registration: 'reconnecting', error: 'network' });
		expect(ua.stopped).toBe(false);
		expect(r.credentialCalls).toBe(1);
		ua.emit('disconnected', 1006);
		await settle();
		expect(r.credentialCalls).toBe(2);
		ua.up();
		expect(phone.snapshot().registration).toBe('registered');
	});

	test('a line that stays offline asks for credentials once per pair of failed connects', async () => {
		await started();
		for (const requests of [1, 2, 2, 3, 3, 4]) {
			r.ua().emit('disconnected', 1006);
			await settle();
			expect(r.credentialCalls).toBe(requests);
		}
	});

	test('a session that ended while the socket was down stops the softphone', async () => {
		await registered();
		r.credentials = [{ status: 401, code: 'session_required' }];
		r.ua().emit('disconnected', 1006);
		r.ua().emit('disconnected', 1006);
		await settle();
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: 'signed_out' });
	});

	test('a refused registration takes a new password once', async () => {
		await registered();
		r.credentials = [{ ...CREDS, password: 'pw-2' }];
		r.ua().emit('registrationFailed', 401);
		await settle();
		expect(r.ua().passwords).toEqual(['pw-2']);
		expect(r.ua().registers).toBe(1);
	});

	test('a refused registration with the same password stops', async () => {
		await registered();
		r.ua().emit('registrationFailed', 403);
		await settle();
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: 'registration_refused' });
	});

	test('credentials are renewed before they expire', async () => {
		vi.useFakeTimers({ now: Date.parse('2026-12-05T09:00:00.000Z') });
		await registered();
		r.credentials = [{ ...CREDS, password: 'pw-3', expires_at: '2026-12-06T09:00:00.000Z' }];
		// 12 hours left: the softphone asks again after 60 % of them
		await vi.advanceTimersByTimeAsync(0.6 * 12 * 3600_000 - 1000);
		expect(r.credentialCalls).toBe(1);
		await vi.advanceTimersByTimeAsync(2000);
		expect(r.credentialCalls).toBe(2);
		expect(r.ua().passwords).toEqual(['pw-3']);
		expect(r.ua().registers).toBe(1);
	});

	test('a browser without WebRTC says so', async () => {
		r.deps.supported = () => false;
		await started();
		expect(phone.snapshot()).toMatchObject({ registration: 'failed', error: 'unsupported_browser' });
	});

	test('stop unregisters, ends calls and lets another tab have it', async () => {
		await registered();
		const s = r.ua().ring();
		phone.stop();
		expect(s.did).toContain('hangup');
		expect(r.ua().stopped).toBe(true);
		expect(r.owner.state).toBe('none');
		expect(phone.snapshot().registration).toBe('off');
	});
});

describe('one owner across tabs', () => {
	test('waits while another tab owns the web caller and starts when it gets it', async () => {
		r.owner.held = true;
		await started();
		expect(phone.snapshot().registration).toBe('other_tab');
		expect(r.uas).toHaveLength(0);
		r.owner.grant();
		await settle();
		expect(r.uas).toHaveLength(1);
	});

	test('lets another tab take over only without calls', async () => {
		await registered();
		const s = r.ua().ring();
		expect(r.owner.onTakeOverRequest?.()).toBe(false);
		phone.hangup(s.id);
		expect(r.owner.onTakeOverRequest?.()).toBe(true);
		expect(r.ua().stopped).toBe(true);
	});

	test('stops when another tab took over', async () => {
		await registered();
		r.owner.lose();
		expect(phone.snapshot().registration).toBe('other_tab');
		expect(r.ua().stopped).toBe(true);
	});
});

describe('calls', () => {
	test('places a call: ringback while it rings, then active with the far audio playing', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		expect(phone.snapshot().calls[0]).toMatchObject({ id, state: 'dialing', direction: 'outgoing' });
		s.emit('progress', false);
		expect(phone.snapshot().calls[0]!.state).toBe('ringing_out');
		expect(r.media.playing('ringback')).toBe(1);
		s.emit('accepted');
		s.emit('confirmed');
		expect(r.media.playing('ringback')).toBe(0);
		expect(phone.snapshot()).toMatchObject({ current: id, microphone: 'granted' });
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		const far = {} as MediaStream;
		s.emit('track', far);
		expect(r.media.outputs[0]!.played).toEqual([far]);
	});

	test('early media plays instead of the local ringback', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('progress', true);
		expect(r.media.playing('ringback')).toBe(0);
	});

	test('asks for the chosen number in the INVITE, and sends nothing without one (#402)', async () => {
		await registered();
		await phone.call('+493023125999', '+493023125030');
		await phone.call('202');
		expect(r.ua().headers).toEqual([['X-NeoPBX-Caller-ID: +493023125030'], undefined]);
	});

	test('refuses what is not a number', async () => {
		await registered();
		await expect(phone.call('sip:evil@example.com')).rejects.toThrow();
		await expect(phone.call('2 0-2')).resolves.toBeTruthy();
		expect(r.ua().sessions[0]!.remote.number).toBe('202');
	});

	test('cannot call before it is registered', async () => {
		await started();
		await expect(phone.call('202')).rejects.toBeInstanceOf(SoftphoneError);
	});

	// No call leaves without the registration: for an emergency number the
	// person is told to use another phone, and the web caller connects
	// again at once (#1904)
	test('an emergency number while it is not registered says to use another phone and connects again', async () => {
		await started();
		const recover = vi.spyOn(phone, 'recoverConnection');
		const emergency = (await phone.call('112').catch((e: unknown) => e)) as SoftphoneError;
		expect(emergency.code).toBe('emergency_unavailable');
		expect(recover).toHaveBeenCalledOnce();
		const ordinary = (await phone.call('202').catch((e: unknown) => e)) as SoftphoneError;
		expect(ordinary.code).toBe('network');
		expect(recover).toHaveBeenCalledOnce();
		expect(phone.emergencyNumberOf('#31#112##')).toBe('112');
		expect(phone.emergencyNumberOf('202')).toBeNull();
		// In any form call() takes: a pause after the number too
		expect(phone.emergencyNumberOf('112p4')).toBe('112');
		const paused = (await phone.call('112p4').catch((e: unknown) => e)) as SoftphoneError;
		expect(paused.code).toBe('emergency_unavailable');
		expect(recover).toHaveBeenCalledTimes(2);
	});

	test('a denied microphone ends a call before it starts, with a typed error', async () => {
		await registered();
		r.media.next = 'NotAllowedError';
		const err = await phone.call('202').catch((e: unknown) => e);
		expect(err).toBeInstanceOf(SoftphoneError);
		expect((err as SoftphoneError).code).toBe('microphone_denied');
		expect(phone.snapshot().microphone).toBe('denied');
		expect(r.ua().sessions).toHaveLength(0);
	});

	// P84, P84a (#1883): an emergency call is never refused for the
	// microphone. It goes out with a silent track, the call says so until
	// the far end can hear the person, and the microphone joins the call.
	const DE = {
		country: 'DE',
		numbers: ['110', '112'],
		forms: { '112': '112', '#31#112': '112', '110': '110' }
	};
	const FR = { country: 'FR', numbers: ['112', '15'], forms: { '112': '112', '15': '15', '365115': '15' } };
	const callOf = (id: string) => phone.snapshot().calls.find((c) => c.id === id)!;

	// A string the field and SIP refuse that the server reads as an
	// emergency number goes out as the bare number (P158a (5))
	test('an emergency number with a pause, tones, an extension or codes before a plus goes out as the bare number', async () => {
		await registered();
		phone.setEmergencyList({ ...DE, forms: { ...DE.forms, '+49112': '112' } });
		for (const dialled of ['112p4', '112 ext 5', '112,1', '#31#*31#+49112']) {
			await phone.call(dialled);
			expect(r.ua().sessions.at(-1)!.remote.number, dialled).toBe('112');
		}
		for (const x of r.ua().sessions) x.emit('ended', { by: 'remote', status: 0, cause: 'normal' });
		r.media.next = 'NotAllowedError';
		const id = await phone.call('112w4');
		expect(callOf(id)).toMatchObject({ microphone_off: true });
		await expect(phone.call('202p4')).rejects.toThrow('not a number');
		await expect(phone.call('112a')).rejects.toThrow('not a number');
		expect(phone.dialTargetOf('202')).toBe('202');
	});

	test('an emergency call goes out without the microphone and takes it once allowed', async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		for (const dialled of ['112', '112##', '#31#*31#112', '1 1 2']) {
			const id = await phone.call(dialled);
			expect(callOf(id), dialled).toMatchObject({ microphone_off: true, microphone_missing: true });
		}
		expect(r.ua().streams).toEqual(r.media.silences.map((x) => x.stream));
		r.media.next = 'ok';
		const id = phone.snapshot().calls[0]!.id;
		await phone.turnOnMicrophone(id);
		expect(callOf(id)).toMatchObject({ microphone_off: false, microphone_missing: false });
		expect(r.ua().sessions[0]!.tracks).toEqual([r.media.opened[0]!.stream.tracks[0]!.clones[0]]);
		expect(r.media.silences[0]!.stopped).toBe(true);
	});

	// The server reads the number as for the call itself (P84a (3)): its
	// answer within the second decides, and only without one does the
	// softphone read the number itself.
	test("the server's answer within the second decides whether a call goes out without the microphone", async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		const asked: [string, string | null][] = [];
		const says = new Map([
			['9112', true],
			['112', false]
		]);
		r.deps.checkEmergency = async (n, device) => {
			asked.push([n, device]);
			return says.get(n) ?? false;
		};
		// An outside line's 9 the softphone does not know of
		const id = await phone.call('9112');
		expect(callOf(id)).toMatchObject({ microphone_off: true, microphone_missing: true });
		expect(asked).toEqual([['9112', 'web1']]);
		// The server says no: refused as any call without a microphone
		const err = await phone.call('112').catch((e: unknown) => e);
		expect((err as SoftphoneError).code).toBe('microphone_denied');
		expect(r.ua().sessions).toHaveLength(1);
	});

	test('without an answer from the server within the second, or with an error, the softphone reads the number itself', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		let signal: AbortSignal | null = null;
		r.deps.checkEmergency = (_n, _d, s) => {
			signal = s;
			return new Promise(() => undefined);
		};
		const placed = phone.call('112');
		await vi.advanceTimersByTimeAsync(990);
		expect(r.ua().sessions).toHaveLength(0);
		await vi.advanceTimersByTimeAsync(20);
		const id = await placed;
		expect(callOf(id)).toMatchObject({ microphone_off: true });
		expect(signal!.aborted).toBe(true);
		phone.askBeside = async () => 'take';
		const refused = phone.call('9112').catch((e: unknown) => e);
		await vi.advanceTimersByTimeAsync(1010);
		expect(((await refused) as SoftphoneError).code).toBe('microphone_denied');
		r.deps.checkEmergency = async () => {
			throw new Error('offline');
		};
		const id2 = await phone.call('112');
		expect(callOf(id2)).toMatchObject({ microphone_off: true });
	});

	// One microphone request at a time (recheck of #1896): while the prompt
	// is open, every call, answer, turn-on and change shares the request,
	// so no second stream is left open after the calls.
	const liveMic = () => {
		const out: string[] = [];
		const walk = (t: FakeTrack) => {
			if (t.readyState === 'live') out.push(t.label);
			for (const c of t.clones) walk(c);
		};
		for (const o of r.media.opened) for (const t of o.stream.tracks) walk(t);
		return out;
	};
	const endCall = (i: number) =>
		r.ua().sessions[i]!.emit('ended', { by: 'remote', status: 0, cause: 'normal' });

	test('Turn on microphone pressed while the prompt is open leaves no microphone open after the call', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const placed = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		const id = await placed;
		const pressed = phone.turnOnMicrophone(id).catch((e: unknown) => e);
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		await pressed;
		expect(r.media.opened).toHaveLength(1);
		expect(callOf(id)).toMatchObject({ microphone_off: false });
		endCall(0);
		await vi.advanceTimersByTimeAsync(0);
		expect(liveMic()).toEqual([]);
	});

	test('two emergency calls in a row while the prompt stays open leave no microphone open after both', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const p1 = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		phone.hangup(await p1);
		endCall(0);
		const p2 = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		const id2 = await p2;
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		expect(r.media.opened).toHaveLength(1);
		expect(callOf(id2)).toMatchObject({ microphone_off: false });
		endCall(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(liveMic()).toEqual([]);
	});

	test('a call answered while the emergency call waits on the prompt leaves no microphone open after both', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const p1 = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		await p1;
		r.ua().ring('201');
		await vi.advanceTimersByTimeAsync(0);
		const inId = phone.snapshot().calls.find((c) => c.state === 'ringing_in')!.id;
		const answered = phone.answer(inId);
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		await answered;
		expect(r.media.opened).toHaveLength(1);
		for (let i = 0; i < r.ua().sessions.length; i++) endCall(i);
		await vi.advanceTimersByTimeAsync(0);
		expect(liveMic()).toEqual([]);
	});

	test('a microphone chosen while the prompt is open is the one the call gets', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const placed = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		const id = await placed;
		const chosen = phone.selectMicrophone('mic-2');
		r.media.next = 'ok';
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		await chosen;
		expect(r.media.opened.map((o) => o.deviceId)).toEqual(['', 'mic-2']);
		expect(r.ua().sessions[0]!.tracks.at(-1)).toBe(r.media.opened[1]!.stream.tracks[0]!.clones[0]);
		expect(callOf(id)).toMatchObject({ microphone_off: false });
		endCall(0);
		await vi.advanceTimersByTimeAsync(0);
		expect(liveMic()).toEqual([]);
	});

	test('turning the microphone on says whether it is blocked or missing', async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotFoundError';
		const id = await phone.call('112');
		const missing = (await phone.turnOnMicrophone(id).catch((e: unknown) => e)) as SoftphoneError;
		expect([missing.code, missing.microphone]).toEqual(['microphone_unavailable', 'missing']);
		r.media.next = 'NotAllowedError';
		const blocked = (await phone.turnOnMicrophone(id).catch((e: unknown) => e)) as SoftphoneError;
		expect([blocked.code, blocked.microphone]).toEqual(['microphone_denied', null]);
	});

	test('a call that gets its microphone does not wait for the server', async () => {
		await registered();
		let signal: AbortSignal | null = null;
		r.deps.checkEmergency = (_n, _d, s) => {
			signal = s;
			return new Promise(() => undefined);
		};
		const id = await phone.call('202');
		expect(callOf(id)).toMatchObject({ microphone_off: false });
		expect(signal!.aborted).toBe(true);
	});

	test('an emergency call waits a second for a prompt that never settles, then goes out silent and takes the microphone when it is allowed', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const placed = phone.call('112');
		await vi.advanceTimersByTimeAsync(990);
		expect(r.ua().sessions).toHaveLength(0);
		await vi.advanceTimersByTimeAsync(20);
		const id = await placed;
		expect(callOf(id)).toMatchObject({ microphone_off: true, microphone_missing: true });
		expect(r.ua().streams).toEqual([r.media.silences[0]!.stream]);
		// The person allows it: the microphone joins the call
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		expect(r.ua().sessions[0]!.tracks).toEqual([r.media.opened[0]!.stream.tracks[0]!.clones[0]]);
		expect(callOf(id)).toMatchObject({ microphone_off: false, microphone_missing: false });
		expect(r.media.silences[0]!.stopped).toBe(true);
	});

	test('a microphone allowed after the call ended opens nothing, and the silent track ends with the call', async () => {
		vi.useFakeTimers();
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'pending';
		const placed = phone.call('112');
		await vi.advanceTimersByTimeAsync(1000);
		const id = await placed;
		phone.hangup(id);
		r.ua().sessions[0]!.emit('ended', { by: 'local', status: 0, cause: 'normal' });
		expect(r.media.silences[0]!.stopped).toBe(true);
		r.media.allow();
		await vi.advanceTimersByTimeAsync(0);
		expect(r.ua().sessions[0]!.tracks).toHaveLength(0);
		expect(r.media.opened[0]!.stream.tracks[0]!.readyState).toBe('ended');
		expect(phone.snapshot().microphone).toBe('granted');
	});

	test('turned on while muted or on hold, the note stays until the far end can hear the person', async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		const id = await phone.call('112');
		const s = r.ua().sessions[0]!;
		s.emit('accepted');
		s.emit('confirmed');
		phone.setMuted(true);
		r.media.next = 'ok';
		await phone.turnOnMicrophone(id);
		// The call's own track comes on off, and the SIP library is told the mute
		expect((s.tracks[0] as { enabled: boolean }).enabled).toBe(false);
		expect(s.mutes.at(-1)).toBe(true);
		expect(callOf(id)).toMatchObject({ microphone_off: true, microphone_missing: false });
		phone.setMuted(false);
		expect(callOf(id).microphone_off).toBe(false);
		phone.hold(id);
		expect(callOf(id).microphone_off).toBe(true);
		phone.resume(id);
		expect(callOf(id).microphone_off).toBe(false);
	});

	test('a change of microphone puts it on a silent emergency call too', async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		const id = await phone.call('112');
		r.media.next = 'ok';
		await phone.selectMicrophone('mic-2');
		expect(r.media.opened[0]!.deviceId).toBe('mic-2');
		expect(r.ua().sessions[0]!.tracks).toEqual([r.media.opened[0]!.stream.tracks[0]!.clones[0]]);
		expect(callOf(id)).toMatchObject({ microphone_off: false, microphone_missing: false });
		expect(r.media.silences[0]!.stopped).toBe(true);
	});

	test('without the microphone only an emergency number of the list goes out', async () => {
		await registered();
		phone.setEmergencyList(DE);
		r.media.next = 'NotAllowedError';
		// French 15 is no emergency number on a German server's list, and
		// 3651 is no code there (P84a)
		for (const dialled of ['202', '1120', '11##2', '#31#202', '15', '3651112']) {
			const err = await phone.call(dialled).catch((e: unknown) => e);
			expect((err as SoftphoneError).code, dialled).toBe('microphone_denied');
		}
		expect(r.ua().sessions).toHaveLength(0);
		// On a French server's list 15 is one, also behind 3651
		phone.setEmergencyList(FR);
		await expect(phone.call('15')).resolves.toBeTruthy();
		await expect(phone.call('3651112')).resolves.toBeTruthy();
		// Without the server's list every country's numbers count (P90)
		phone.setEmergencyList(null);
		await expect(phone.call('144')).resolves.toBeTruthy();
		await expect(phone.call('+41 144')).resolves.toBeTruthy();
	});

	test('a missing microphone is unavailable', async () => {
		await registered();
		r.media.next = 'NotFoundError';
		expect(await phone.requestMicrophone()).toBe('unavailable');
	});

	test('asking for the microphone ahead keeps it closed until a call', async () => {
		await registered();
		expect(await phone.requestMicrophone()).toBe('granted');
		expect(r.media.opened[0]!.stream.tracks[0]!.readyState).toBe('ended');
	});

	test('an incoming call rings on the ringer, is answered and ends', async () => {
		vi.useFakeTimers();
		await registered();
		phone.selectRinger('spk-2');
		const s = r.ua().ring('202', 'Ben Kohl');
		expect(phone.snapshot().calls[0]).toMatchObject({
			state: 'ringing_in',
			direction: 'incoming',
			remote: { number: '202', name: 'Ben Kohl' }
		});
		expect(r.media.tones[0]).toMatchObject({ kind: 'ring', deviceId: 'spk-2', stopped: false });
		await phone.answer(s.id);
		expect(r.media.playing('ring')).toBe(0);
		expect(s.did).toContain('answer');
		s.emit('confirmed');
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'remote' });
		// The microphone closes with the last call; the ended call stays a moment
		expect(r.media.opened[0]!.stream.tracks[0]!.readyState).toBe('ended');
		await vi.advanceTimersByTimeAsync(ENDED_KEEP_MS);
		expect(phone.snapshot().calls).toHaveLength(0);
	});

	test('declining a ringing call sends 603, which declines it on every device', async () => {
		await registered();
		const s = r.ua().ring();
		phone.hangup(s.id);
		expect(s.did).toEqual(['decline']);
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'local' });
	});

	test('a second call holds the first; switching holds the other again', async () => {
		await registered();
		const a = await phone.call('202');
		const sa = r.ua().sessions[0]!;
		sa.emit('confirmed');
		const sb = r.ua().ring('203', 'Cleo');
		await phone.answer(sb.id);
		sb.emit('confirmed');
		expect(sa.did).toEqual(['hold']);
		expect(phone.snapshot().current).toBe(sb.id);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['held', 'active']);
		phone.switchTo(a);
		expect(sa.did).toEqual(['hold', 'unhold']);
		expect(sb.did).toContain('hold');
		expect(phone.snapshot().current).toBe(a);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['active', 'held']);
	});

	test('switching back while a second outgoing call still rings stops ringback and holds it on answer', async () => {
		await registered();
		const a = await phone.call('202');
		const sa = r.ua().sessions[0]!;
		sa.emit('confirmed');
		const b = await phone.call('203');
		const sb = r.ua().sessions[1]!;
		sb.emit('progress', false);
		expect(r.media.playing('ringback')).toBe(1);

		phone.switchTo(a);
		expect(r.media.playing('ringback')).toBe(0);
		expect(phone.snapshot().current).toBe(a);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['active', 'ringing_out']);

		// Progress after switching away does not restart ringback over the active call
		sb.emit('progress', false);
		expect(r.media.playing('ringback')).toBe(0);

		// When the second call answers while the first is active, it goes on hold instead of both talking
		sb.emit('confirmed');
		expect(sb.did).toContain('hold');
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['active', 'held']);
		expect(phone.snapshot().current).toBe(a);

		// Ending the active call while another call is still remote-held or ringing moves current to it
		sa.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().current).toBe(b);
	});

	test('an emergency service that answers while the person is back at another call is not put on hold', async () => {
		await registered();
		const a = await phone.call('202');
		const sa = r.ua().sessions[0]!;
		sa.emit('confirmed');
		const help = await phone.call('112');
		const sh = r.ua().sessions[1]!;
		sh.emit('progress', false);
		phone.switchTo(a);
		sh.emit('confirmed');
		expect(sh.did).not.toContain('hold');
		expect(sa.did.at(-1)).toBe('hold');
		expect(phone.snapshot().current).toBe(help);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['held', 'active']);
	});

	test('ending the current call while a second outgoing call still rings moves current to it', async () => {
		await registered();
		const a = await phone.call('202');
		const sa = r.ua().sessions[0]!;
		sa.emit('confirmed');
		const b = await phone.call('203');
		const sb = r.ua().sessions[1]!;
		sb.emit('progress', false);
		phone.switchTo(a);
		sa.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().current).toBe(b);
	});

	test('a recovering call is held when another call becomes current, so both never end up active', async () => {
		await registered();
		await phone.call('202');
		const sa = r.ua().sessions[0]!;
		sa.emit('confirmed');
		r.ua().emit('disconnected', 1006);
		expect(phone.snapshot().calls[0]!.state).toBe('recovering');
		r.ua().up();
		// While A is still renegotiating, B is answered
		const sb = r.ua().ring('203', 'Cleo');
		await phone.answer(sb.id);
		sb.emit('confirmed');
		sa.emit('renegotiated', true);
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['held', 'active']);
	});

	test('the far end holding shows, and our hold wins over it', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		s.emit('remoteHold', true);
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'remote_held', remote_hold: true });
		phone.hold(id);
		expect(phone.snapshot().calls[0]!.state).toBe('held');
		s.emit('remoteHold', false);
		expect(phone.snapshot().calls[0]!.state).toBe('held');
		phone.resume(id);
		expect(phone.snapshot().calls[0]!.state).toBe('active');
	});

	test('mute disables the microphone track for every call', async () => {
		await registered();
		await phone.call('202');
		const track = r.media.opened[0]!.stream.tracks[0]!;
		phone.setMuted(true);
		expect(track.enabled).toBe(false);
		expect(phone.snapshot().muted).toBe(true);
		phone.setMuted(false);
		expect(track.enabled).toBe(true);
	});

	test('a microphone opened while muted stays muted', async () => {
		await registered();
		phone.setMuted(true);
		await phone.call('202');
		expect(r.media.opened[0]!.stream.tracks[0]!.enabled).toBe(false);
	});

	// The SIP library turns the track on again when a hold ends or a call
	// renegotiates, unless it knows the call is muted: every call, new or
	// running, is told.
	test('every call is told the mute, so a resume keeps it muted', async () => {
		await registered();
		await phone.call('202');
		const first = r.ua().sessions[0]!;
		expect(first.mutes).toEqual([false]);
		phone.setMuted(true);
		expect(first.mutes).toEqual([false, true]);
		await phone.call('203');
		expect(r.ua().sessions[1]!.mutes).toEqual([true]);
		phone.setMuted(false);
		expect(first.mutes.at(-1)).toBe(false);
		expect(r.ua().sessions[1]!.mutes.at(-1)).toBe(false);
	});

	test('keys go out as RFC 4733 events, only while talking and only real keys', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		phone.sendDTMF(id, '1');
		expect(s.dtmf).toEqual([]);
		s.emit('confirmed');
		phone.sendDTMF(id, '12#a');
		expect(s.dtmf).toEqual(['12#A']);
		expect(() => phone.sendDTMF(id, '1;2')).toThrow();
	});

	test('a blind transfer refers the call and ends it as transferred', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		phone.blindTransfer(id, '203');
		expect(s.referred).toEqual({ target: '203', replaces: undefined });
		expect(phone.snapshot().calls[0]!.transferring).toBe(true);
		s.emit('transferResult', true);
		expect(s.did).toContain('hangup');
		expect(phone.snapshot().calls[0]).toMatchObject({
			state: 'ended',
			end: 'transferred',
			transferring: false
		});
	});

	test('a failed transfer keeps the call', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		phone.blindTransfer(id, '203');
		s.emit('transferResult', false);
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'active', transferring: false });
	});

	test('an attended transfer refers with Replaces and ends both calls', async () => {
		await registered();
		const first = await phone.call('202');
		const s1 = r.ua().sessions[0]!;
		s1.emit('confirmed');
		const consult = await phone.call('203');
		const s2 = r.ua().sessions[1]!;
		s2.emit('confirmed');
		phone.attendedTransfer(first, consult);
		expect(s1.referred).toEqual({ target: '203', replaces: s2 });
		s1.emit('transferResult', true);
		expect(phone.snapshot().calls.map((c) => [c.state, c.end])).toEqual([
			['ended', 'transferred'],
			['ended', 'transferred']
		]);
	});

	test('a hang-up from the far end after it took the REFER ends the call as transferred, before the NOTIFY (#2492)', async () => {
		await registered();
		const first = await phone.call('202');
		const s1 = r.ua().sessions[0]!;
		s1.emit('confirmed');
		const consult = await phone.call('203');
		const s2 = r.ua().sessions[1]!;
		s2.emit('confirmed');
		phone.attendedTransfer(first, consult);
		s1.emit('transferAccepted');
		// Asterisk's BYE overtakes its NOTIFY of the transfer's success
		s1.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'transferred' });
		// The server hangs the consultation call up itself
		s2.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().calls.map((c) => c.end)).toEqual(['transferred', 'transferred']);
		// The NOTIFY that comes after changes nothing
		s1.emit('transferResult', true);
		expect(phone.snapshot().calls.map((c) => c.end)).toEqual(['transferred', 'transferred']);
	});

	test('the consultation call stays when the first call ends before the transfer is refused (#2580)', async () => {
		await registered();
		const first = await phone.call('202');
		const s1 = r.ua().sessions[0]!;
		s1.emit('confirmed');
		const consult = await phone.call('203');
		const s2 = r.ua().sessions[1]!;
		s2.emit('confirmed');
		phone.attendedTransfer(first, consult);
		s1.emit('transferAccepted');
		s1.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		s1.emit('transferResult', false);
		expect(s2.did).not.toContain('hangup');
		expect(phone.snapshot().calls.map((c) => [c.state, c.end])).toEqual([
			['ended', 'remote'],
			['active', null]
		]);
		// Its own end is the far side's again
		s2.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().calls.find((c) => c.id === consult)!.end).toBe('remote');
	});

	test('a transfer after a refused one leaves the consultation call of that one alone', async () => {
		await registered();
		const first = await phone.call('202');
		const s1 = r.ua().sessions[0]!;
		s1.emit('confirmed');
		const consult = await phone.call('203');
		const s2 = r.ua().sessions[1]!;
		s2.emit('confirmed');
		phone.attendedTransfer(first, consult);
		s1.emit('transferResult', false);
		phone.blindTransfer(first, '204');
		s1.emit('transferResult', true);
		expect(s2.did).not.toContain('hangup');
	});

	test('a hang-up from the far end before it took the REFER is the far end’s', async () => {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		phone.blindTransfer(id, '203');
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'remote' });
	});

	test('noise suppression is on by default; turned off, the microphone opens again without it for every call (#671)', async () => {
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		expect(phone.snapshot().noise_suppression).toBe(true);
		expect(r.media.opened[0]!.noiseSuppression).toBe(true);
		await phone.setNoiseSuppression(false);
		expect(phone.snapshot().noise_suppression).toBe(false);
		// The old capture still runs: the browser must not hand out its processing (#2580)
		expect(r.media.opened.map((o) => o.again)).toEqual([false, true]);
		expect(r.media.opened[1]!.noiseSuppression).toBe(false);
		expect(s.tracks).toEqual([r.media.opened[1]!.stream.tracks[0]!.clones[0]]);
		expect(r.media.opened[0]!.stream.tracks[0]!.readyState).toBe('ended');
	});

	test('another microphone replaces the track of every call', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		const old = r.media.opened[0]!.stream.tracks[0]!;
		const first = old.clones[0]!;
		await phone.selectMicrophone('mic-2');
		expect(r.media.opened[1]!.deviceId).toBe('mic-2');
		// The call gets its own clone of the new microphone; the old one ends
		expect(r.ua().sessions[0]!.tracks).toEqual([r.media.opened[1]!.stream.tracks[0]!.clones[0]]);
		expect(old.readyState).toBe('ended');
		expect(first.readyState).toBe('ended');
	});

	// Each call sends its own clone of the microphone: the SIP library
	// switches a held call's track off, which must not silence the call the
	// person talks on, nor may a held call carry the microphone.
	test('every call has its own microphone track, also after a change of microphone', async () => {
		await registered();
		await phone.call('202');
		await phone.call('203');
		const [a, b] = r.ua().sessions;
		const mic = r.media.opened[0]!.stream.tracks[0]!;
		expect(r.ua().streams.map((s) => (s as unknown as { tracks: unknown[] }).tracks[0])).toEqual(mic.clones);
		expect(new Set(mic.clones).size).toBe(2);
		await phone.selectMicrophone('mic-2');
		const next = r.media.opened[1]!.stream.tracks[0]!;
		expect(a!.tracks).toHaveLength(1);
		expect(b!.tracks).toHaveLength(1);
		expect(a!.tracks[0]).not.toBe(b!.tracks[0]);
		expect(next.clones).toEqual(expect.arrayContaining([a!.tracks[0], b!.tracks[0]]));
		expect(mic.clones.every((t) => t.readyState === 'ended')).toBe(true);
	});

	test("a call's own microphone track ends with the call", async () => {
		await registered();
		const id = await phone.call('202');
		const own = r.media.opened[0]!.stream.tracks[0]!.clones[0]!;
		phone.hangup(id);
		r.ua().sessions[0]!.emit('ended', { by: 'local', status: 0, cause: 'normal' });
		expect(own.readyState).toBe('ended');
	});

	// No microphone track stays open once the calls are over, whatever a
	// change of microphone met on the way (review of #1898).
	const liveTracks = () =>
		r.media.opened
			.flatMap((o) => o.stream.tracks.flatMap((t) => [t, ...t.clones]))
			.filter((t) => t.readyState === 'live')
			.map((t) => t.label);

	test('a microphone change that fails on one call leaves no microphone open after the calls', async () => {
		await registered();
		await phone.call('202');
		await phone.call('203');
		const [a, b] = r.ua().sessions;
		b!.replaceTrack = async () => {
			throw new Error('InvalidModificationError');
		};
		await expect(phone.selectMicrophone('mic-2')).rejects.toThrow();
		// The pick is taken back, on the call that took it too
		await settle();
		expect(a!.tracks).toEqual([1, 2].map((n) => r.media.opened[n]!.stream.tracks[0]!.clones[0]));
		expect(phone.snapshot().microphone_id).toBe('');
		expect(b!.tracks).toEqual([]);
		for (const s of r.ua().sessions) s.emit('ended', { by: 'remote', status: 0, cause: 'normal' });
		await settle();
		expect(liveTracks()).toEqual([]);
	});

	test('a call that ends during a microphone change leaves no microphone open', async () => {
		await registered();
		await phone.call('202');
		await phone.call('203');
		const [a, b] = r.ua().sessions;
		let release!: () => void;
		b!.replaceTrack = (t: MediaStreamTrack) =>
			new Promise<void>((res) => {
				b!.tracks.push(t);
				release = res;
			});
		const p = phone.selectMicrophone('mic-2');
		await settle();
		b!.emit('ended', { by: 'remote', status: 0, cause: 'normal' });
		release();
		await p;
		// Open: the new microphone and the clone of the call that goes on
		expect(liveTracks()).toEqual(['mic-2', 'mic-2+']);
		expect(a!.tracks).toEqual([r.media.opened[1]!.stream.tracks[0]!.clones[0]]);
		a!.emit('ended', { by: 'remote', status: 0, cause: 'normal' });
		await settle();
		expect(liveTracks()).toEqual([]);
	});

	test('the last call ending while another microphone opens leaves no microphone open', async () => {
		await registered();
		await phone.call('202');
		let open!: () => void;
		const real = r.media.microphone.bind(r.media);
		r.media.microphone = (id: string) => new Promise((res) => (open = () => res(real(id))));
		const p = phone.selectMicrophone('mic-2');
		await settle();
		r.ua().sessions[0]!.emit('ended', { by: 'remote', status: 0, cause: 'normal' });
		await settle();
		open();
		await p;
		expect(r.media.opened.map((o) => o.deviceId)).toEqual(['', 'mic-2']);
		expect(liveTracks()).toEqual([]);
	});

	test('a call the caller gives up while the microphone opens is not answered', async () => {
		await registered();
		let open!: () => void;
		const real = r.media.microphone.bind(r.media);
		r.media.microphone = (id: string) => new Promise((res) => (open = () => res(real(id))));
		const s = r.ua().ring('203', 'Ben');
		const p = phone.answer(s.id);
		await settle();
		s.emit('ended', { by: 'remote', status: 487, cause: 'canceled' });
		await settle();
		open();
		await p;
		await settle();
		expect(phone.snapshot().calls.find((x) => x.id === s.id)?.state).toBe('ended');
		expect(s.did).not.toContain('answer');
		expect(liveTracks()).toEqual([]);
	});

	test('a call answered while muted sends its own track, switched off', async () => {
		await registered();
		phone.setMuted(true);
		const s = r.ua().ring('202', 'Ben');
		await phone.answer(s.id);
		const mic = r.media.opened[0]!.stream.tracks[0]!;
		const sent = (s.answeredWith as { tracks: unknown[] }).tracks[0];
		expect(sent).toBe(mic.clones[0]);
		expect(sent).not.toBe(mic);
		expect(mic.clones[0]!.enabled).toBe(false);
		expect(s.mutes.at(-1)).toBe(true);
	});

	test("a held call's track from a new microphone starts off", async () => {
		await registered();
		const id = await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.hold(id);
		await settle();
		await phone.selectMicrophone('mic-2');
		expect(r.media.opened[1]!.stream.tracks[0]!.clones[0]!.enabled).toBe(false);
	});

	test('a microphone that fails to open keeps the old one, and mute still reaches it', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		const old = r.media.opened[0]!.stream.tracks[0]!;
		r.media.next = 'NotFoundError';
		await expect(phone.selectMicrophone('mic-2')).rejects.toBeInstanceOf(SoftphoneError);
		expect(old.readyState).toBe('live');
		expect(phone.snapshot().microphone_id).toBe('');
		phone.setMuted(true);
		expect(old.enabled).toBe(false);
	});

	test('an unplugged chosen microphone falls back to the default on the next call and Ask again', async () => {
		await registered();
		r.media.plug({ microphones: [{ id: 'mic-usb', label: 'USB' }] });
		await settle();
		await phone.selectMicrophone('mic-usb');
		expect(phone.snapshot().microphone_id).toBe('mic-usb');

		const real = r.media.microphone.bind(r.media);
		r.media.microphone = async (id: string, noise?: boolean, again?: boolean) => {
			if (id === 'mic-usb') throw Object.assign(new Error('gone'), { name: 'OverconstrainedError' });
			return real(id, noise, again);
		};

		const id = await phone.call('202');
		expect(id).toBeTruthy();
		expect(phone.snapshot().microphone_id).toBe('');
		expect(phone.snapshot().microphone).toBe('granted');
		phone.hangup(id);

		// Also recovers through requestMicrophone (Ask again) if chosen mic is gone
		await phone.selectMicrophone('mic-usb');
		expect(await phone.requestMicrophone()).toBe('granted');
		expect(phone.snapshot().microphone_id).toBe('');
	});

	test('unplugging the microphone mid-call reopens the default microphone onto the active call', async () => {
		await registered();
		await phone.selectMicrophone('mic-2');
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		const usbTrack = r.media.opened[0]!.stream.tracks[0]!;

		const real = r.media.microphone.bind(r.media);
		r.media.microphone = async (id: string, noise?: boolean, again?: boolean) => {
			if (id === 'mic-2') throw Object.assign(new Error('gone'), { name: 'OverconstrainedError' });
			return real(id, noise, again);
		};
		r.media.devices = async () => ({
			microphones: [{ id: 'mic-builtin', label: 'Built-in' }],
			speakers: [{ id: 'spk-2', label: 'Headset' }]
		});

		usbTrack.unplug();
		await settle();
		expect(phone.snapshot().microphone_id).toBe('');
		expect(r.media.opened.at(-1)?.deviceId).toBe('');
		expect(s.tracks.at(-1)).toBe(r.media.opened.at(-1)!.stream.tracks[0]!.clones[0]);
	});

	test('another speaker moves every call', async () => {
		await registered();
		await phone.call('202');
		await phone.selectSpeaker('spk-2');
		expect(r.media.outputs[0]!.sinks).toEqual(['spk-2']);
		expect(phone.snapshot().speaker_id).toBe('spk-2');
	});

	test('quality numbers come from the call statistics every two seconds', async () => {
		vi.useFakeTimers();
		let now = Date.parse('2026-12-05T09:00:00.000Z');
		r.deps.now = () => now;
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		const pc = new FakePC();
		s.pc = pc;
		pc.receive(50);
		s.emit('confirmed');
		// The first reading is the base; the quality is that of the two seconds after it.
		for (let i = 0; i < 3; i++) {
			pc.receive(49, 1);
			now += 1000;
			await vi.advanceTimersByTimeAsync(1000);
		}
		expect(phone.snapshot().calls[0]!.quality).toMatchObject({
			rtt_ms: 20,
			packets_lost_percent: 2,
			codec: 'opus',
			level: 'good',
			reason: null
		});
	});
});

describe('recovery after a lost socket', () => {
	test('a call that was up recovers with a re-INVITE once registered again', async () => {
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		r.ua().emit('disconnected', 1006);
		expect(phone.snapshot().calls[0]!.state).toBe('recovering');
		r.ua().up();
		expect(s.did).toContain('renegotiate');
		s.emit('renegotiated', true);
		expect(phone.snapshot().calls[0]!.state).toBe('active');
	});

	test('a call the server ends while it reconnects ends as lost, so the caller says so (#969)', async () => {
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		r.ua().emit('disconnected', 1006);
		r.ua().up();
		s.emit('ended', { by: 'remote', status: 0, cause: 'bye' });
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'network' });
	});

	test('a call that cannot recover ends as lost', async () => {
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		r.ua().emit('disconnected', 1006);
		r.ua().up();
		s.emit('renegotiated', false);
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'network' });
	});

	test('a call whose socket stays away ends after the recovery time', async () => {
		vi.useFakeTimers();
		await registered();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		r.ua().emit('disconnected', 1006);
		await vi.advanceTimersByTimeAsync(30_000);
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'network' });
		expect(s.did).toContain('hangup');
	});

	test('a changed network starts a new socket during a call', async () => {
		await registered();
		await phone.call('202');
		r.network.forEach((fn) => fn());
		expect(r.ua().reconnects).toBe(1);
	});

	test('a changed network without calls leaves a working registration alone', async () => {
		await registered();
		r.network.forEach((fn) => fn());
		expect(r.ua().reconnects).toBe(0);
	});
});

describe('how a call ended', () => {
	test.each([
		[{ by: 'local', status: 0, cause: 'terminated' }, 'local'],
		[{ by: 'remote', status: 0, cause: 'terminated' }, 'remote'],
		[{ by: 'remote', status: 486, cause: 'busy' }, 'busy'],
		[{ by: 'remote', status: 603, cause: 'rejected' }, 'declined'],
		[{ by: 'remote', status: 404, cause: 'not_found' }, 'not_found'],
		[{ by: 'remote', status: 480, cause: 'unavailable' }, 'unavailable'],
		[{ by: 'remote', status: 487, cause: 'canceled' }, 'no_answer'],
		[{ by: 'remote', status: 0, cause: 'answered_elsewhere' }, 'answered_elsewhere'],
		[{ by: 'system', status: 0, cause: 'connection_error' }, 'network'],
		[{ by: 'local', status: 0, cause: 'user_denied_media_access' }, 'microphone'],
		[{ by: 'remote', status: 500, cause: 'sip_failure_code' }, 'failed']
	] as const)('%o is %s', (e, reason) => {
		expect(endReason(e, { transferredOk: false })).toBe(reason);
	});

	test('a call that ends while it recovers was cut off; one hung up here was not', () => {
		const bye = { by: 'remote', status: 0, cause: 'bye' } as const;
		expect(endReason(bye, { transferredOk: false, recovery: 'signalling' })).toBe('network');
		expect(endReason(bye, { transferredOk: false, recovery: 'media' })).toBe('network');
		expect(endReason(bye, { transferredOk: false, recovery: null })).toBe('remote');
		expect(
			endReason(
				{ by: 'local', status: 0, cause: 'terminated' },
				{ transferredOk: false, recovery: 'signalling' }
			)
		).toBe('local');
	});

	test('a transfer wins over how the leg ended', () => {
		expect(endReason({ by: 'remote', status: 0, cause: 'terminated' }, { transferredOk: true })).toBe(
			'transferred'
		);
	});
});

describe('own devices', () => {
	test('names its device from the credentials', async () => {
		r.deps.credentials = async () => ({ ...CREDS, device_name: 'Firefox on Linux', client_kind: 'web' });
		await registered();
		expect(phone.snapshot()).toMatchObject({ device_id: 'web1', device_name: 'Firefox on Linux' });
	});

	test('answers by itself only the call it asked to take', async () => {
		await registered();
		phone.expectTake('c7');
		const other = r.ua().ringWith('c9');
		await settle();
		expect(other.did).not.toContain('answer');
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ringing_in' });
		const taken = r.ua().ringWith('c7');
		await settle();
		expect(taken.did).toContain('answer');
		expect(r.media.tones.filter((t) => t.kind === 'ring')).toHaveLength(1);
		// Once: a second ring with the same mark rings as usual.
		const again = r.ua().ringWith('c7');
		await settle();
		expect(again.did).not.toContain('answer');
	});

	test('a take that waited too long rings as usual', async () => {
		let clock = Date.now();
		r.deps.now = () => clock;
		await registered();
		phone.expectTake('c7', 1000);
		clock += 2000;
		const s = r.ua().ringWith('c7');
		await settle();
		expect(s.did).not.toContain('answer');
		phone.expectTake('c8');
		phone.cancelTake('c8');
		const t = r.ua().ringWith('c8');
		await settle();
		expect(t.did).not.toContain('answer');
	});

	test('a call the engine hangs up here after a move ended as moved', async () => {
		await registered();
		const s = r.ua().ring();
		await phone.answer(s.id);
		s.emit('confirmed');
		phone.markMoving(s.id, true);
		s.emit('ended', { by: 'remote', status: 0, cause: 'bye' });
		expect(phone.snapshot().calls[0]).toMatchObject({ state: 'ended', end: 'moved' });
	});

	test('a move that failed leaves the call as it was', async () => {
		await registered();
		const s = r.ua().ring();
		await phone.answer(s.id);
		s.emit('confirmed');
		phone.markMoving(s.id, true);
		phone.markMoving(s.id, false);
		s.emit('ended', { by: 'remote', status: 0, cause: 'bye' });
		expect(phone.snapshot().calls[0]).toMatchObject({ end: 'remote' });
	});

	test('setRingMuted silences ringtones while keeping incoming calls visible, and recoverConnection reconnects when idle', async () => {
		await registered();
		phone.setRingMuted(true);
		const s = r.ua().ring();
		await settle();
		expect(phone.snapshot().calls[0]).toMatchObject({ id: s.id, state: 'ringing_in' });
		expect(r.media.tones.filter((t) => t.kind === 'ring')).toHaveLength(0);

		// Turning quiet mode off while still ringing starts the ringtone; turning back on stops it
		phone.setRingMuted(false);
		expect(r.media.tones.filter((t) => t.kind === 'ring')).toHaveLength(1);
		expect(r.media.tones[0]?.stopped).toBe(false);
		phone.setRingMuted(true);
		expect(r.media.tones[0]?.stopped).toBe(true);
		phone.hangup(s.id);

		// Idle wake-from-sleep forces socket recovery even with no live calls
		const before = r.ua().reconnects;
		phone.recoverConnection();
		expect(r.ua().reconnects).toBe(before + 1);
		expect(phone.snapshot().registration).toBe('reconnecting');
	});
});

describe('the camera (#396)', () => {
	async function talking() {
		await registered();
		const id = await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('accepted');
		s.emit('confirmed');
		await settle();
		return { id, s };
	}

	test('only a click turns it on; it goes on the call and off again without ending it', async () => {
		const { id, s } = await talking();
		expect(phone.snapshot().calls[0]!.camera).toBe(false);
		expect(r.media.cameras).toHaveLength(0);
		await phone.turnOnCamera(id);
		const cam = r.media.cameras[0]!;
		expect(s.video).toEqual([cam]);
		expect(phone.snapshot().calls[0]!.camera).toBe(true);
		phone.turnOffCamera(id);
		await settle();
		expect(cam.readyState).toBe('ended');
		expect(s.video).toEqual([cam, null]);
		expect(phone.snapshot().calls[0]).toMatchObject({ camera: false, state: 'active' });
	});

	test('hold, the far side holding and a move turn it off; resuming does not turn it on', async () => {
		const { id, s } = await talking();
		await phone.turnOnCamera(id);
		phone.hold(id);
		expect(r.media.cameras[0]!.readyState).toBe('ended');
		phone.resume(id);
		expect(phone.snapshot().calls[0]!.camera).toBe(false);
		await phone.turnOnCamera(id);
		s.emit('remoteHold', true);
		expect(r.media.cameras[1]!.readyState).toBe('ended');
		s.emit('remoteHold', false);
		await phone.turnOnCamera(id);
		phone.markMoving(id, true);
		expect(r.media.cameras[2]!.readyState).toBe('ended');
		expect(phone.snapshot().calls[0]!.camera).toBe(false);
	});

	test('a blocked camera, and a call without a video line, say why and leave the call as it was', async () => {
		const { id, s } = await talking();
		r.media.nextCamera = 'NotAllowedError';
		await expect(phone.turnOnCamera(id)).rejects.toMatchObject({ code: 'camera_denied' });
		r.media.nextCamera = 'ok';
		s.videoLine = false;
		await expect(phone.turnOnCamera(id)).rejects.toMatchObject({ code: 'camera_unavailable' });
		expect(r.media.cameras[0]!.readyState).toBe('ended');
		expect(phone.snapshot().calls[0]).toMatchObject({ camera: false, state: 'active' });
	});

	test("the far side's pictures show while they come and the audio stays on the speaker", async () => {
		const { id, s } = await talking();
		const far = { far: true } as unknown as MediaStream;
		s.emit('video', far);
		expect(phone.snapshot().calls[0]!.far_video).toBe(true);
		expect(phone.videoOf(id).far).toBe(far);
		expect(r.media.outputs[0]!.played).toEqual([]);
		s.emit('video', null);
		expect(phone.snapshot().calls[0]!.far_video).toBe(false);
	});
});

describe('only the current call is heard', () => {
	/** A call that is up, and a second one that rings out with the far end's own sound */
	async function besideOneThatRings(early = true) {
		await registered();
		const first = await phone.call('202');
		const a = r.ua().sessions[0]!;
		a.emit('progress', false);
		a.emit('confirmed');
		const second = await phone.call('203');
		const b = r.ua().sessions[1]!;
		b.emit('track', {} as MediaStream);
		b.emit('progress', early);
		const mic = () => r.media.opened[0]!.stream.tracks[0]!.clones;
		return { first, second, a, b, mic };
	}

	test("a second call's announcement stops, and it hears nothing, once the person is back in the first", async () => {
		const { first, second, b, mic } = await besideOneThatRings();
		const [one, two] = r.media.outputs as [FakeOutput, FakeOutput];
		expect([two.muted, mic()[1]!.enabled]).toEqual([false, true]);
		phone.switchTo(first);
		expect([one.muted, two.muted]).toEqual([false, true]);
		expect([mic()[0]!.enabled, mic()[1]!.enabled]).toEqual([true, false]);
		// Muted and on again: only the call the person is in gets the microphone
		phone.setMuted(true);
		mic()[1]!.enabled = true;
		phone.setMuted(false);
		expect(mic()[1]!.enabled).toBe(false);
		// Answered meanwhile it waits on hold, still without a sound
		b.emit('confirmed');
		expect(phone.snapshot()).toMatchObject({ current: first });
		expect([one.muted, two.muted, mic()[1]!.enabled]).toEqual([false, true, false]);
		phone.switchTo(second);
		expect([one.muted, two.muted]).toEqual([true, false]);
	});

	test('it is heard again when the first call ends, and rings here when the far end sends no sound', async () => {
		const { first, a, mic } = await besideOneThatRings();
		phone.switchTo(first);
		a.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect([r.media.outputs[1]!.muted, mic()[1]!.enabled]).toEqual([false, true]);
		expect(r.media.playing('ringback')).toBe(0);

		r = rig();
		const silent = await besideOneThatRings(false);
		expect(r.media.playing('ringback')).toBe(1);
		phone.switchTo(silent.first);
		expect(r.media.playing('ringback')).toBe(0);
		silent.a.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(r.media.playing('ringback')).toBe(1);
	});

	test('a call that answers while the person already dials another one waits on hold', async () => {
		await registered();
		await phone.call('202');
		const second = await phone.call('112');
		const [a, b] = r.ua().sessions as [FakeSession, FakeSession];
		b.emit('progress', true);
		a.emit('confirmed');
		expect(phone.snapshot().current).toBe(second);
		expect(a.did).toEqual(['hold']);
		expect(r.media.outputs.map((o) => o.muted)).toEqual([true, false]);
		expect(r.media.opened[0]!.stream.tracks[0]!.clones[1]!.enabled).toBe(true);
	});
});

describe('another call beside an emergency call', () => {
	let asked: { emergency: string; other: string | null; number: boolean }[];
	let answer: (a: BesideAnswer) => void;
	const mic = (i: number) => r.media.opened[0]!.stream.tracks[0]!.clones[i]!;
	/** A clone of the microphone as it was opened last: it closes with the last call */
	const reopened = (i: number) => r.media.opened.at(-1)!.stream.tracks[0]!.clones[i]!;

	async function inEmergencyCall(up = true) {
		await registered();
		asked = [];
		phone.askBeside = (emergency, other, number) => {
			asked.push({ emergency, other, number });
			return new Promise((done) => (answer = done));
		};
		const id = await phone.call('112');
		const s = r.ua().sessions.at(-1)!;
		s.emit('progress', true);
		if (up) s.emit('confirmed');
		return { id, s };
	}
	/** What stays true of the emergency call whatever the person does with others */
	const heard = (s: FakeSession, i = 0) => {
		expect(s.did).not.toContain('hold');
		expect([r.media.outputs[i]!.muted, mic(i).enabled]).toEqual([false, true]);
	};

	test('dialling asks first; staying dials nothing, and after the yes both calls have microphone and sound', async () => {
		const { id, s } = await inEmergencyCall();
		const stays = phone.call('202');
		await settle();
		expect(asked).toEqual([{ emergency: id, other: null, number: false }]);
		answer('stay');
		await expect(stays).rejects.toThrow(StayedInCall);
		expect(r.ua().sessions).toHaveLength(1);
		const goes = phone.call('202');
		await settle();
		answer('take');
		const other = await goes;
		const b = r.ua().sessions[1]!;
		heard(s);
		b.emit('confirmed');
		// The emergency call keeps the first place, with its Mute and Hang up
		expect(phone.snapshot()).toMatchObject({ current: id, calls: [{ id }, { id: other }] });
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['active', 'active']);
		expect(b.did).not.toContain('hold');
		expect([r.media.outputs[1]!.muted, mic(1).enabled]).toEqual([false, true]);
		heard(s);
	});

	test('answering asks first, the other call rings on until then, and the emergency call is never held', async () => {
		const { id, s } = await inEmergencyCall();
		const b = r.ua().ring('203');
		const answering = phone.answer(b.id);
		await settle();
		expect(asked).toEqual([{ emergency: id, other: b.id, number: false }]);
		answer('stay');
		await answering;
		expect(b.did).toEqual([]);
		expect(phone.snapshot()).toMatchObject({
			current: id,
			calls: [{ state: 'active' }, { state: 'ringing_in' }]
		});
		const again = phone.answer(b.id);
		await settle();
		answer('take');
		await again;
		b.emit('confirmed');
		expect(b.did).toEqual(['answer']);
		expect([phone.snapshot().current, r.media.outputs[1]!.muted, mic(1).enabled]).toEqual([id, false, true]);
		heard(s);
	});

	test('when the emergency call is over first, an answered call is answered', async () => {
		const { s } = await inEmergencyCall();
		const b = r.ua().ring('203');
		const answering = phone.answer(b.id);
		await settle();
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		answer('over');
		await answering;
		expect(b.did).toEqual(['answer']);
	});

	test.each([
		['a number', 59_000, true],
		['a number', 60_000, false],
		['Resume', 59_000, true],
		['Resume', 60_000, false],
		['an emergency number', 300_000, true]
	])('and %s pressed %i ms before goes on: %s', async (what, after, goes) => {
		await registered();
		await phone.call('202');
		const held = r.ua().sessions.at(-1)!;
		held.emit('confirmed');
		const first = phone.snapshot().current!;
		asked = [];
		phone.askBeside = (emergency, other, number) => {
			asked.push({ emergency, other, number });
			return new Promise((done) => (answer = done));
		};
		const id = await phone.call('112');
		r.ua().sessions.at(-1)!.emit('confirmed');
		const before = r.ua().sessions.length;
		const dialling = what === 'Resume' ? null : phone.call(what === 'a number' ? '203' : '110');
		const done = dialling?.then(
			() => true,
			(e: unknown) => !(e instanceof StayedInCall)
		);
		if (!dialling) phone.switchTo(first);
		await settle();
		expect(asked).toHaveLength(1);
		const later = r.deps.now!() + after;
		r.deps.now = () => later;
		phone.hangup(id);
		answer('over');
		await settle();
		if (what === 'Resume') expect(held.did.at(-1)).toBe(goes ? 'unhold' : 'hold');
		else {
			expect(await done).toBe(goes);
			expect(r.ua().sessions.length > before).toBe(goes);
		}
	});

	test('in the desktop app it asks for an emergency call on another phone system before each turn', async () => {
		await registered();
		let may = false;
		const turns: (string | null)[] = [];
		const emergencyDialled = vi.fn();
		phone.elsewhere = {
			ask: async (other) => {
				turns.push(other);
				return may;
			},
			emergencyDialled
		};
		await expect(phone.call('202')).rejects.toThrow(StayedInCall);
		const b = r.ua().ring('203');
		await phone.answer(b.id);
		expect(b.did).toEqual([]);
		expect(turns).toEqual([null, b.id]);

		may = true;
		await phone.answer(b.id);
		b.emit('confirmed');
		expect(b.did).toEqual(['answer']);
		phone.hold(b.id);
		may = false;
		phone.resume(b.id);
		await settle();
		expect(b.did.at(-1)).toBe('hold');
		may = true;
		phone.resume(b.id);
		await settle();
		expect(b.did.at(-1)).toBe('unhold');

		// An emergency number waits for nobody, also when the app never answers
		turns.length = 0;
		phone.elsewhere.ask = (other) => {
			turns.push(other);
			return new Promise(() => undefined);
		};
		expect(emergencyDialled).not.toHaveBeenCalled();
		await phone.call('112');
		expect(turns).toEqual([]);
		expect(emergencyDialled).toHaveBeenCalledOnce();
		phone.elsewhere.ask = async () => may;

		// Said yes beside this page's own once: only the app is asked again
		asked = [];
		phone.askBeside = async (emergency, other, number) => {
			asked.push({ emergency, other, number });
			return 'take';
		};
		phone.resume(b.id);
		await settle();
		phone.hold(b.id);
		phone.resume(b.id);
		await settle();
		expect(asked).toHaveLength(1);
		expect(b.did.at(-1)).toBe('unhold');
	});

	test('a caller who gave up while the question was open is not answered', async () => {
		await inEmergencyCall();
		const b = r.ua().ring('203');
		const answering = phone.answer(b.id);
		await settle();
		b.emit('ended', { by: 'remote', status: 0, cause: 'canceled' });
		answer('take');
		await answering;
		expect(b.did).toEqual([]);
	});

	test('the other call goes on hold and comes back by itself, and after one yes nobody is asked again', async () => {
		const { id, s } = await inEmergencyCall();
		const dialling = phone.call('202');
		await settle();
		answer('take');
		const other = await dialling;
		const b = r.ua().sessions[1]!;
		// It is heard while it rings: the person asked for both
		b.emit('progress', true);
		expect([r.media.outputs[1]!.muted, mic(1).enabled]).toEqual([false, true]);
		b.emit('confirmed');
		phone.hold(other);
		expect(b.did).toEqual(['hold']);
		expect(r.media.outputs[1]!.muted).toBe(true);
		phone.resume(other);
		expect([b.did, phone.snapshot().current]).toEqual([['hold', 'unhold'], id]);
		phone.hold(other);
		phone.switchTo(other);
		expect(b.did).toHaveLength(4);
		// Its own Hold and back leaves the other one up, and nobody is asked
		phone.hold(id);
		phone.resume(id);
		expect(b.did).toHaveLength(4);
		expect(s.did).toEqual(['hold', 'unhold']);
		expect(asked).toHaveLength(1);
		// Over, the other call takes the first place
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().current).toBe(other);
		expect([r.media.outputs[1]!.muted, mic(1).enabled]).toEqual([false, true]);
		// The yes was for that emergency call, not for the next one
		const next = await phone.call('112');
		r.ua().sessions[2]!.emit('confirmed');
		phone.resume(other);
		await settle();
		expect(asked.slice(1)).toEqual([{ emergency: next, other, number: false }]);
		answer('stay');
		await settle();
		expect(phone.snapshot().calls[1]!.state).toBe('held');
	});

	test('a third call holds the one beside, never the emergency call', async () => {
		const { id, s } = await inEmergencyCall();
		phone.askBeside = async () => 'take';
		await phone.call('202');
		const b = r.ua().sessions[1]!;
		b.emit('confirmed');
		await phone.call('203');
		r.ua().sessions[2]!.emit('confirmed');
		expect(b.did).toEqual(['hold']);
		expect(phone.snapshot()).toMatchObject({ current: id });
		expect(r.media.outputs.map((o) => o.muted)).toEqual([false, true, false]);
		heard(s);
	});

	test('its own Hold is one click, and on hold it asks nothing', async () => {
		const { id, s } = await inEmergencyCall();
		phone.hold(id);
		expect(s.did).toEqual(['hold']);
		await phone.call('202');
		expect(asked).toEqual([]);
	});

	test('nobody there to ask, the person stays', async () => {
		await inEmergencyCall();
		phone.askBeside = null;
		await expect(phone.call('202')).rejects.toThrow(StayedInCall);
	});

	test('while it still rings the question comes too, but not for another emergency number, and neither is held', async () => {
		const { s } = await inEmergencyCall(false);
		const other = phone.call('202');
		await settle();
		expect(asked).toHaveLength(1);
		answer('stay');
		await expect(other).rejects.toThrow(StayedInCall);
		await phone.call('110');
		expect(asked).toHaveLength(1);
		const b = r.ua().sessions[1]!;
		heard(s);
		b.emit('confirmed');
		s.emit('confirmed');
		heard(s);
		heard(b, 1);
		// Answered, it asks for an emergency number too, and says that it is one
		const third = phone.call('110');
		await settle();
		expect(asked.at(-1)).toMatchObject({ other: null, number: true });
		answer('stay');
		await expect(third).rejects.toThrow(StayedInCall);
	});

	test('a mute of another call never mutes the emergency call, and its own mute is its own', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		// Muted in the call before, heard by the emergency service
		const id = await phone.call('112');
		const s = r.ua().sessions[1]!;
		s.emit('confirmed');
		expect([mic(1).enabled, s.mutes.at(-1), phone.snapshot().muted]).toEqual([true, false, false]);
		phone.setMuted(true);
		expect([s.mutes.at(-1), phone.snapshot().muted]).toEqual([true, true]);
		phone.setMuted(false);
		// Taken beside it, the first call comes back as it was: muted, and shown so
		const first = phone.snapshot().calls[0]!.id;
		phone.askBeside = async () => 'take';
		phone.resume(first);
		await settle();
		const muted = () => phone.snapshot().calls.map((c) => c.muted);
		expect([mic(0).enabled, mic(1).enabled, muted()]).toEqual([false, true, [true, false]]);
		phone.setMuted(false, first);
		expect([mic(0).enabled, muted()]).toEqual([true, [false, false]]);
		// Mute is the emergency call's now, and leaves the other one alone
		phone.setMuted(true);
		expect([mic(0).enabled, r.ua().sessions[0]!.mutes.at(-1), s.mutes.at(-1)]).toEqual([true, false, true]);
		expect(muted()).toEqual([false, true]);
		phone.setMuted(false);
		// And the other call's leaves the emergency call alone
		phone.setMuted(true, first);
		expect([mic(1).enabled, r.ua().sessions[0]!.mutes.at(-1), s.mutes.at(-1)]).toEqual([true, true, false]);
		expect(muted()).toEqual([true, false]);
		phone.setMuted(false, first);
		// With the emergency call on its own hold, the mute is the other call's, and never the emergency call's
		phone.hold(id);
		phone.hold(first);
		phone.switchTo(first);
		phone.setMuted(true);
		expect([r.ua().sessions[0]!.mutes.at(-1), s.mutes.at(-1)]).toEqual([true, false]);
	});

	test('a new call beside it hears the person, though they had muted themselves in another one', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		phone.askBeside = async () => 'take';
		const b = r.ua().ring('203');
		await phone.call('112');
		r.ua().sessions.at(-1)!.emit('confirmed');
		await phone.answer(b.id);
		expect(phone.snapshot().calls.map((c) => c.muted)).toEqual([true, false, false]);
		expect(b.mutes.at(-1)).toBe(false);
	});

	test.each([
		['dialled', () => phone.call('203')],
		['answered', () => phone.answer(phone.snapshot().calls.at(-1)!.id)]
	])('a call %s beside it sends the microphone exactly when it shows no mute', async (how, take) => {
		await registered();
		const first = await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		phone.askBeside = async () => 'take';
		await phone.call('112');
		r.ua().sessions[1]!.emit('confirmed');
		if (how === 'answered') r.ua().ring('203');
		await take();
		const s = r.ua().sessions.at(-1) ?? r.ua().sessions[2]!;
		const state = () => {
			const c = phone.snapshot().calls.at(-1)!;
			return [c.muted, mic(2).enabled];
		};
		expect(state()).toEqual([false, true]);
		s.emit('confirmed');
		expect(state()).toEqual([false, true]);
		expect(phone.snapshot().calls.find((c) => c.id === first)!.muted).toBe(true);
	});

	test('a call answered after it is muted as the others are', async () => {
		await registered();
		await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		phone.askBeside = async () => 'take';
		await phone.call('112');
		const s = r.ua().sessions[1]!;
		s.emit('confirmed');
		const b = r.ua().ring('203');
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		await phone.answer(b.id);
		expect([phone.snapshot().calls.at(-1)!.muted, mic(2).enabled]).toEqual([true, false]);
	});

	test('one that rang meanwhile is not muted any more when the person ended their mute', async () => {
		await registered();
		const first = await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		await phone.call('112');
		const s = r.ua().sessions[1]!;
		s.emit('confirmed');
		const b = r.ua().ring('203');
		phone.setMuted(false, first);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		await phone.answer(b.id);
		expect([phone.snapshot().calls.at(-1)!.muted, mic(2).enabled]).toEqual([false, true]);
	});

	test('its own mute goes with it: the next call is not muted', async () => {
		const { s } = await inEmergencyCall();
		phone.setMuted(true);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		await phone.call('202');
		expect([phone.snapshot().muted, reopened(0).enabled]).toEqual([false, true]);
	});

	test('one that only the server knows keeps the mute when the person is in it, and loses it when they are not', async () => {
		await registered();
		const known = await phone.call('9112');
		r.ua().sessions[0]!.emit('confirmed');
		phone.setMuted(true);
		phone.setEmergency(known);
		expect([phone.snapshot().calls[0]!.muted, mic(0).enabled]).toEqual([true, false]);
		phone.hangup(known);
		const aside = await phone.call('9112');
		r.ua().sessions[1]!.emit('confirmed');
		await phone.call('202');
		expect(phone.snapshot().calls.find((c) => c.id === aside)!.muted).toBe(true);
		phone.setEmergency(aside);
		expect([phone.snapshot().calls.find((c) => c.id === aside)!.muted, reopened(0).enabled]).toEqual([
			false,
			true
		]);
	});

	test('after it the first place goes to the call the person talks in, not to one on hold', async () => {
		await registered();
		const held = await phone.call('202');
		r.ua().sessions[0]!.emit('confirmed');
		phone.askBeside = async () => 'take';
		await phone.call('112');
		const s = r.ua().sessions[1]!;
		s.emit('confirmed');
		const other = await phone.call('203');
		r.ua().sessions[2]!.emit('confirmed');
		expect(phone.snapshot().calls.map((c) => c.state)).toEqual(['held', 'active', 'active']);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(phone.snapshot().current).toBe(other);
		expect(other).not.toBe(held);
	});

	test('turning to the call that is beside it already changes nothing and asks nothing', async () => {
		const { id, s } = await inEmergencyCall();
		phone.askBeside = async () => 'take';
		const other = await phone.call('202');
		const b = r.ua().sessions[1]!;
		b.emit('confirmed');
		const again = vi.fn(async () => true);
		phone.elsewhere = { ask: again, emergencyDialled: () => undefined };
		phone.switchTo(other);
		await settle();
		expect(again).not.toHaveBeenCalled();
		expect([b.did, s.did, phone.snapshot().current]).toEqual([[], [], id]);
	});

	test('once it is over, only the call in the first place is heard again', async () => {
		const { s } = await inEmergencyCall();
		phone.askBeside = async () => 'take';
		await phone.call('202');
		r.ua().sessions[1]!.emit('progress', true);
		await phone.call('203');
		r.ua().sessions[2]!.emit('confirmed');
		// Both were taken beside it, and one that still rings out can't go on hold
		expect(r.media.outputs.map((o) => o.muted)).toEqual([false, false, false]);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(r.media.outputs.slice(1).map((o) => o.muted)).toEqual([true, false]);
		expect([mic(1).enabled, mic(2).enabled]).toEqual([false, true]);
	});

	test('a call that rings beside it gives one quiet sign, and rings once the emergency call is over', async () => {
		vi.useFakeTimers();
		const { s } = await inEmergencyCall();
		r.ua().ring('203');
		expect([r.media.playing('ring'), r.media.playing('waiting')]).toEqual([0, 1]);
		await vi.advanceTimersByTimeAsync(5000);
		expect([r.media.playing('ring'), r.media.playing('waiting')]).toEqual([0, 0]);
		expect(r.media.tones.filter((t) => t.kind === 'waiting')).toHaveLength(1);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(r.media.playing('ring')).toBe(1);
	});

	test('one that only the server knows as an emergency call counts from then on, and comes off the hold it was put on', async () => {
		await registered();
		const id = await phone.call('9112');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		await phone.call('202');
		expect(s.did).toEqual(['hold']);
		phone.setEmergency(id);
		expect(s.did).toEqual(['hold', 'unhold']);
		heard({ did: [] } as unknown as FakeSession);
		// It takes the first place, and the call the person was in goes on beside it
		const b = r.ua().sessions[1]!;
		b.emit('confirmed');
		expect([phone.snapshot().current, b.did, r.media.outputs[1]!.muted]).toEqual([id, [], false]);
		await expect(phone.call('203')).rejects.toThrow(StayedInCall);
		// The person's own Hold stays
		phone.askBeside = async () => 'take';
		const own = await phone.call('9110');
		const t = r.ua().sessions[2]!;
		t.emit('confirmed');
		phone.hold(own);
		phone.setEmergency(own);
		expect(t.did).toEqual(['hold']);
	});

	test('the person’s own Hold stays after one that was put aside could not be held', async () => {
		vi.useFakeTimers();
		await registered();
		const id = await phone.call('9112');
		const s = r.ua().sessions[0]!;
		s.emit('confirmed');
		r.ua().ring('203');
		r.ua().emit('disconnected', 4012);
		await phone.answer(phone.snapshot().calls[1]!.id);
		await vi.advanceTimersByTimeAsync(30_000);
		expect(phone.snapshot().calls[0]!.state).toBe('active');
		r.ua().up();
		phone.hold(id);
		phone.setEmergency(id);
		expect(s.did).toEqual(['hold']);
	});
});
