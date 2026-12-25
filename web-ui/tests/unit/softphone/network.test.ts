// @vitest-environment node
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { Softphone } from '#lib/softphone/softphone.ts';
import type { CallSnapshot, QualitySummary } from '#lib/softphone/types.ts';
import { FakePC, rig, type FakeSession, type Rig } from './fakes.ts';

/**
 * How a call survives the network: the socket that breaks and comes back,
 * a transport that stalls (ICE disconnected/failed, or no STUN consent
 * responses and no bytes received at all for the limit), healthy silence
 * left alone, the TURN relay as the last way out, giving up after the
 * limit, and the summary a call sends when it ends. Fake timers drive the
 * clock; a FakePC plays the call's statistics.
 */

let r: Rig;
let phone: Softphone;
let logs: { event: string; detail: Record<string, unknown> }[];
let reports: { call: CallSnapshot; summary: QualitySummary; device: string }[];
let relay: boolean;

async function settle() {
	for (let i = 0; i < 20; i++) await Promise.resolve();
}

beforeEach(() => {
	vi.useFakeTimers();
	vi.setSystemTime(Date.parse('2026-12-05T09:00:00.000Z'));
	r = rig();
	logs = [];
	reports = [];
	relay = false;
	r.deps.now = () => Date.now();
	r.deps.log = (event, detail) => logs.push({ event, detail });
	r.deps.reportQuality = (call, summary, device) => reports.push({ call, summary, device });
	r.deps.relayAvailable = () => relay;
});

afterEach(() => {
	phone?.stop();
	vi.useRealTimers();
});

/** A registered softphone with an answered call whose audio flows. */
async function inCall(): Promise<{ s: FakeSession; pc: FakePC }> {
	phone = new Softphone(r.deps);
	phone.start();
	await settle();
	r.ua().up();
	await phone.call('202');
	const s = r.ua().sessions[0]!;
	const pc = new FakePC();
	s.pc = pc;
	pc.receive(50);
	s.emit('confirmed');
	await flowing(pc, 2);
	return { s, pc };
}

/** Lets n seconds pass with audio arriving. */
async function flowing(pc: FakePC, seconds: number) {
	for (let i = 0; i < seconds; i++) {
		pc.receive(50);
		await vi.advanceTimersByTimeAsync(1000);
	}
}

const call = () => phone.snapshot().calls[0]!;

describe('the page goes away during a call (#651)', () => {
	test('sends the summary as far as the call got, as a request that outlives the page, and none again at the end', async () => {
		let hide: (() => void) | null = null;
		r.deps.onPageHide = (fn) => {
			hide = fn;
			return () => (hide = null);
		};
		const { s, pc } = await inCall();
		const sent: boolean[] = [];
		r.deps.reportQuality = (call, summary, device, leaving) => {
			reports.push({ call, summary, device });
			sent.push(leaving);
		};
		await flowing(pc, 10);
		hide!();
		expect(sent).toEqual([true]);
		expect(reports[0]!.summary.duration_ms).toBeGreaterThanOrEqual(10_000);
		expect(reports[0]!.call.state).not.toBe('ended');
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		expect(sent).toEqual([true]);
	});

	test('tells the server that the page leaves only while a call is up (#1834)', async () => {
		let hide: (() => void) | null = null;
		r.deps.onPageHide = (fn) => {
			hide = fn;
			return () => (hide = null);
		};
		const { s } = await inCall();
		hide!();
		expect(r.ua().leaves).toBe(1);
		s.emit('ended', { by: 'remote', status: 0, cause: 'terminated' });
		hide!();
		expect(r.ua().leaves).toBe(1);
	});
});

describe('a socket that breaks during a call', () => {
	test('says since when it reconnects, keeps the call and recovers it over the new socket', async () => {
		const { s, pc } = await inCall();
		const lost = Date.now();
		r.ua().emit('disconnected', 1006);
		expect(phone.snapshot()).toMatchObject({
			registration: 'reconnecting',
			reconnecting_since: lost,
			error: 'network'
		});
		expect(call()).toMatchObject({ state: 'recovering', recovering_since: lost });
		// The audio keeps flowing; the softphone tries to connect every two seconds
		await flowing(pc, 10);
		expect(r.ua().connectNows).toBe(5);
		expect(call().state).toBe('recovering');
		r.ua().up();
		expect(s.did).toContain('renegotiate');
		s.emit('renegotiated', true);
		expect(call()).toMatchObject({ state: 'active', recovering_since: null });
		expect(phone.snapshot()).toMatchObject({ registration: 'registered', reconnecting_since: null });
		await flowing(pc, 10);
		expect(r.ua().connectNows).toBe(5);
	});

	test('gives up after the limit: the call ends as network', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 1006);
		await vi.advanceTimersByTimeAsync(29_000);
		expect(call().state).toBe('recovering');
		await vi.advanceTimersByTimeAsync(1000);
		expect(call()).toMatchObject({ state: 'ended', end: 'network', recovering_since: null });
		expect(s.did).toContain('hangup');
		expect(logs.map((l) => l.event)).toContain('call_lost');
		// The registration goes on trying: the phone must come back by itself
		expect(phone.snapshot().registration).toBe('reconnecting');
	});

	test('a re-INVITE that cannot go out yet is tried again a second later', async () => {
		const { s, pc } = await inCall();
		r.ua().emit('disconnected', 1006);
		s.canRenegotiate = false;
		r.ua().up();
		expect(s.did).not.toContain('renegotiate');
		s.canRenegotiate = true;
		await flowing(pc, 1);
		expect(s.did).toContain('renegotiate');
	});

	test('a failed re-INVITE ends the call as network', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 1006);
		r.ua().up();
		s.emit('renegotiated', false);
		expect(call()).toMatchObject({ state: 'ended', end: 'network' });
	});
});

describe('transport stalls and healthy silence', () => {
	test('a call whose far side is muted for 30 seconds with a healthy transport starts no recovery', async () => {
		const { s, pc } = await inCall();
		const reconnects = r.ua().reconnects;
		// No inbound audio packets for 30 s, only RFC 7675 STUN consent responses every 5 s.
		for (let sec = 1; sec <= 30; sec++) {
			if (sec % 5 === 0) pc.consent(1);
			await vi.advanceTimersByTimeAsync(1000);
		}
		expect(call().state).toBe('active');
		expect(phone.snapshot().registration).toBe('registered');
		expect(r.ua().reconnects).toBe(reconnects);
		expect(s.did).not.toContain('renegotiate');
		expect(logs.map((l) => l.event)).not.toContain('call_stalled');
	});

	test('RTCP bytes on the selected pair without audio packets also keep the call out of recovery', async () => {
		const { s, pc } = await inCall();
		for (let sec = 1; sec <= 30; sec++) {
			if (sec % 5 === 0) pc.receiveTransport(60);
			await vi.advanceTimersByTimeAsync(1000);
		}
		expect(call().state).toBe('active');
		expect(s.did).not.toContain('renegotiate');
		expect(logs.map((l) => l.event)).not.toContain('call_stalled');
	});

	test('a transport without STUN consent responses or received bytes for the limit logs the connection, renews the socket and restarts ICE', async () => {
		const { s, pc } = await inCall();
		const reconnects = r.ua().reconnects;
		await vi.advanceTimersByTimeAsync(9000);
		expect(call().state).toBe('active');
		await vi.advanceTimersByTimeAsync(1000);
		expect(call().state).toBe('recovering');
		expect(phone.snapshot().registration).toBe('reconnecting');
		expect(r.ua().reconnects).toBe(reconnects + 1);
		const stalled = logs.find((l) => l.event === 'call_stalled')!;
		expect(stalled.detail).toMatchObject({
			why: 'transport_stalled',
			round: 1,
			ice: 'connected',
			packets_received: 150
		});
		expect(stalled.detail.pairs).toHaveLength(1);
		r.ua().up();
		expect(s.did).toContain('renegotiate');
		s.emit('renegotiated', true);
		// Still waiting for the transport to show life after the re-INVITE
		expect(call().state).toBe('recovering');
		await flowing(pc, 1);
		expect(call()).toMatchObject({ state: 'active', recovering_since: null });
	});

	test('ICE that disconnected starts the recovery at once', async () => {
		const { s, pc } = await inCall();
		pc.iceConnectionState = 'disconnected';
		s.emit('connectionState', { ice: 'disconnected', connection: 'disconnected' });
		await settle();
		expect(call().state).toBe('recovering');
		expect(logs.find((l) => l.event === 'call_stalled')!.detail).toMatchObject({ why: 'ice_disconnected' });
		r.ua().up();
		s.emit('renegotiated', true);
		expect(call().state).toBe('recovering');
		pc.iceConnectionState = 'connected';
		pc.consent(1);
		await vi.advanceTimersByTimeAsync(1000);
		expect(call()).toMatchObject({ state: 'active', recovering_since: null });
	});

	test('ICE that failed starts the recovery at once', async () => {
		const { s, pc } = await inCall();
		pc.iceConnectionState = 'failed';
		s.emit('connectionState', { ice: 'failed', connection: 'failed' });
		await settle();
		expect(call().state).toBe('recovering');
		expect(logs.find((l) => l.event === 'call_stalled')!.detail).toMatchObject({ why: 'ice_failed' });
	});

	test('silence right after answer with a dead transport recovers and logs what was seen', async () => {
		phone = new Softphone(r.deps);
		phone.start();
		await settle();
		r.ua().up();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		const pc = new FakePC();
		// Initial ICE check responded once during setup, then nothing ever arrives (#266).
		pc.pair.responsesReceived = 1;
		pc.pair.bytesReceived = 0;
		s.pc = pc;
		s.emit('confirmed');
		await vi.advanceTimersByTimeAsync(9000);
		expect(call().state).toBe('active');
		await vi.advanceTimersByTimeAsync(1000);
		expect(call().state).toBe('recovering');
		expect(logs.find((l) => l.event === 'call_stalled')!.detail).toMatchObject({
			why: 'transport_stalled',
			packets_received: 0
		});
		expect(logs.find((l) => l.event === 'call_stalled')!.detail.pairs).toHaveLength(1);
	});

	test('after a second round without transport activity the call tries the TURN relay only', async () => {
		relay = true;
		const { s } = await inCall();
		await vi.advanceTimersByTimeAsync(10_000);
		r.ua().up();
		s.emit('renegotiated', true);
		expect(s.relayOnly).toBe(false);
		await vi.advanceTimersByTimeAsync(10_000);
		expect(s.relayOnly).toBe(true);
		expect(logs.map((l) => l.event)).toContain('call_relay_only');
	});

	test('without a relay the call stays on direct candidates', async () => {
		const { s } = await inCall();
		await vi.advanceTimersByTimeAsync(10_000);
		r.ua().up();
		s.emit('renegotiated', true);
		await vi.advanceTimersByTimeAsync(10_000);
		expect(s.relayOnly).toBe(false);
		expect(call().state).toBe('recovering');
	});

	test('a call on hold here sends no audio back and is left alone', async () => {
		await inCall();
		phone.hold(call().id);
		await vi.advanceTimersByTimeAsync(20_000);
		expect(call().state).toBe('held');
		expect(logs.map((l) => l.event)).not.toContain('call_stalled');
	});

	test('while another call rings the socket stays and the re-INVITE goes on it', async () => {
		const { s } = await inCall();
		r.ua().ring('203');
		const reconnects = r.ua().reconnects;
		await vi.advanceTimersByTimeAsync(10_000);
		expect(call().state).toBe('recovering');
		expect(r.ua().reconnects).toBe(reconnects);
		expect(phone.snapshot().registration).toBe('registered');
		expect(s.did).toContain('renegotiate');
	});
});

describe('a changed network', () => {
	test('during a call renews the socket at once and restarts ICE over it', async () => {
		const { s } = await inCall();
		r.network.forEach((fn) => fn());
		expect(r.ua().reconnects).toBe(1);
		expect(call().state).toBe('recovering');
		r.ua().up();
		expect(s.did).toContain('renegotiate');
	});
});

describe('the summary of a call', () => {
	test('goes out when an answered call ends, with the device', async () => {
		const { s, pc } = await inCall();
		await flowing(pc, 6);
		s.emit('ended', { by: 'remote', status: 0, cause: 'bye' });
		expect(reports).toHaveLength(1);
		expect(reports[0]).toMatchObject({ device: 'web1', call: { state: 'ended', end: 'remote' } });
		expect(reports[0]!.summary).toMatchObject({ duration_ms: 8000, level: 'good', recoveries: 0 });
		expect(reports[0]!.summary.samples).toBeGreaterThanOrEqual(3);
	});

	test('counts recoveries and the silence of a stall', async () => {
		const { s, pc } = await inCall();
		await vi.advanceTimersByTimeAsync(10_000);
		r.ua().up();
		s.emit('renegotiated', true);
		await flowing(pc, 4);
		s.emit('ended', { by: 'local', status: 0, cause: 'terminated' });
		const sum = reports[0]!.summary;
		expect(sum.recoveries).toBe(1);
		expect(sum.worst.reason).toBe('no_audio');
		expect(sum.levels_percent.poor).toBeGreaterThan(0);
	});

	test('a call that was never answered sends none', async () => {
		phone = new Softphone(r.deps);
		phone.start();
		await settle();
		r.ua().up();
		await phone.call('202');
		r.ua().sessions[0]!.emit('ended', { by: 'remote', status: 486, cause: 'busy' });
		expect(reports).toHaveLength(0);
	});
});

describe('a server restart the SIP keeper holds (4012, #2356)', () => {
	const mic = () => r.media.opened[0]!.stream.tracks[0]!.clones[0]!;
	const notices = () => phone.snapshot().notice?.code ?? null;

	test('keeps the call as it is: no recovery, and no re-INVITE once registered again', async () => {
		const { s, pc } = await inCall();
		r.ua().emit('disconnected', 4012);
		expect(phone.snapshot().registration).toBe('reconnecting');
		expect(call().state).toBe('active');
		await flowing(pc, 5);
		r.ua().up();
		expect(call().state).toBe('active');
		expect(s.did).not.toContain('renegotiate');
	});

	test('a hold waits for the new socket, with the microphone off at once', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 4012);
		phone.hold(call().id);
		expect(call().state).toBe('held');
		expect(s.did).not.toContain('hold');
		expect(mic().enabled).toBe(false);
		r.ua().up();
		expect(s.did).toContain('hold');
	});

	test('a hold that cannot go out in 30 seconds goes back and the person is told', async () => {
		const { s, pc } = await inCall();
		r.ua().emit('disconnected', 4012);
		phone.hold(call().id);
		await flowing(pc, 29);
		expect(call().state).toBe('held');
		await flowing(pc, 1);
		expect(call().state).toBe('active');
		expect(mic().enabled).toBe(true);
		expect(notices()).toBe('action_not_sent');
		r.ua().up();
		expect(s.did).not.toContain('hold');
	});

	test('a resume waits too, and a hold and a resume that wait cancel each other', async () => {
		const { s } = await inCall();
		phone.hold(call().id);
		expect(s.did).toEqual(['hold']);
		r.ua().emit('disconnected', 4012);
		phone.resume(call().id);
		expect(call().state).toBe('active');
		phone.hold(call().id);
		phone.resume(call().id);
		r.ua().up();
		expect(s.did).toEqual(['hold', 'unhold']);
	});

	test('a resume that cannot go out leaves the call held and says so', async () => {
		const { pc } = await inCall();
		phone.hold(call().id);
		r.ua().emit('disconnected', 4012);
		phone.resume(call().id);
		await flowing(pc, 30);
		expect(call().state).toBe('held');
		expect(notices()).toBe('action_not_sent');
	});

	test('an answer waits as connecting and goes out once registered', async () => {
		phone = new Softphone(r.deps);
		phone.start();
		await settle();
		r.ua().up();
		const s = r.ua().ring();
		r.ua().emit('disconnected', 4012);
		await phone.answer(call().id);
		expect(call().state).toBe('connecting');
		expect(s.did).not.toContain('answer');
		r.ua().up();
		expect(s.did).toContain('answer');
	});

	test('an answer that cannot go out ends the call here only, never connected, and says so', async () => {
		phone = new Softphone(r.deps);
		phone.start();
		await settle();
		r.ua().up();
		const s = r.ua().ring();
		r.ua().emit('disconnected', 4012);
		await phone.answer(call().id);
		await vi.advanceTimersByTimeAsync(30_000);
		expect(call()).toMatchObject({ state: 'ended', end: 'network', answered_at: null });
		// The refusal of this device, not the 603 that declines every device of the person
		expect(s.did).toEqual(['hangup']);
		expect(notices()).toBe('action_not_sent');
	});

	test('a hang-up says nothing while the keeper may hold, and is told once the restart outlasts it', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 4012);
		// The socket holds the BYE as soon as the session sends it
		s.onDid = (what) => {
			if (what === 'hangup') r.ua().hangupsWaiting = 1;
		};
		phone.hangup(call().id);
		expect(s.did).toContain('hangup');
		expect(phone.snapshot().hangups_waiting).toBe(1);
		await vi.advanceTimersByTimeAsync(20_000);
		expect(notices()).toBe(null);
		// The socket's window ran out: JsSIP is told the socket is gone
		r.ua().emit('disconnected', 1006);
		expect(notices()).toBe('hangup_not_sent');
		expect(phone.snapshot().hangups_waiting).toBe(1);
		// The softphone keeps trying, so the hang-up goes out soon after the server
		await vi.advanceTimersByTimeAsync(6000);
		expect(r.ua().connectNows).toBe(3);
	});

	test('once a hang-up that was said to wait went out, the person is told', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 1006);
		s.onDid = (what) => {
			if (what === 'hangup') r.ua().hangupsWaiting = 1;
		};
		phone.hangup(call().id);
		expect(notices()).toBe('hangup_not_sent');
		// The library sends what waited before it says registered
		r.ua().hangupsWaiting = 0;
		r.ua().up();
		expect(notices()).toBe('hangup_sent');
		// Only once
		const seq = phone.snapshot().notice!.seq;
		r.ua().up();
		expect(phone.snapshot().notice!.seq).toBe(seq);
	});

	test('a call ringing out ends when the restart outlasts the keeper, and its CANCEL waits', async () => {
		phone = new Softphone(r.deps);
		phone.start();
		await settle();
		r.ua().up();
		await phone.call('202');
		const s = r.ua().sessions[0]!;
		s.emit('progress', false);
		expect(call().state).toBe('ringing_out');
		r.ua().emit('disconnected', 4012);
		expect(call().state).toBe('ringing_out');
		r.ua().emit('restartOver');
		expect(call()).toMatchObject({ state: 'ended', end: 'network' });
		expect(s.did).toEqual(['hangup']);
		// Its CANCEL waits, but the person hung up nothing: no "may still be connected"
		r.ua().hangupsWaiting = 1;
		r.ua().emit('disconnected', 1006);
		expect(notices()).toBe(null);
	});

	test('a resume that waits leaves the microphone off, also when it is given up (review 104)', async () => {
		const { pc } = await inCall();
		phone.hold(call().id);
		mic().enabled = false;
		r.ua().emit('disconnected', 4012);
		phone.resume(call().id);
		expect(call().state).toBe('active');
		expect(mic().enabled).toBe(false);
		await flowing(pc, 30);
		expect(call().state).toBe('held');
		expect(mic().enabled).toBe(false);
	});

	describe('an emergency call while the socket is down (as the apps, #2350)', () => {
		const DE = { country: 'DE', numbers: ['110', '112'], forms: { '112': '112', '110': '110' } };
		const said = () => phone.snapshot().emergency_notice?.code ?? null;
		async function emergencyCall(ringing: boolean): Promise<FakeSession> {
			phone = new Softphone(r.deps);
			phone.start();
			await settle();
			r.ua().up();
			phone.setEmergencyList(DE);
			await phone.call('112');
			const s = r.ua().sessions[0]!;
			if (ringing) s.emit('progress', false);
			return s;
		}

		test('says after 5 seconds that it may not have gone out, dialling or ringing', async () => {
			for (const ringing of [false, true]) {
				await emergencyCall(ringing);
				r.ua().emit('disconnected', 4012);
				await vi.advanceTimersByTimeAsync(4900);
				expect(said()).toBe(null);
				await vi.advanceTimersByTimeAsync(100);
				expect(said(), String(ringing)).toBe('emergency_may_not_be_out');
				phone.stop();
				r = rig();
				r.deps.now = () => Date.now();
			}
		});

		test('says nothing when the socket is back within the 5 seconds', async () => {
			await emergencyCall(true);
			r.ua().emit('disconnected', 4012);
			await vi.advanceTimersByTimeAsync(3000);
			r.ua().up();
			await vi.advanceTimersByTimeAsync(5000);
			expect(said()).toBe(null);
		});

		test('the notice goes once the socket is back', async () => {
			await emergencyCall(true);
			r.ua().emit('disconnected', 4012);
			await vi.advanceTimersByTimeAsync(5000);
			expect(said()).toBe('emergency_may_not_be_out');
			r.ua().up();
			expect(said()).toBe(null);
		});

		test('"did not go out" replaces it when the restart outlasts the keeper, and stays until closed', async () => {
			await emergencyCall(true);
			r.ua().emit('disconnected', 4012);
			await vi.advanceTimersByTimeAsync(5000);
			r.ua().emit('restartOver');
			expect(said()).toBe('emergency_not_placed');
			expect(call()).toMatchObject({ state: 'ended', end: 'network' });
			r.ua().up();
			expect(said()).toBe('emergency_not_placed');
			phone.dismissEmergencyNotice();
			expect(said()).toBe(null);
		});
	});

	test('a hang-up while the connection is lost is told at once', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 1006);
		s.onDid = (what) => {
			if (what === 'hangup') r.ua().hangupsWaiting = 1;
		};
		phone.hangup(call().id);
		expect(s.did).toContain('hangup');
		expect(notices()).toBe('hangup_not_sent');
	});

	test('a transfer waits for the new socket, as a hold does (#2381)', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 4012);
		phone.blindTransfer(call().id, '203');
		expect(call().transferring).toBe(true);
		expect(s.referred).toBeNull();
		r.ua().up();
		expect(s.referred?.target).toContain('203');
	});

	test('an attended transfer waits for its consultation call to be back too', async () => {
		const { s } = await inCall();
		await phone.call('203');
		const s2 = r.ua().sessions[1]!;
		s2.pc = new FakePC();
		s2.emit('confirmed');
		const [first, consult] = phone.snapshot().calls;
		r.ua().emit('disconnected', 1006);
		phone.attendedTransfer(first!.id, consult!.id);
		r.ua().up();
		// The first call is back; the consultation call still renegotiates
		s.emit('renegotiated', true);
		expect(s.referred).toBeNull();
		s2.emit('renegotiated', true);
		expect(s.referred).toEqual({ target: '203', replaces: s2 });
	});

	test('a hold made while a transfer waits takes its place and says so (#2580)', async () => {
		const { s } = await inCall();
		r.ua().emit('disconnected', 4012);
		phone.blindTransfer(call().id, '203');
		phone.hold(call().id);
		expect(call().transferring).toBe(false);
		expect(notices()).toBe('action_not_sent');
		r.ua().up();
		expect(s.referred).toBeNull();
		expect(s.did).toContain('hold');
	});

	test('a transfer that cannot go out in 30 seconds leaves the call with the person and says so', async () => {
		const { s, pc } = await inCall();
		r.ua().emit('disconnected', 4012);
		phone.blindTransfer(call().id, '203');
		await flowing(pc, 30);
		expect(call().transferring).toBe(false);
		expect(call().state).toBe('active');
		expect(notices()).toBe('action_not_sent');
		r.ua().up();
		expect(s.referred).toBeNull();
	});
});
